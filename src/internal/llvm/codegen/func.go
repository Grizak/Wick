package codegen

import (
	"fmt"
	"strings"

	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/semantic/typesys"
	"github.com/Grizak/Wick/src/internal/types"
	"tinygo.org/x/go-llvm"
)

func (g *Generator) generateNamedFuncDecl(decl *ast.NodeVarDecl) error {
	fd := decl.Expr.FuncDecl
	if len(fd.TypeParams) > 0 {
		fnType, err := g.funcDeclType(fd)
		if err != nil {
			return g.error(err.Error(), decl.Pos)
		}
		sym := Symbol{
			isConst:        true,
			symbolType:     fnType,
			genericDecl:    decl,
			genericProgram: g.currentProgram,
		}
		if err := g.scope.declare(decl.Name, sym); err != nil {
			return g.error(err.Error(), decl.Pos)
		}
		g.typeChecker.Environment().Define(decl.Name, fnType)
		return nil
	}
	sym, err := g.registerNamedFuncDecl(decl)
	if err != nil {
		return err
	}
	fnType, ok := sym.symbolType.(*typesys.FunctionType)
	if !ok {
		return g.error(fmt.Sprintf("function expression inferred non-function type"), decl.Pos)
	}
	return g.emitFuncBody(fd, fnType, sym.llvmValue, decl.Name)
}

func (g *Generator) registerNamedFuncDecl(decl *ast.NodeVarDecl) (Symbol, error) {
	fd := decl.Expr.FuncDecl
	fnType, err := g.funcDeclType(fd)
	if err != nil {
		return Symbol{}, g.error(err.Error(), decl.Pos)
	}
	if decl.Type != nil {
		declType := g.typeChecker.ParseTypeString(*decl.Type)
		if !fnType.Equals(declType) {
			return Symbol{}, g.error(fmt.Sprintf("type mismatch for '%s'", decl.Name), decl.Pos)
		}
	}

	name := g.functionName(decl.Name, decl.Pos)
	fnValue := llvm.AddFunction(g.module, name, g.llvmFunctionType(fnType))
	sym := Symbol{llvmValue: fnValue, isConst: true, symbolType: fnType}
	if err := g.scope.declare(decl.Name, sym); err != nil {
		return Symbol{}, g.error(err.Error(), decl.Pos)
	}
	g.typeChecker.Environment().Define(decl.Name, fnType)
	if g.currentProgram != nil {
		modulePath := programPath(g.currentProgram)
		if _, exists := g.moduleFunctions[modulePath]; !exists {
			g.moduleFunctions[modulePath] = make(map[string]Symbol)
		}
		g.moduleFunctions[modulePath][decl.Name] = sym
	}
	return sym, nil
}

func (g *Generator) funcDeclType(fd *ast.NodeFuncDecl) (*typesys.FunctionType, error) {
	expr := ast.NodeExpression{FuncDecl: fd}
	t := g.typeChecker.InferType(&expr)
	fnType, ok := t.(*typesys.FunctionType)
	if !ok {
		return nil, fmt.Errorf("function expression inferred non-function type")
	}
	return fnType, nil
}

func (g *Generator) emitFuncBody(fd *ast.NodeFuncDecl, fnType *typesys.FunctionType, fnValue llvm.Value, selfName string) error {
	previousBlock := g.builder.GetInsertBlock()
	previousScope := g.scope
	previousReturn := g.currentFuncReturn
	previousEnd, previousNext := g.loopEndBlock, g.loopNextBlock

	g.scope = NewScope(g.globalScope)
	g.currentFuncReturn = fnType.ReturnType
	g.loopEndBlock, g.loopNextBlock = llvm.BasicBlock{}, llvm.BasicBlock{}
	g.typeChecker.EnterScope()

	restore := func() {
		g.builder.SetInsertPointAtEnd(previousBlock)
		g.scope = previousScope
		g.currentFuncReturn = previousReturn
		g.loopEndBlock, g.loopNextBlock = previousEnd, previousNext
		g.typeChecker.ExitScope()
	}

	entry := g.context.AddBasicBlock(fnValue, "entry")
	g.builder.SetInsertPointAtEnd(entry)
	if selfName != "" {
		self := Symbol{
			llvmValue:  fnValue,
			isConst:    true,
			symbolType: fnType,
		}
		if origin, exists := previousScope.lookup(selfName); exists {
			self.genericDecl = origin.genericDecl
			self.genericProgram = origin.genericProgram
		}
		if err := g.scope.declare(selfName, self); err != nil {
			restore()
			return g.error(err.Error(), fd.Pos)
		}
		g.typeChecker.Environment().Define(selfName, fnType)
	}

	for i, param := range fd.Params {
		paramValue := fnValue.Param(i)
		paramValue.SetName(param.Name)
		sym := Symbol{symbolType: fnType.ParamTypes[i], isConst: param.Const}
		if param.Const {
			sym.llvmValue = paramValue
		} else {
			ptr := g.builder.CreateAlloca(g.llvmStorageType(fnType.ParamTypes[i]), g.newValueName("param_"+param.Name))
			g.builder.CreateStore(paramValue, ptr)
			sym.llvmValue = ptr
		}
		if err := g.scope.declare(param.Name, sym); err != nil {
			restore()
			return g.error(err.Error(), param.Pos)
		}
		g.typeChecker.Environment().Define(param.Name, fnType.ParamTypes[i])
	}

	if err := g.generateStatements(fd.Body.Statements); err != nil {
		restore()
		return err
	}
	if !g.currentBlockTerminated() {
		if _, isVoid := fnType.ReturnType.(*typesys.VoidType); isVoid {
			g.builder.CreateRetVoid()
		} else {
			g.builder.CreateUnreachable()
		}
	}
	restore()
	return nil
}

func (g *Generator) generateReturn(node *ast.NodeReturn) error {
	if g.currentFuncReturn == nil {
		return g.error("return statement outside of function", node.Pos)
	}
	if _, isVoid := g.currentFuncReturn.(*typesys.VoidType); isVoid {
		if node.Expr != nil {
			return g.error("cannot return a value from a void function", node.Pos)
		}
		g.builder.CreateRetVoid()
		return nil
	}
	if node.Expr == nil {
		return g.error("missing return value", node.Pos)
	}

	exprType := g.typeChecker.InferType(node.Expr)
	if !exprType.Equals(g.currentFuncReturn) && !typesys.TryCoerce(exprType, g.currentFuncReturn) {
		return g.error(fmt.Sprintf("cannot return %s from function returning %s",
			exprType.Name(), g.currentFuncReturn.Name()), node.Pos)
	}

	value, err := g.generateExpression(*node.Expr)
	if err != nil {
		return err
	}
	value, err = g.coerceValue(value, exprType, g.currentFuncReturn, g.newValueName("coerce"))
	if err != nil {
		return g.error(err.Error(), node.Pos)
	}
	g.builder.CreateRet(value)
	return nil
}

func (g *Generator) generateFuncCall(call *ast.NodeFuncCall) (llvm.Value, error) {
	genericDecl, genericProgram := g.findGenericFunction(call)
	if genericDecl != nil {
		sym, err := g.instantiateGenericFunction(genericDecl, genericProgram, call)
		if err != nil {
			return llvm.Value{}, err
		}
		return g.emitFuncCall(call, sym)
	}
	if call.Module == "" {
		if sym, exists := g.scope.lookup(call.Name); exists {
			if len(call.TypeArgs) > 0 {
				return llvm.Value{}, g.error(fmt.Sprintf("function %s is not generic", call.Name), call.Pos)
			}
			return g.emitFuncCall(call, sym)
		}
	}
	if len(call.TypeArgs) > 0 {
		return llvm.Value{}, g.error(fmt.Sprintf("function %s is not generic", call.Name), call.Pos)
	}

	sym, exists := g.scope.lookup(call.Name)
	if !exists && g.currentProgram != nil {
		if m, ok := g.moduleFunctions[programPath(g.currentProgram)]; ok {
			sym, exists = m[call.Name]
		}
	}
	if call.Module != "" {
		var importNode *ast.NodeImport
		if g.currentProgram != nil {
			for i := range g.currentProgram.Statements {
				candidate := g.currentProgram.Statements[i].Import
				if candidate != nil && candidate.Namespace == call.Module {
					importNode = candidate
					break
				}
			}
		}
		if importNode == nil {
			return llvm.Value{}, g.error(fmt.Sprintf("undeclared module: %s", call.Module), call.Pos)
		}
		moduleSymbols := g.moduleFunctions[programPath(importNode.Program)]
		sym, exists = moduleSymbols[call.Name]
		if !exists {
			return llvm.Value{}, g.error(fmt.Sprintf("undeclared function: %s.%s", call.Module, call.Name), call.Pos)
		}
	} else if !exists {
		return llvm.Value{}, g.error(fmt.Sprintf("undeclared function: %s", call.Name), call.Pos)
	}
	if _, ok := sym.symbolType.(*typesys.FunctionType); !ok {
		return llvm.Value{}, g.error(fmt.Sprintf("'%s' is not callable", call.Name), call.Pos)
	}

	return g.emitFuncCall(call, sym)
}

func (g *Generator) emitFuncCall(call *ast.NodeFuncCall, sym Symbol) (llvm.Value, error) {
	fnType, ok := sym.symbolType.(*typesys.FunctionType)
	if !ok {
		return llvm.Value{}, g.error(fmt.Sprintf("'%s' is not callable", call.Name), call.Pos)
	}

	required := fnType.RequiredArgCount()
	if len(call.Args) < required || len(call.Args) > len(fnType.ParamTypes) {
		return llvm.Value{}, g.error(fmt.Sprintf("'%s' expects %d to %d argument(s), got %d",
			call.Name, required, len(fnType.ParamTypes), len(call.Args)), call.Pos)
	}

	callArgs := make([]ast.NodeExpression, len(fnType.ParamTypes))
	copy(callArgs, call.Args)
	for i := len(call.Args); i < len(fnType.ParamTypes); i++ {
		callArgs[i] = *fnType.Defaults[i]
	}

	callee := sym.llvmValue
	fnLLVMType := g.llvmFunctionType(fnType)
	if !sym.isConst {
		callee = g.builder.CreateLoad(g.llvmStorageType(fnType), sym.llvmValue, g.newValueName("load_fn"))
	}

	args := make([]llvm.Value, len(callArgs))
	for i := range callArgs {
		argType := g.typeChecker.InferType(&callArgs[i])
		value, err := g.generateExpression(callArgs[i])
		if err != nil {
			return llvm.Value{}, err
		}
		paramType := fnType.ParamTypes[i]
		if !argType.Equals(paramType) && !typesys.TryCoerce(argType, paramType) {
			return llvm.Value{}, g.error(fmt.Sprintf("argument %d: cannot use %s as %s",
				i, argType.Name(), paramType.Name()), callArgs[i].Pos)
		}
		value, err = g.coerceValue(value, argType, paramType, g.newValueName("coerce"))
		if err != nil {
			return llvm.Value{}, g.error(err.Error(), callArgs[i].Pos)
		}
		args[i] = value
	}

	name := ""
	if _, isVoid := fnType.ReturnType.(*typesys.VoidType); !isVoid {
		name = g.newValueName("call")
	}
	return g.builder.CreateCall(fnLLVMType, callee, args, name), nil
}

func (g *Generator) findGenericFunction(call *ast.NodeFuncCall) (*ast.NodeVarDecl, *ast.NodeProgram) {
	if call.Module == "" {
		if sym, exists := g.scope.lookup(call.Name); exists {
			return sym.genericDecl, sym.genericProgram
		}
	}
	program := g.currentProgram
	if program == nil {
		return nil, nil
	}
	if call.Module != "" {
		found := false
		for _, stmt := range program.Statements {
			if stmt.Import != nil && stmt.Import.Namespace == call.Module {
				program = stmt.Import.Program
				found = true
				break
			}
		}
		if !found || program == nil {
			return nil, nil
		}
	}
	for i := range program.Statements {
		decl := program.Statements[i].VarDecl
		if decl != nil && decl.Name == call.Name && decl.Expr.FuncDecl != nil &&
			len(decl.Expr.FuncDecl.TypeParams) > 0 {
			return decl, program
		}
	}
	return nil, nil
}

func (g *Generator) instantiateGenericFunction(
	decl *ast.NodeVarDecl,
	program *ast.NodeProgram,
	call *ast.NodeFuncCall,
) (Symbol, error) {
	fd := decl.Expr.FuncDecl
	if len(call.TypeArgs) > 0 && len(call.TypeArgs) != len(fd.TypeParams) {
		return Symbol{}, g.error(fmt.Sprintf("function %s expects %d type argument(s), got %d",
			call.Name, len(fd.TypeParams), len(call.TypeArgs)), call.Pos)
	}

	restoreEnvironment, err := g.switchProgramEnvironment(program)
	if err != nil {
		return Symbol{}, g.error(err.Error(), call.Pos)
	}
	genericType, err := g.funcDeclType(fd)
	restoreEnvironment()
	if err != nil {
		return Symbol{}, g.error(err.Error(), call.Pos)
	}
	required := genericType.RequiredArgCount()
	if len(call.Args) < required || len(call.Args) > len(genericType.ParamTypes) {
		return Symbol{}, g.error(fmt.Sprintf("'%s' expects %d to %d argument(s), got %d",
			call.Name, required, len(genericType.ParamTypes), len(call.Args)), call.Pos)
	}

	typeArgs := make(map[string]types.Type, len(fd.TypeParams))
	if len(call.TypeArgs) > 0 {
		for i, param := range fd.TypeParams {
			argType := g.typeChecker.ParseTypeString(call.TypeArgs[i])
			if argType == nil {
				return Symbol{}, g.error(fmt.Sprintf("unknown type argument %q", call.TypeArgs[i]), call.Pos)
			}
			typeArgs[param] = argType
		}
	} else {
		argTypes := make([]types.Type, len(call.Args))
		for i, arg := range call.Args {
			argTypes[i] = g.typeChecker.InferType(&arg)
			if argTypes[i] == nil {
				return Symbol{}, g.error(fmt.Sprintf("cannot determine type of argument %d to function %s",
					i+1, call.Name), call.Pos)
			}
		}
		inferred, err := typesys.InferTypeArguments(genericType, argTypes)
		if err != nil {
			return Symbol{}, g.error(err.Error(), call.Pos)
		}
		typeArgs = inferred
	}
	typeArgNames := make([]string, len(fd.TypeParams))
	for i, param := range fd.TypeParams {
		typeArgNames[i] = specializationIdentity(typeArgs[param])
	}
	key := programPath(program) + "|" + decl.Name + "|" + strings.Join(typeArgNames, ",")
	if sym, ok := g.genericFunctions[key]; ok {
		return sym, nil
	}

	specialized := cloneSpecializedFunctionDecl(fd, typeArgs)

	fnType := specializeFunctionType(genericType, typeArgs)
	fnType.Defaults = make([]*ast.NodeExpression, len(specialized.Params))
	for i := range specialized.Params {
		fnType.Defaults[i] = specialized.Params[i].Default
	}
	for i, arg := range call.Args {
		if i >= len(fnType.ParamTypes) {
			break
		}
		argType := g.typeChecker.InferType(&arg)
		paramType := fnType.ParamTypes[i]
		if argType == nil {
			return Symbol{}, g.error(fmt.Sprintf("cannot determine type of argument %d to function %s",
				i+1, call.Name), call.Pos)
		}
		if !argType.Equals(paramType) && !typesys.TryCoerce(argType, paramType) {
			return Symbol{}, g.error(fmt.Sprintf("function %s argument %d: expected %s, got %s",
				call.Name, i+1, paramType.Name(), argType.Name()), call.Pos)
		}
	}

	restoreEnvironment, err = g.switchProgramEnvironment(program)
	if err != nil {
		return Symbol{}, g.error(err.Error(), call.Pos)
	}
	name := fmt.Sprintf("%s_generic_%d", g.functionName(decl.Name, decl.Pos), len(g.genericFunctions))
	fnValue := llvm.AddFunction(g.module, name, g.llvmFunctionType(fnType))
	sym := Symbol{llvmValue: fnValue, isConst: true, symbolType: fnType}
	g.genericFunctions[key] = sym
	err = g.emitFuncBody(specialized, fnType, fnValue, decl.Name)
	restoreEnvironment()
	if err != nil {
		delete(g.genericFunctions, key)
		return Symbol{}, err
	}
	return sym, nil
}

func (g *Generator) switchProgramEnvironment(program *ast.NodeProgram) (func(), error) {
	modulePath := programPath(program)
	environment, exists := g.moduleEnvironments[modulePath]
	if !exists {
		return nil, fmt.Errorf("missing code generation environment for module %q", modulePath)
	}

	previousProgram := g.currentProgram
	previousScope := g.scope
	previousGlobalScope := g.globalScope
	previousTypeChecker := g.typeChecker

	g.currentProgram = program
	g.scope = environment.globalScope
	g.globalScope = environment.globalScope
	g.typeChecker = environment.typeChecker

	return func() {
		g.currentProgram = previousProgram
		g.scope = previousScope
		g.globalScope = previousGlobalScope
		g.typeChecker = previousTypeChecker
	}, nil
}

func specializeFunctionType(fnType *typesys.FunctionType, typeArgs map[string]types.Type) *typesys.FunctionType {
	specialized := *fnType
	specialized.TypeParams = nil
	specialized.ParamTypes = make([]types.Type, len(fnType.ParamTypes))
	for i, paramType := range fnType.ParamTypes {
		specialized.ParamTypes[i] = substituteGenericType(paramType, typeArgs)
	}
	specialized.ReturnType = substituteGenericType(fnType.ReturnType, typeArgs)
	specialized.Defaults = append([]*ast.NodeExpression(nil), fnType.Defaults...)
	return &specialized
}

func specializationIdentity(typ types.Type) string {
	if typ == nil {
		return "<nil>"
	}
	switch typ := typ.(type) {
	case *typesys.PointerType:
		return "*" + specializationIdentity(typ.PointsTo)
	case *typesys.ArrayType:
		return fmt.Sprintf("[%d]%s", typ.Length, specializationIdentity(typ.ElementType))
	default:
		return typ.Name()
	}
}

func substituteGenericType(typ types.Type, typeArgs map[string]types.Type) types.Type {
	switch typ := typ.(type) {
	case *typesys.TypeParameter:
		if specialized, exists := typeArgs[typ.ParamName]; exists {
			return specialized
		}
	case *typesys.PointerType:
		return &typesys.PointerType{PointsTo: substituteGenericType(typ.PointsTo, typeArgs)}
	case *typesys.ArrayType:
		return &typesys.ArrayType{
			ElementType: substituteGenericType(typ.ElementType, typeArgs),
			Length:      typ.Length,
		}
	case *typesys.FunctionType:
		bindings := make(map[string]types.Type, len(typeArgs))
		for name, boundType := range typeArgs {
			bindings[name] = boundType
		}
		for _, name := range typ.TypeParams {
			delete(bindings, name)
		}
		specialized := *typ
		specialized.ParamTypes = make([]types.Type, len(typ.ParamTypes))
		for i, paramType := range typ.ParamTypes {
			specialized.ParamTypes[i] = substituteGenericType(paramType, bindings)
		}
		specialized.ReturnType = substituteGenericType(typ.ReturnType, bindings)
		specialized.Defaults = append([]*ast.NodeExpression(nil), typ.Defaults...)
		return &specialized
	}
	return typ
}

func specializeTypeName(typeName string, typeArgs map[string]types.Type) string {
	if concrete, ok := typeArgs[typeName]; ok {
		return concrete.Name()
	}
	if strings.HasPrefix(typeName, "*") {
		return "*" + specializeTypeName(typeName[1:], typeArgs)
	}
	if close := strings.IndexByte(typeName, ']'); strings.HasPrefix(typeName, "[") && close >= 0 {
		return typeName[:close+1] + specializeTypeName(typeName[close+1:], typeArgs)
	}
	return typeName
}
