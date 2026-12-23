package codegen

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Grizak/Wick/src/internal/lexer"
	"github.com/Grizak/Wick/src/internal/parser"
	"github.com/Grizak/Wick/src/internal/semantic/analysis"
	"github.com/Grizak/Wick/src/internal/target"
	"github.com/Grizak/Wick/src/internal/types"
	"tinygo.org/x/go-llvm"
)

func TestGenerateBuildsVerifiedLLVMModule(t *testing.T) {
	source := `fn add(a: i64, b: i64 = 2): i64 {
	return a + b
}

fn increment(value: i32): i32 {
	return value + 1
}
fn main(): i32 {
	let callback = fn(): i64 {
		return 3
	}
	let result = add(5)
	let narrow: i32 = increment(1)
	narrow = narrow + 1
	if result > 4 {
		result = result + 1
	} else {
		result = result + 2
	}
	for let i = 0; i < 2; i = i + 1 {
		if i == 1 {
			break
		}
	}
	return narrow
}
`

	lex := lexer.NewLexer(source, "test.wk")
	tokens := make(chan types.LexerResult, 4096)
	go lex.Tokenize(tokens)

	program, diags := parser.NewParser().Parse(tokens, ".")
	if len(diags) > 0 {
		var err error
		for _, diag := range diags {
			err = errors.Join(err, diag.Err)
		}
		t.Fatalf("parse test program: %v", err)
	}

	ctx := llvm.NewContext()
	defer ctx.Dispose()
	mod := ctx.NewModule("test.wk")
	defer mod.Dispose()
	builder := ctx.NewBuilder()
	defer builder.Dispose()

	target, err := target.NewTarget("linux/amd64")
	if err != nil {
		t.Fatalf("create target: %v", err)
	}
	if err := NewGenerator(&program).Generate(mod, target, builder, ctx); err != nil {
		t.Fatalf("generate LLVM module: %v", err)
	}

	ir := mod.String()
	if strings.Contains(ir, "define i32 @main()") {
		t.Errorf("generated IR should not define the runtime main function:\n%s", ir)
	}
	for _, expected := range []string{
		"define i32 @wick_main_main",
		"define i64 @wick_main_add",
		"define i32 @wick_main_increment",
		"@wick_main_anonymous_",
		"br i1",
	} {
		if !strings.Contains(ir, expected) {
			t.Errorf("generated IR does not contain %q:\n%s", expected, ir)
		}
	}
}

func TestGenerateSumTypesAndMatch(t *testing.T) {
	source := `type Result = Ok(i64) | Err(string)
fn preserve(result: Result): Result {
	return result
}
fn main(): i32 {
	let result: Result = preserve(Result.Err("bad"))
	match result {
		Ok(value) { exit(value) }
		Err(message) { exit(1) }
	}
	return 0
}`
	lex := lexer.NewLexer(source, "sum.wk")
	tokens := make(chan types.LexerResult, 4096)
	go lex.Tokenize(tokens)
	program, diags := parser.NewParser().Parse(tokens, ".")
	if len(diags) != 0 {
		t.Fatalf("parse sum program: %v", diags)
	}
	if diags := analysis.NewAnalyzer().CheckProgram(&program); len(diags) != 0 {
		t.Fatalf("analyze sum program: %v", diags)
	}

	ctx := llvm.NewContext()
	defer ctx.Dispose()
	mod := ctx.NewModule("sum.wk")
	defer mod.Dispose()
	builder := ctx.NewBuilder()
	defer builder.Dispose()
	target, err := target.NewTarget("linux/amd64")
	if err != nil {
		t.Fatal(err)
	}
	if err := NewGenerator(&program).Generate(mod, target, builder, ctx); err != nil {
		t.Fatalf("generate sum program: %v", err)
	}
	ir := mod.String()
	for _, expected := range []string{"{ i32, i64 }", "extractvalue", "switch i32", "inttoptr"} {
		if !strings.Contains(ir, expected) {
			t.Errorf("sum IR lacks %q:\n%s", expected, ir)
		}
	}
}

func TestGenerateEmitsImportedModuleFunctions(t *testing.T) {
	dir := t.TempDir()
	modulePath := filepath.Join(dir, "math.wk")
	if err := os.WriteFile(modulePath, []byte(`fn add(a: i64, b: i64): i64 {
	return a + b
}`), 0600); err != nil {
		t.Fatal(err)
	}
	wrapperPath := filepath.Join(dir, "arithmetic.wk")
	if err := os.WriteFile(wrapperPath, []byte(`import "math.wk"
fn addFive(value: i64): i64 {
	return math.add(value, 5)
}`), 0600); err != nil {
		t.Fatal(err)
	}
	rootPath := filepath.Join(dir, "main.wk")
	source := `import "arithmetic.wk"
fn main(): i32 {
	let result = arithmetic.addFive(5)
	return 0
}`

	lex := lexer.NewLexer(source, rootPath)
	tokens := make(chan types.LexerResult, 4096)
	go lex.Tokenize(tokens)
	program, diags := parser.NewParser().Parse(tokens, filepath.Dir(rootPath))
	if len(diags) > 0 {
		var err error
		for _, diag := range diags {
			err = errors.Join(err, diag.Err)
		}
		t.Fatalf("parse test program: %v", err)
	}
	if err := analysis.NewAnalyzer().CheckProgram(&program); err != nil {
		t.Fatalf("analyze test program: %v", err)
	}

	ctx := llvm.NewContext()
	defer ctx.Dispose()
	mod := ctx.NewModule("main.wk")
	defer mod.Dispose()
	builder := ctx.NewBuilder()
	defer builder.Dispose()

	target, err := target.NewTarget("linux/amd64")
	if err != nil {
		t.Fatalf("create target: %v", err)
	}
	if err := NewGenerator(&program).Generate(mod, target, builder, ctx); err != nil {
		t.Fatalf("generate LLVM module: %v", err)
	}

	ir := mod.String()
	if strings.Contains(ir, "define i32 @main()") {
		t.Errorf("generated IR should not define the runtime main function:\n%s", ir)
	}
	for _, expected := range []string{
		"define i32 @wick_main_main",
		"define i64 @wick_math_add",
		"define i64 @wick_arithmetic_addFive",
		"call i64 @wick_math_add",
		"call i64 @wick_arithmetic_addFive",
	} {
		if !strings.Contains(ir, expected) {
			t.Errorf("generated IR does not contain %q:\n%s", expected, ir)
		}
	}
}
