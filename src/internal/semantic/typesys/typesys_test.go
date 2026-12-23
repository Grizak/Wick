package typesys_test

import (
	"testing"

	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/semantic/typesys"
	"github.com/Grizak/Wick/src/internal/types"
)

func TestSumTypeConstructorsAndExhaustiveMatch(t *testing.T) {
	checker := typesys.NewTypeChecker()
	resultType := "Result"
	payloadType := "i64"
	messageType := "string"
	valueName := "value"
	program := &ast.NodeProgram{Statements: []ast.NodeStatement{
		{SumType: &ast.NodeSumType{Name: "Result", Variants: []ast.NodeVariant{{Name: "Ok", Payload: &payloadType}, {Name: "Err", Payload: &messageType}}}},
		{VarDecl: &ast.NodeVarDecl{Name: "result", Type: &resultType, Expr: ast.NodeExpression{FuncCall: &ast.NodeFuncCall{Module: "Result", Name: "Ok", Args: []ast.NodeExpression{{IntLit: intPtr(42)}}}}}},
		{Match: &ast.NodeMatch{Expr: ast.NodeExpression{Ident: strPtr("result")}, Arms: []ast.NodeMatchArm{
			{Variant: "Ok", Binding: &valueName, Body: ast.NodeBlock{Statements: []ast.NodeStatement{{Exit: &ast.NodeExit{Expr: ast.NodeExpression{Ident: &valueName}}}}}},
			{Variant: "Err", Binding: strPtr("message")},
		}}},
	}}
	checker.CheckProgram(program)
	if len(checker.Diags) != 0 {
		t.Fatalf("valid sum type program produced diagnostics: %v", checker.Diags)
	}
}

func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }

func TestParseTypeString(t *testing.T) {
	checker := typesys.NewTypeChecker()
	tests := []struct {
		input string
		name  string
		llvm  string
		size  int
	}{
		{input: "i32", name: "i32", llvm: "i32", size: 4},
		{input: "i64", name: "int", llvm: "i64", size: 8},
		{input: "f64", name: "float", llvm: "double", size: 8},
		{input: "bool", name: "bool", llvm: "i1", size: 1},
		{input: "string", name: "string", llvm: "i8*", size: 8},
		{input: "*i32", name: "*i32", llvm: "i32*", size: 8},
		{input: "[3]i32", name: "[3]i32", llvm: "[3 x i32]", size: 12},
		{input: "[2]*i64", name: "[2]*int", llvm: "[2 x i64*]", size: 16},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := checker.ParseTypeString(tt.input)
			for _, diag := range checker.Diags {
				if diag.Err != nil {
					t.Fatalf("ParseTypeString(%q): %v", tt.input, diag.Err)
				}
			}
			if got.Name() != tt.name || got.LLVMType() != tt.llvm || got.SizeBytes() != tt.size {
				t.Errorf("type = (%q, %q, %d), want (%q, %q, %d)",
					got.Name(), got.LLVMType(), got.SizeBytes(), tt.name, tt.llvm, tt.size)
			}
		})
	}

	for _, invalid := range []string{"unknown", "[x]i32", "[3i32", "*"} {
		t.Run(invalid, func(t *testing.T) {
			checker.Diags = nil
			got := checker.ParseTypeString(invalid)

			if got != nil {
				t.Errorf("ParseTypeString(%q) = %v, want nil", invalid, got)
			}
			if len(checker.Diags) == 0 || checker.Diags[0].Err == nil {
				t.Errorf("ParseTypeString(%q) produced no error diagnostic, want one", invalid)
			}
		})
	}
}

func TestParseFunctionTypeString(t *testing.T) {
	checker := typesys.NewTypeChecker()
	got := checker.ParseTypeString("fn() -> int")
	want := &typesys.FunctionType{
		ParamTypes: nil,
		ReturnType: &typesys.Int64Type{},
	}
	if got == nil || !got.Equals(want) {
		t.Fatalf("ParseTypeString(fn() -> int) = %v, want %v", got, want)
	}

	got = checker.ParseTypeString("fn(fn() -> int, string) -> bool")
	want = &typesys.FunctionType{
		ParamTypes: []types.Type{
			&typesys.FunctionType{ReturnType: &typesys.Int64Type{}},
			&typesys.StringType{},
		},
		ReturnType: &typesys.BoolType{},
	}
	if got == nil || !got.Equals(want) {
		t.Fatalf("ParseTypeString(nested function type) = %v, want %v", got, want)
	}
}

func TestTypeEnvironmentScopesAndCoercion(t *testing.T) {
	parent := typesys.NewTypeEnvironment()
	parent.Define("value", &typesys.Int32Type{})
	child := parent.Child()

	if got, ok := child.Lookup("value"); !ok || !got.Equals(&typesys.Int32Type{}) {
		t.Fatalf("child did not inherit parent value: (%v, %v)", got, ok)
	}
	child.Define("value", &typesys.FloatType{})
	if got, ok := child.Lookup("value"); !ok || !got.Equals(&typesys.FloatType{}) {
		t.Fatalf("child shadowing failed: (%v, %v)", got, ok)
	}
	if got, ok := parent.Lookup("value"); !ok || !got.Equals(&typesys.Int32Type{}) {
		t.Fatalf("child definition changed parent value: (%v, %v)", got, ok)
	}
	if _, ok := parent.Lookup("missing"); ok {
		t.Fatal("lookup found an undefined name")
	}

	if !typesys.TryCoerce(&typesys.Int32Type{}, &typesys.FloatType{}) {
		t.Error("numeric coercion rejected")
	}
	if typesys.TryCoerce(&typesys.StringType{}, &typesys.Int32Type{}) {
		t.Error("incompatible coercion accepted")
	}
	if !typesys.TryCoerce(typesys.VoidType{}, &typesys.VoidType{}) {
		t.Error("equal types rejected")
	}

	var _ types.Type = &typesys.ArrayType{ElementType: &typesys.Int32Type{}, Length: 2}
}

func TestCheckVarDeclUnknownTypeReportsDiagnostic(t *testing.T) {
	checker := typesys.NewTypeChecker()
	unknown := "MissingType"
	program := &ast.NodeProgram{Statements: []ast.NodeStatement{{
		VarDecl: &ast.NodeVarDecl{
			Name: "value",
			Type: &unknown,
			Expr: ast.NodeExpression{IntLit: intPtr(1)},
		},
	}}}

	checker.CheckProgram(program)
	if len(checker.Diags) == 0 || checker.Diags[0].Err == nil {
		t.Fatal("unknown declared type produced no diagnostic")
	}
}

func TestLocalSumTypeIsScopedToItsBlock(t *testing.T) {
	checker := typesys.NewTypeChecker()
	local := &ast.NodeSumType{Name: "Local", Variants: []ast.NodeVariant{{Name: "Present"}}}
	program := &ast.NodeProgram{Statements: []ast.NodeStatement{{Block: &ast.NodeBlock{Statements: []ast.NodeStatement{
		{SumType: local},
		{VarDecl: &ast.NodeVarDecl{Name: "value", Expr: ast.NodeExpression{FuncCall: &ast.NodeFuncCall{Module: "Local", Name: "Present"}}}},
	}}}}}
	checker.CheckProgram(program)
	if len(checker.Diags) != 0 {
		t.Fatalf("local sum type produced diagnostics: %v", checker.Diags)
	}
	if _, _, _, ok := checker.SumVariant("Local", "Present"); ok {
		t.Fatal("local sum type escaped its block scope")
	}
}
