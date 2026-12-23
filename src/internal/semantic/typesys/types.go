package typesys

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
)

// TypeEnvironment tracks variable types
type TypeEnvironment struct {
	vars   map[string]types.Type
	parent *TypeEnvironment
}

func NewTypeEnvironment() *TypeEnvironment {
	return &TypeEnvironment{
		vars: make(map[string]types.Type),
	}
}

func (env *TypeEnvironment) Define(name string, typ types.Type) {
	env.vars[name] = typ
}

func (env *TypeEnvironment) Lookup(name string) (types.Type, bool) {
	if typ, exists := env.vars[name]; exists {
		return typ, true
	}
	if env.parent != nil {
		return env.parent.Lookup(name)
	}
	return nil, false
}

func (env *TypeEnvironment) Child() *TypeEnvironment {
	return &TypeEnvironment{
		vars:   make(map[string]types.Type),
		parent: env,
	}
}

// TypeChecker validates type correctness
type TypeChecker struct {
	env                *TypeEnvironment
	loopDepth          int // incremented when entering a loop, decremented when leaving
	modules            map[string]map[string]types.Type
	Diags              []types.Diagnostic
	sumTypes           map[string]*SumType
	checkingBodies     bool
	registeredPrograms map[*ast.NodeProgram]bool
	sumTypeScopes      []map[string]bool
	sumTypeSnapshots   []map[string]*SumType
}

type SumVariant struct {
	Name       string
	Payload    types.Type
	HasPayload bool
}
type SumType struct {
	TypeName string
	Variants []SumVariant
}

func (t *SumType) Name() string     { return t.TypeName }
func (t *SumType) LLVMType() string { return "{i32, i64}" }
func (t *SumType) SizeBytes() int   { return 16 }
func (t *SumType) Equals(other types.Type) bool {
	o, ok := other.(*SumType)
	return ok && t.TypeName == o.TypeName
}

func NewTypeChecker() *TypeChecker {
	return &TypeChecker{
		env:                NewTypeEnvironment(),
		modules:            make(map[string]map[string]types.Type),
		sumTypes:           make(map[string]*SumType),
		registeredPrograms: make(map[*ast.NodeProgram]bool),
		sumTypeScopes:      []map[string]bool{{}},
		sumTypeSnapshots:   []map[string]*SumType{},
	}
}

func (tc *TypeChecker) Environment() *TypeEnvironment {
	return tc.env
}

func (tc *TypeChecker) CheckProgram(program *ast.NodeProgram) {
	tc.RegisterSumTypes(program)
	for _, stmt := range program.Statements {
		if stmt.Extern != nil {
			tc.CheckExtern(stmt.Extern)
		}
	}
	for _, stmt := range program.Statements {
		if stmt.VarDecl == nil || stmt.VarDecl.Expr.FuncDecl == nil ||
			len(stmt.VarDecl.Expr.FuncDecl.TypeParams) > 0 {
			continue
		}
		tc.CheckVarDecl(stmt.VarDecl)
	}
	for _, stmt := range program.Statements {
		if stmt.VarDecl == nil || stmt.VarDecl.Expr.FuncDecl == nil ||
			len(stmt.VarDecl.Expr.FuncDecl.TypeParams) == 0 {
			continue
		}
		tc.CheckVarDecl(stmt.VarDecl)
	}
	tc.checkingBodies = true
	for _, stmt := range program.Statements {
		tc.CheckStatement(&stmt)
	}
}

func (tc *TypeChecker) RegisterSumTypes(program *ast.NodeProgram) {
	if tc.registeredPrograms[program] {
		return
	}
	tc.registeredPrograms[program] = true
	tc.RegisterSumTypeStatements(program.Statements)
}

// RegisterSumTypeStatements registers declarations belonging to the current
// lexical scope. Callers invoke it before checking or generating that scope.
func (tc *TypeChecker) RegisterSumTypeStatements(statements []ast.NodeStatement) {
	declared := tc.sumTypeScopes[len(tc.sumTypeScopes)-1]
	for _, stmt := range statements {
		if stmt.SumType != nil {
			if declared[stmt.SumType.Name] {
				tc.error("duplicate type: "+stmt.SumType.Name, &stmt.SumType.Pos)
				continue
			}
			declared[stmt.SumType.Name] = true
			tc.defineSumType(stmt.SumType)
		}
	}
}

func (tc *TypeChecker) SumVariant(typeName, variantName string) (*SumType, int, SumVariant, bool) {
	t, ok := tc.sumTypes[typeName]
	if !ok {
		return nil, 0, SumVariant{}, false
	}
	for i, variant := range t.Variants {
		if variant.Name == variantName {
			return t, i, variant, true
		}
	}
	return t, 0, SumVariant{}, false
}

func (tc *TypeChecker) CheckStatement(stmt *ast.NodeStatement) {
	if stmt.SumType != nil {
		return
	}
	if stmt.Match != nil {
		tc.CheckMatch(stmt.Match)
		return
	}
	if stmt.Exit != nil {
		tc.CheckExit(stmt.Exit)
		return
	}
	if stmt.VarDecl != nil {
		tc.CheckVarDecl(stmt.VarDecl)
		return
	}
	if stmt.VarAssign != nil {
		tc.CheckVarAssign(stmt.VarAssign)
		return
	}
	if stmt.Block != nil {
		tc.CheckBlock(stmt.Block)
		return
	}
	if stmt.If != nil {
		tc.CheckIf(stmt.If)
		return
	}
	if stmt.For != nil {
		tc.CheckFor(stmt.For)
		return
	}
	if stmt.Break != nil {
		tc.CheckBreak(stmt.Break)
		return
	}
	if stmt.Continue != nil {
		tc.CheckContinue(stmt.Continue)
		return
	}
	if stmt.Extern != nil {
		tc.CheckExtern(stmt.Extern)
		return
	}
	if stmt.Import != nil {
		return
	}
	if stmt.FuncCall != nil {
		return
	}
	if stmt.Return != nil {
		if stmt.Return.Expr != nil {
			tc.CheckExpression(*stmt.Return.Expr)
		}
		return
	}
	tc.error("unknown statement type", nil)
}

func (tc *TypeChecker) defineSumType(node *ast.NodeSumType) {
	t := &SumType{TypeName: node.Name}
	seen := map[string]bool{}
	for _, v := range node.Variants {
		if seen[v.Name] {
			tc.error("duplicate variant: "+v.Name, &node.Pos)
			continue
		}
		seen[v.Name] = true
		variant := SumVariant{Name: v.Name, HasPayload: v.Payload != nil}
		if v.Payload != nil {
			variant.Payload = tc.ParseTypeString(*v.Payload)
			if variant.Payload == nil {
				continue
			}
		}
		t.Variants = append(t.Variants, variant)
	}
	tc.sumTypes[node.Name] = t
}

func (tc *TypeChecker) CheckMatch(node *ast.NodeMatch) {
	t, ok := tc.CheckExpression(node.Expr).(*SumType)
	if !ok {
		tc.error("match requires a sum type", &node.Pos)
		return
	}
	seen := map[string]bool{}
	for _, arm := range node.Arms {
		var variant *SumVariant
		for i := range t.Variants {
			if t.Variants[i].Name == arm.Variant {
				variant = &t.Variants[i]
				break
			}
		}
		if variant == nil {
			tc.error("unknown variant: "+arm.Variant, &arm.Pos)
			continue
		}
		if seen[arm.Variant] {
			tc.error("duplicate match arm: "+arm.Variant, &arm.Pos)
			continue
		}
		seen[arm.Variant] = true
		if variant.HasPayload != (arm.Binding != nil) {
			tc.error("match binding does not match variant payload", &arm.Pos)
		}
		tc.EnterScope()
		if arm.Binding != nil && variant.Payload != nil {
			tc.env.Define(*arm.Binding, variant.Payload)
		}
		loopDepth := tc.loopDepth
		for _, stmt := range arm.Body.Statements {
			tc.CheckStatement(&stmt)
		}
		tc.loopDepth = loopDepth
		tc.ExitScope()
	}
	if len(seen) != len(t.Variants) {
		tc.error("non-exhaustive match for "+t.Name(), &node.Pos)
	}
}

func (tc *TypeChecker) CheckBlock(block *ast.NodeBlock) {
	tc.EnterScope()
	defer tc.ExitScope()
	tc.RegisterSumTypeStatements(block.Statements)

	for _, stmt := range block.Statements {
		tc.CheckStatement(&stmt)
	}
}

func (tc *TypeChecker) CheckExit(exit *ast.NodeExit) {
	tc.CheckExpression(exit.Expr)
}

func (tc *TypeChecker) CheckVarDecl(decl *ast.NodeVarDecl) {
	exprType := tc.CheckExpression(decl.Expr)
	if exprType == nil || IsError(exprType) || exprType.Name() == "" {
		return
	}
	if decl.Type != nil {
		declaredType := tc.ParseTypeString(*decl.Type)
		if declaredType == nil || IsError(declaredType) {
			return
		}
		if !exprType.Equals(declaredType) && !TryCoerce(exprType, declaredType) {
			tc.error(fmt.Sprintf("type mismatch for variable '%s': declared as %s but got %s", decl.Name, declaredType.Name(), exprType.Name()), &decl.Pos)
		}
		tc.env.Define(decl.Name, declaredType)
	} else {
		tc.env.Define(decl.Name, exprType)
	}

	// Check function bodies. Define the name first so
	// recursive calls resolve.
	if tc.checkingBodies && decl.Expr.FuncDecl != nil && len(decl.Expr.FuncDecl.TypeParams) == 0 {
		tc.checkFunctionBody(decl.Expr.FuncDecl, exprType)
	}
}

func (tc *TypeChecker) checkFunctionBody(fn *ast.NodeFuncDecl, fnType types.Type) {
	ft, ok := fnType.(*FunctionType)
	if !ok {
		return
	}
	tc.EnterScope()
	defer tc.ExitScope()
	for i, param := range fn.Params {
		if i < len(ft.ParamTypes) && ft.ParamTypes[i] != nil {
			tc.env.Define(param.Name, ft.ParamTypes[i])
		}
	}
	tc.CheckBlock(&fn.Body)
}

func (tc *TypeChecker) CheckVarAssign(assign *ast.NodeVarAssign) {
	exprType := tc.CheckExpression(assign.Expr)
	if exprType == nil || IsError(exprType) || exprType.Name() == "" {
		return
	}
	varType, exists := tc.env.Lookup(assign.Name)
	if !exists {
		tc.error(fmt.Sprintf("undeclared variable: %s", assign.Name), &assign.Pos)
		return
	}
	if !exprType.Equals(varType) && !TryCoerce(exprType, varType) {
		tc.error(fmt.Sprintf("type mismatch in assignment to variable '%s': expected %s but got %s", assign.Name, varType.Name(), exprType.Name()), &assign.Pos)
	}
}

func (tc *TypeChecker) CheckExpression(expr ast.NodeExpression) types.Type {
	return tc.InferType(&expr)
}

func (tc *TypeChecker) CheckBinaryOp(expr *ast.NodeBinExpr, left, right types.Type) types.Type {
	// Arithmetic operators
	if expr.Op == "+" || expr.Op == "-" || expr.Op == "*" || expr.Op == "/" {
		if !isNumeric(left) || !isNumeric(right) {
			tc.error(fmt.Sprintf("arithmetic operator '%s' requires numeric types, got %s and %s", expr.Op, left.Name(), right.Name()), &expr.Pos)
			return &ErrorType{}
		}
		// Type promotion: if either is float, result is float
		if isFloat(left) || isFloat(right) {
			return &FloatType{}
		}
		return left
	}

	// Comparison operators
	if expr.Op == "==" || expr.Op == "!=" {
		if !left.Equals(right) {
			tc.error(fmt.Sprintf("comparison operator '%s' requires same types, got %s and %s", expr.Op, left.Name(), right.Name()), &expr.Pos)
			return &ErrorType{}
		}
		return &BoolType{}
	}

	if expr.Op == "<" || expr.Op == ">" || expr.Op == "<=" || expr.Op == ">=" {
		if !isNumeric(left) || !isNumeric(right) {
			tc.error(fmt.Sprintf("relational operator '%s' requires numeric types, got %s and %s", expr.Op, left.Name(), right.Name()), &expr.Pos)
			return &ErrorType{}
		}
		return &BoolType{}
	}

	// Logical operators
	if expr.Op == "&&" || expr.Op == "||" {
		if !isBool(left) || !isBool(right) {
			tc.error(fmt.Sprintf("logical operator '%s' requires bool types, got %s and %s", expr.Op, left.Name(), right.Name()), &expr.Pos)
			return &ErrorType{}
		}
		return &BoolType{}
	}

	tc.error(fmt.Sprintf("unknown operator: %s", expr.Op), &expr.Pos)
	return &ErrorType{}
}

func isNumeric(t types.Type) bool {
	switch t.(type) {
	case *Int64Type, *Int32Type, *Int8Type, *FloatType:
		return true
	}
	return false
}

func isFloat(t types.Type) bool {
	_, ok := t.(*FloatType)
	return ok
}

func isBool(t types.Type) bool {
	_, ok := t.(*BoolType)
	return ok
}

func (tc *TypeChecker) error(msg string, pos *types.Position) {
	err := types.CompileError{
		File: "",
		Pos:  &types.Position{},
		Msg:  msg,
	}
	if pos != nil {
		err.File = pos.Filename
		err.Pos = pos
	}
	tc.AddDiag(types.Diagnostic{Err: &err})
}

func (tc *TypeChecker) InferType(expr *ast.NodeExpression) types.Type {
	if expr.IntLit != nil {
		return &Int64Type{}
	}
	if expr.FloatLit != nil {
		return &FloatType{}
	}
	if expr.BoolLit != nil {
		return &BoolType{}
	}
	if expr.StringLit != nil {
		return &StringType{}
	}
	if expr.Ident != nil {
		typ, exists := tc.env.Lookup(*expr.Ident)
		if !exists {
			tc.error(fmt.Sprintf("undeclared variable: %s", *expr.Ident), &expr.Pos)
			return &ErrorType{}
		}
		return typ
	}
	if expr.FuncDecl != nil {
		paramTypes := make([]types.Type, len(expr.FuncDecl.Params))
		defaults := make([]*ast.NodeExpression, len(expr.FuncDecl.Params))
		seenDefault := false

		for i, p := range expr.FuncDecl.Params {
			if p.Default == nil {
				if seenDefault {
					tc.error(fmt.Sprintf("parameter '%s' without a default cannot follow a defaulted parameter", p.Name), &p.Pos)
					return &ErrorType{}
				}
				if p.Type == nil {
					tc.error(fmt.Sprintf("parameter '%s' requires an explicit type or a default value", p.Name), &p.Pos)
					return &ErrorType{}
				}
				t := tc.parseFunctionTypeString(*p.Type, expr.FuncDecl.TypeParams)
				if t == nil {
					return &ErrorType{}
				}
				paramTypes[i] = t
				continue
			}

			seenDefault = true
			defaultType := tc.InferType(p.Default)
			if p.Type != nil {
				declaredType := tc.parseFunctionTypeString(*p.Type, expr.FuncDecl.TypeParams)
				if declaredType == nil {
					return &ErrorType{}
				}
				if defaultType != nil && !IsError(defaultType) && !declaredType.Equals(defaultType) && !TryCoerce(defaultType, declaredType) {
					tc.error(fmt.Sprintf(
						"parameter '%s': default value type %s does not match declared type %s",
						p.Name, defaultType.Name(), declaredType.Name()), &p.Pos)
					return &ErrorType{}
				}
				paramTypes[i] = declaredType
			} else {
				if defaultType == nil {
					return &ErrorType{}
				}
				paramTypes[i] = defaultType // e.g. `a = 5` infers i64 from the literal
			}
			defaults[i] = p.Default
		}

		if expr.FuncDecl.ReturnType == nil {
			// Infer a void return
			typeStr := tc.ParseTypeString("void")
			return &FunctionType{
				TypeParams: expr.FuncDecl.TypeParams,
				ParamTypes: paramTypes,
				ReturnType: typeStr,
				Defaults:   defaults,
			}
		} else {
			retType := tc.parseFunctionTypeString(*expr.FuncDecl.ReturnType, expr.FuncDecl.TypeParams)
			if retType == nil {
				return &ErrorType{}
			}
			return &FunctionType{
				TypeParams: expr.FuncDecl.TypeParams,
				ParamTypes: paramTypes,
				ReturnType: retType,
				Defaults:   defaults,
			}

		}
	}
	if expr.FuncCall != nil {
		return tc.CheckFunctionCall(expr.FuncCall)
	}
	if expr.BinExpr != nil {
		leftType := tc.InferType(&expr.BinExpr.Left)
		rightType := tc.InferType(&expr.BinExpr.Right)
		if leftType == nil || rightType == nil || IsError(leftType) || IsError(rightType) {
			return &ErrorType{}
		}
		return tc.CheckBinaryOp(expr.BinExpr, leftType, rightType)
	}
	tc.error("unknown expression type", &expr.Pos)
	return &ErrorType{}
}

func (tc *TypeChecker) parseFunctionTypeString(typeName string, typeParams []string) types.Type {
	typeName = strings.TrimSpace(typeName)
	if strings.HasPrefix(typeName, "*") {
		innerType := tc.parseFunctionTypeString(typeName[1:], typeParams)
		if innerType == nil {
			return nil
		}
		return &PointerType{PointsTo: innerType}
	}
	if strings.HasPrefix(typeName, "[") {
		end := strings.IndexByte(typeName, ']')
		if end < 0 {
			return tc.ParseTypeString(typeName)
		}
		length, err := strconv.Atoi(typeName[1:end])
		if err != nil {
			return tc.ParseTypeString(typeName)
		}
		elementType := tc.parseFunctionTypeString(typeName[end+1:], typeParams)
		if elementType == nil {
			return nil
		}
		return &ArrayType{ElementType: elementType, Length: length}
	}
	if strings.HasPrefix(typeName, "fn(") {
		return tc.parseFunctionTypeSignature(typeName, typeParams)
	}
	for _, name := range typeParams {
		if typeName == name {
			return &TypeParameter{ParamName: name}
		}
	}
	return tc.ParseTypeString(typeName)
}

func (tc *TypeChecker) parseFunctionTypeSignature(typeName string, typeParams []string) types.Type {
	depth := 0
	closeParen := -1
	for i := 2; i < len(typeName); i++ {
		switch typeName[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				closeParen = i
				break
			}
		}
		if closeParen >= 0 {
			break
		}
	}
	if closeParen < 0 {
		tc.AddDiag(types.Diagnostic{Err: fmt.Errorf("invalid function type syntax: %s", typeName)})
		return nil
	}
	arrow := strings.TrimSpace(typeName[closeParen+1:])
	if !strings.HasPrefix(arrow, "->") {
		tc.AddDiag(types.Diagnostic{Err: fmt.Errorf("invalid function type syntax: %s", typeName)})
		return nil
	}

	var paramTypes []types.Type
	params := strings.TrimSpace(typeName[3:closeParen])
	if params != "" {
		start, depth := 0, 0
		for i := 0; i <= len(params); i++ {
			if i < len(params) {
				switch params[i] {
				case '(', '[':
					depth++
				case ')', ']':
					depth--
				}
			}
			if i == len(params) || (params[i] == ',' && depth == 0) {
				paramType := tc.parseFunctionTypeString(strings.TrimSpace(params[start:i]), typeParams)
				if paramType == nil {
					return nil
				}
				paramTypes = append(paramTypes, paramType)
				start = i + 1
			}
		}
	}

	returnType := tc.parseFunctionTypeString(strings.TrimSpace(arrow[2:]), typeParams)
	if returnType == nil {
		return nil
	}
	return &FunctionType{
		ParamTypes: paramTypes,
		ReturnType: returnType,
		Defaults:   make([]*ast.NodeExpression, len(paramTypes)),
	}
}

func TryCoerce(from, to types.Type) bool {
	if from == nil || to == nil {
		return false
	}
	if IsError(from) || IsError(to) {
		return true
	}
	if from.Equals(to) {
		return true
	}
	if isNumeric(from) && isNumeric(to) {
		// Allow coercion between numeric types (e.g. int to float)
		return true
	}
	// Allow string literal -> *i8 (C string, e.g. puts("hi\n"))
	if _, isStr := from.(*StringType); isStr {
		if ptr, isPtr := to.(*PointerType); isPtr {
			if _, isInt8 := ptr.PointsTo.(*Int8Type); isInt8 {
				return true
			}
		}
	}
	return false
}

// ParseTypeString converts a type annotation string into a Type object
// Supports: i32, i64, f64, bool, string, int, float, *Type, [N]Type
func (tc *TypeChecker) ParseTypeString(typeStr string) types.Type {
	if sum, ok := tc.sumTypes[typeStr]; ok {
		return sum
	}
	if strings.HasPrefix(strings.TrimSpace(typeStr), "fn(") {
		return tc.parseFunctionTypeString(typeStr, nil)
	}
	// Handle pointer types
	if strings.HasPrefix(typeStr, "*") {
		innerType := tc.ParseTypeString(typeStr[1:])
		if innerType == nil {
			return nil
		}
		return &PointerType{PointsTo: innerType}
	}

	// Handle array types [N]Type
	if len(typeStr) > 0 && typeStr[0] == '[' {
		endIdx := -1
		for i, c := range typeStr {
			if c == ']' {
				endIdx = i
				break
			}
		}
		if endIdx == -1 {
			tc.AddDiag(types.Diagnostic{Err: fmt.Errorf("invalid array type syntax: %s", typeStr)})
			return nil
		}

		lengthStr := typeStr[1:endIdx]
		length, err := strconv.Atoi(lengthStr)
		if err != nil {
			tc.AddDiag(types.Diagnostic{Err: fmt.Errorf("invalid array length: %s", lengthStr)})
			return nil
		}

		innerTypeStr := typeStr[endIdx+1:]
		innerType := tc.ParseTypeString(innerTypeStr)
		if innerType == nil {
			return nil
		}
		return &ArrayType{ElementType: innerType, Length: length}
	}

	// Handle base types
	switch typeStr {
	case "void":
		return &VoidType{}
	case "i8":
		return &Int8Type{}
	case "i32":
		return &Int32Type{}
	case "i64", "int":
		return &Int64Type{}
	case "f64", "float":
		return &FloatType{}
	case "bool":
		return &BoolType{}
	case "string":
		return &StringType{}
	default:
		tc.AddDiag(types.Diagnostic{Err: fmt.Errorf("unknown type: %s", typeStr)})
		return nil
	}
}

// CheckFunctionCall validates a function call and returns the return type
func (tc *TypeChecker) CheckFunctionCall(call *ast.NodeFuncCall) types.Type {
	if sum, ok := tc.sumTypes[call.Module]; ok {
		for _, variant := range sum.Variants {
			if variant.Name != call.Name {
				continue
			}
			if variant.HasPayload {
				if len(call.Args) != 1 {
					tc.error(fmt.Sprintf("variant %s expects one payload", call.Name), &call.Pos)
					return &ErrorType{}
				}
				arg := tc.CheckExpression(call.Args[0])
				if arg == nil || IsError(arg) {
					return &ErrorType{}
				}
				if !arg.Equals(variant.Payload) && !TryCoerce(arg, variant.Payload) {
					tc.error("variant payload type mismatch", &call.Pos)
					return &ErrorType{}
				}
			} else if len(call.Args) != 0 {
				tc.error(fmt.Sprintf("variant %s expects no payload", call.Name), &call.Pos)
				return &ErrorType{}
			}
			return sum
		}
		tc.error(fmt.Sprintf("unknown variant: %s.%s", call.Module, call.Name), &call.Pos)
		return &ErrorType{}
	}
	// Look up the function type
	var fnType types.Type
	var exists bool
	if call.Module != "" {
		module, moduleExists := tc.modules[call.Module]
		if !moduleExists {
			tc.error(fmt.Sprintf("undeclared module: %s", call.Module), &call.Pos)
			return &ErrorType{}
		}
		fnType, exists = module[call.Name]
		if !exists {
			tc.error(fmt.Sprintf("undeclared function: %s.%s", call.Module, call.Name), &call.Pos)
			return &ErrorType{}
		}
	} else {
		fnType, exists = tc.env.Lookup(call.Name)
	}
	if !exists {
		tc.error(fmt.Sprintf("undeclared function: %s", call.Name), &call.Pos)
		return &ErrorType{}
	}

	// Verify it's actually a function type
	fn, ok := fnType.(*FunctionType)
	if !ok {
		tc.error(fmt.Sprintf("%s is not a function", call.Name), &call.Pos)
		return &ErrorType{}
	}

	// Check argument count
	required := fn.RequiredArgCount()
	if len(call.Args) < required || len(call.Args) > len(fn.ParamTypes) {
		tc.error(fmt.Sprintf("function %s expects %d to %d arguments, got %d",
			call.Name, required, len(fn.ParamTypes), len(call.Args)), &call.Pos)
		return &ErrorType{}
	}

	if len(fn.TypeParams) == 0 && len(call.TypeArgs) > 0 {
		tc.error(fmt.Sprintf("function %s is not generic", call.Name), &call.Pos)
		return &ErrorType{}
	}
	if len(call.TypeArgs) > 0 && len(call.TypeArgs) != len(fn.TypeParams) {
		tc.error(fmt.Sprintf("function %s expects %d type argument(s), got %d",
			call.Name, len(fn.TypeParams), len(call.TypeArgs)), &call.Pos)
		return &ErrorType{}
	}

	argTypes := make([]types.Type, len(call.Args))
	for i, arg := range call.Args {
		argTypes[i] = tc.CheckExpression(arg)
		if argTypes[i] == nil || IsError(argTypes[i]) {
			return &ErrorType{}
		}
	}

	typeArgs := make(map[string]types.Type, len(fn.TypeParams))
	if len(call.TypeArgs) > 0 {
		for i, param := range fn.TypeParams {
			argType := tc.ParseTypeString(call.TypeArgs[i])
			if argType == nil {
				return &ErrorType{}
			}
			typeArgs[param] = argType
		}
	} else if len(fn.TypeParams) > 0 {
		inferred, err := InferTypeArguments(fn, argTypes)
		if err != nil {
			tc.error(err.Error(), &call.Pos)
			return &ErrorType{}
		}
		typeArgs = inferred
	}

	// Check each argument type
	for i, argType := range argTypes {
		// Allow coercion if argument type doesn't match exactly
		paramType := specializeType(fn.ParamTypes[i], typeArgs)
		if !argType.Equals(paramType) && !TryCoerce(argType, paramType) {
			tc.error(fmt.Sprintf("function %s argument %d: expected %s, got %s",
				call.Name, i+1, paramType.Name(), argType.Name()), &call.Pos)
			return &ErrorType{}
		}
	}

	return specializeType(fn.ReturnType, typeArgs)
}

func specializeType(typ types.Type, typeArgs map[string]types.Type) types.Type {
	switch typ := typ.(type) {
	case *TypeParameter:
		if resolved, ok := typeArgs[typ.ParamName]; ok {
			return resolved
		}
	case *PointerType:
		return &PointerType{PointsTo: specializeType(typ.PointsTo, typeArgs)}
	case *ArrayType:
		return &ArrayType{ElementType: specializeType(typ.ElementType, typeArgs), Length: typ.Length}
	}
	return typ
}

func (tc *TypeChecker) DefineModule(namespace string, functions map[string]types.Type) {
	tc.modules[namespace] = functions
}

// EnterScope creates a new child scope for variables
func (tc *TypeChecker) EnterScope() {
	tc.env = tc.env.Child()
	snapshot := make(map[string]*SumType, len(tc.sumTypes))
	for name, sum := range tc.sumTypes {
		snapshot[name] = sum
	}
	tc.sumTypeSnapshots = append(tc.sumTypeSnapshots, snapshot)
	tc.sumTypeScopes = append(tc.sumTypeScopes, make(map[string]bool))
}

// ExitScope returns to the parent scope
func (tc *TypeChecker) ExitScope() {
	if tc.env.parent != nil {
		tc.env = tc.env.parent
		tc.sumTypes = tc.sumTypeSnapshots[len(tc.sumTypeSnapshots)-1]
		tc.sumTypeSnapshots = tc.sumTypeSnapshots[:len(tc.sumTypeSnapshots)-1]
		tc.sumTypeScopes = tc.sumTypeScopes[:len(tc.sumTypeScopes)-1]
	}
}

func (tc *TypeChecker) CheckIf(node *ast.NodeIf) {
	// Check condition is a bool expression
	condType := tc.CheckExpression(node.Condition)
	if condType == nil || IsError(condType) {
		return
	}
	if !isBool(condType) {
		tc.error(fmt.Sprintf("if condition must be a bool, got %s", condType.Name()), &node.Pos)
		return
	}

	// Check then block
	tc.CheckBlock(&node.Then)

	// Check else block if present
	if node.Else != nil {
		tc.CheckBlock(node.Else)
	}
}

func (tc *TypeChecker) CheckFor(node *ast.NodeFor) {
	tc.EnterScope()
	tc.loopDepth++
	defer func() {
		tc.ExitScope()
		tc.loopDepth--
	}()
	// Check init statement
	if node.Init != nil {
		tc.CheckStatement(node.Init)
	}

	// Check condition is bool
	if node.Condition != nil {
		condType := tc.CheckExpression(*node.Condition)
		if condType == nil || IsError(condType) {
			return
		}
		if !isBool(condType) {
			tc.error(fmt.Sprintf("for condition must be a bool, got %s", condType.Name()), &node.Pos)
			return
		}
	}

	// Check post statement
	if node.Post != nil {
		tc.CheckStatement(node.Post)
	}

	// Keep body declarations scoped away from the loop initializer.
	tc.EnterScope()
	tc.RegisterSumTypeStatements(node.Body.Statements)
	defer tc.ExitScope()
	for _, stmt := range node.Body.Statements {
		tc.CheckStatement(&stmt)
	}
}

// EnterLoop and ExitLoop keep code generation-time checks in sync with the
// enclosing loop when they validate statements such as match arms.
func (tc *TypeChecker) EnterLoop() { tc.loopDepth++ }
func (tc *TypeChecker) ExitLoop()  { tc.loopDepth-- }

func (tc *TypeChecker) CheckBreak(node *ast.NodeBreak) {
	if tc.loopDepth == 0 {
		tc.error("break outside of loop", &node.Pos)
		return
	}
}

func (tc *TypeChecker) CheckContinue(node *ast.NodeContinue) {
	if tc.loopDepth == 0 {
		tc.error("continue outside of loop", &node.Pos)
		return
	}
}

func (tc *TypeChecker) AddDiag(diags ...types.Diagnostic) {
	tc.Diags = append(tc.Diags, diags...)
}
