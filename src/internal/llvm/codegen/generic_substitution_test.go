package codegen

import (
	"errors"
	"testing"

	"github.com/Grizak/Wick/src/internal/lexer"
	"github.com/Grizak/Wick/src/internal/parser"
	"github.com/Grizak/Wick/src/internal/semantic/typesys"
	"github.com/Grizak/Wick/src/internal/types"
)

func TestSpecializationIdentity(t *testing.T) {
	tests := []struct {
		name string
		typ  types.Type
		want string
	}{
		{name: "primitive", typ: &typesys.StringType{}, want: "string"},
		{name: "pointer", typ: &typesys.PointerType{PointsTo: &typesys.Int32Type{}}, want: "*i32"},
		{name: "array", typ: &typesys.ArrayType{ElementType: &typesys.Float64Type{}, Length: 4}, want: "[4]float"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := specializationIdentity(test.typ); got != test.want {
				t.Errorf("specializationIdentity() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCloneSpecializedFunctionDeclSubstitutesScopedBodyTypes(t *testing.T) {
	source := `fn outer<T>(value: T): T {
	let local: T = value
	let callback = fn<U>(item: T, other: U): T {
		let nested: T = item
		return identity<T>(nested)
	}
	let shadow = fn<T>(item: T): T {
		let nested: T = item
		return identity<T>(nested)
	}
	return value
}`
	lex := lexer.NewLexer(source, "generic.wk")
	tokens := make(chan types.LexerResult, 4096)
	go lex.Tokenize(tokens)
	program, diagnostics := parser.NewParser().Parse(tokens, ".")
	if len(diagnostics) > 0 {
		var err error
		for _, diagnostic := range diagnostics {
			err = errors.Join(err, diagnostic.Err)
		}
		t.Fatalf("parse test function: %v", err)
	}
	original := program.Statements[0].VarDecl.Expr.FuncDecl
	specialized := cloneSpecializedFunctionDecl(original, map[string]types.Type{"T": &typesys.StringType{}})

	if specialized.TypeParams != nil || *specialized.Params[0].Type != "string" ||
		*specialized.ReturnType != "string" {
		t.Fatalf("root signature was not specialized: %#v", specialized)
	}
	if got := *specialized.Body.Statements[0].VarDecl.Type; got != "string" {
		t.Errorf("local annotation = %q, want string", got)
	}

	callback := specialized.Body.Statements[1].VarDecl.Expr.FuncDecl
	if *callback.Params[0].Type != "string" || *callback.Params[1].Type != "U" ||
		*callback.ReturnType != "string" || *callback.Body.Statements[0].VarDecl.Type != "string" {
		t.Errorf("nested signature or annotation was not specialized: %#v", callback)
	}
	call := callback.Body.Statements[1].Return.Expr.FuncCall
	if call == nil || len(call.TypeArgs) != 1 || call.TypeArgs[0] != "string" {
		t.Errorf("nested explicit type arguments = %#v, want [string]", call)
	}

	shadow := specialized.Body.Statements[2].VarDecl.Expr.FuncDecl
	if shadow.TypeParams[0] != "T" || *shadow.Params[0].Type != "T" ||
		*shadow.ReturnType != "T" || *shadow.Body.Statements[0].VarDecl.Type != "T" {
		t.Errorf("nested T declaration did not shadow outer T: %#v", shadow)
	}
	shadowCall := shadow.Body.Statements[1].Return.Expr.FuncCall
	if shadowCall == nil || shadowCall.TypeArgs[0] != "T" {
		t.Errorf("type argument in shadowed scope = %#v, want T", shadowCall)
	}

	if *original.Params[0].Type != "T" || *original.ReturnType != "T" ||
		*original.Body.Statements[0].VarDecl.Type != "T" {
		t.Errorf("specialization mutated original function: %#v", original)
	}
	originalCall := original.Body.Statements[1].VarDecl.Expr.FuncDecl.Body.Statements[1].Return.Expr.FuncCall
	if originalCall == nil || originalCall.TypeArgs[0] != "T" {
		t.Errorf("specialization mutated original nested call: %#v", originalCall)
	}
	if specialized.Body.Statements[0].VarDecl == original.Body.Statements[0].VarDecl {
		t.Error("specialized body shares its local declaration with the original")
	}
}
