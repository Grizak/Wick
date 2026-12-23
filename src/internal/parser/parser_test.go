package parser_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/lexer"
	"github.com/Grizak/Wick/src/internal/parser"
	"github.com/Grizak/Wick/src/internal/types"
)

func TestParsePreservesProgramAndExpressionStructure(t *testing.T) {
	program := parse(t, "sample.wk", `let answer: i64 = 2 + 3 * 4
exit(answer)`)
	if len(program.Statements) != 2 {
		t.Fatalf("got %d statements, want 2", len(program.Statements))
	}

	decl := program.Statements[0].VarDecl
	if decl == nil || decl.Name != "answer" || decl.Type == nil || *decl.Type != "i64" {
		t.Fatalf("unexpected variable declaration: %#v", program.Statements[0])
	}
	sum := decl.Expr.BinExpr
	if sum == nil || sum.Op != types.BinOpAdd {
		t.Fatalf("initializer root = %#v, want addition", decl.Expr)
	}
	product := sum.Right.BinExpr
	if product == nil || product.Op != types.BinOpMul {
		t.Fatalf("right operand = %#v, want multiplication", sum.Right)
	}
	if *sum.Left.IntLit != 2 || *product.Left.IntLit != 3 || *product.Right.IntLit != 4 {
		t.Fatalf("unexpected arithmetic operands: %#v", decl.Expr)
	}

	exit := program.Statements[1].Exit
	if exit == nil || exit.Expr.Ident == nil || *exit.Expr.Ident != "answer" {
		t.Fatalf("unexpected exit statement: %#v", program.Statements[1])
	}
}

func TestParseSumTypeConstructionAndMatch(t *testing.T) {
	program := parse(t, "sum.wk", `type Result = Ok(i64) | Err(string)
fn main(): i32 {
	let result: Result = Result.Ok(42)
	match result {
		Ok(value) { exit(value) }
		Err(message) { exit(1) }
	}
	return 0
}`)
	if got := program.Statements[0].SumType; got == nil || got.Name != "Result" || len(got.Variants) != 2 || got.Variants[0].Payload == nil || *got.Variants[0].Payload != "i64" {
		t.Fatalf("sum declaration = %#v", program.Statements[0])
	}
	main := program.Statements[1].VarDecl.Expr.FuncDecl
	decl := main.Body.Statements[0].VarDecl
	if decl.Expr.FuncCall == nil || decl.Expr.FuncCall.Module != "Result" || decl.Expr.FuncCall.Name != "Ok" {
		t.Fatalf("constructor call = %#v", decl.Expr)
	}
	match := main.Body.Statements[1].Match
	if match == nil || len(match.Arms) != 2 || match.Arms[0].Binding == nil || *match.Arms[0].Binding != "value" {
		t.Fatalf("match statement = %#v", main.Body.Statements[1])
	}
}

func TestParseGenericFunctionDeclarationAndCall(t *testing.T) {
	program := parse(t, "generic.wk", `fn identity<T>(value: T): T {
	return value
}
fn main(): i32 {
	let message = identity<string>("hello")
	return 0
}`)
	if len(program.Statements) != 2 {
		t.Fatalf("got %d statements, want 2", len(program.Statements))
	}

	identity := program.Statements[0].VarDecl.Expr.FuncDecl
	if identity == nil || len(identity.TypeParams) != 1 || identity.TypeParams[0] != "T" {
		t.Fatalf("generic declaration type parameters = %#v, want [T]", identity)
	}
	main := program.Statements[1].VarDecl.Expr.FuncDecl
	if main == nil || len(main.Body.Statements) == 0 {
		t.Fatalf("unexpected main declaration: %#v", program.Statements[1])
	}
	call := main.Body.Statements[0].VarDecl.Expr.FuncCall
	if call == nil || call.Name != "identity" || len(call.TypeArgs) != 1 || call.TypeArgs[0] != "string" {
		t.Fatalf("generic call = %#v, want identity<string>(...)", call)
	}
}

func TestParseComparisonBeforeEOFAfterTypeArgumentLookahead(t *testing.T) {
	program := parse(t, "comparison.wk", "let value = a < missing")
	expr := program.Statements[0].VarDecl.Expr
	comparison := expr.BinExpr
	if comparison == nil || comparison.Op != types.BinOpLt {
		t.Fatalf("initializer = %#v, want a less-than comparison", expr)
	}
	if comparison.Left.Ident == nil || *comparison.Left.Ident != "a" {
		t.Fatalf("left operand = %#v, want identifier a", comparison.Left)
	}
	if comparison.Right.Ident == nil || *comparison.Right.Ident != "missing" {
		t.Fatalf("right operand = %#v, want identifier missing", comparison.Right)
	}
}

func TestParseGenericFunctionTypeParameterNames(t *testing.T) {
	t.Run("distinct parameters", func(t *testing.T) {
		program := parse(t, "generic.wk", `fn pair<T, U>(first: T, second: U) {
}`)
		got := program.Statements[0].VarDecl.Expr.FuncDecl.TypeParams
		if len(got) != 2 || got[0] != "T" || got[1] != "U" {
			t.Fatalf("type parameters = %#v, want [T U]", got)
		}
	})

	t.Run("duplicate parameter", func(t *testing.T) {
		program, err := parseWithError(t, "generic.wk", `fn duplicate<T, T>(value: T) {
}`)
		if err == nil || !strings.Contains(err.Error(), "duplicate type parameter: T") {
			t.Fatalf("expected duplicate type parameter diagnostic, got %v", err)
		}
		got := program.Statements[0].VarDecl.Expr.FuncDecl.TypeParams
		if len(got) != 1 || got[0] != "T" {
			t.Fatalf("type parameters = %#v, want one T", got)
		}
	})
}

func TestParseReturnsLocatedSyntaxAndLexerErrors(t *testing.T) {
	t.Run("syntax error", func(t *testing.T) {
		_, err := parseWithError(t, "broken.wk", "let value =")
		if err == nil || !strings.Contains(err.Error(), "error:") {
			t.Fatalf("expected located syntax error, got %v", err)
		}
	})

	t.Run("lexer error", func(t *testing.T) {
		_, err := parseWithError(t, "broken.wk", "let value = $")
		if err == nil || !strings.Contains(err.Error(), "unexpected character") {
			t.Fatalf("expected lexer error, got %v", err)
		}
	})
}

func TestParseMatchTerminatesOnLexerError(t *testing.T) {
	done := make(chan error, 1)
	go func() {
		source := "match value { $"
		input := make(chan types.LexerResult, len([]rune(source))+1)
		lexer.NewLexer(source, "broken_match.wk").Tokenize(input)
		_, diags := parser.NewParser().Parse(input, ".")
		var err error
		for _, diag := range diags {
			err = errors.Join(err, diag.Err)
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "unexpected character") {
			t.Fatalf("expected lexer diagnostic for malformed match, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("parser did not terminate after lexer error inside match")
	}
}

func TestParseRequiresSeparatorsBetweenStatements(t *testing.T) {
	t.Run("semicolon separator", func(t *testing.T) {
		program := parse(t, "sample.wk", "let first = 1; let second = 2")
		if len(program.Statements) != 2 {
			t.Fatalf("got %d statements, want 2", len(program.Statements))
		}
	})

	t.Run("missing separator", func(t *testing.T) {
		_, err := parseWithError(t, "sample.wk", "let first = 1 let second = 2")
		if err == nil || !strings.Contains(err.Error(), "expected semicolon or newline") {
			t.Fatalf("expected separator error, got %v", err)
		}
	})
}

func TestParseBareIdentifierTerminatesWithError(t *testing.T) {
	cases := map[string]string{
		"in function body": "fn main(): i32 {\n foo\n return 0\n}\n",
		"top level":        "foo bar\n",
		"single":           "foo\n",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			done := make(chan error, 1)
			go func() {
				input := make(chan types.LexerResult, len([]rune(source))+1)
				lexer.NewLexer(source, "bare.wk").Tokenize(input)
				_, diags := parser.NewParser().Parse(input, ".")
				var err error
				for _, diag := range diags {
					err = errors.Join(err, diag.Err)
				}
				done <- err
			}()
			select {
			case err := <-done:
				if err == nil || !strings.Contains(err.Error(), "expected `=`, `(`, or type arguments after identifier") {
					t.Fatalf("expected bare identifier error, got %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("parser did not terminate on bare identifier")
			}
		})
	}
}

func parse(t *testing.T, filename, source string) ast.NodeProgram {
	t.Helper()
	program, err := parseWithError(t, filename, source)
	if err != nil {
		t.Fatalf("parse program: %v", err)
	}
	return program
}

func parseWithError(t *testing.T, filename, source string) (ast.NodeProgram, error) {
	t.Helper()
	input := make(chan types.LexerResult, len([]rune(source))+1)
	lexer.NewLexer(source, filename).Tokenize(input)
	ast, diags := parser.NewParser().Parse(input, filepath.Dir(filename))
	var err error
	for _, diag := range diags {
		err = errors.Join(err, diag.Err)
	}
	return ast, err
}
