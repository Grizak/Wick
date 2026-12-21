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

func TestImportedGenericUsesItsModuleEnvironment(t *testing.T) {
	dir := t.TempDir()
	modulePath := filepath.Join(dir, "library.wk")
	moduleSource := `fn helper(value: string) {
}
fn convert<T>(value: T) {
	helper("from library")
}`
	if err := os.WriteFile(modulePath, []byte(moduleSource), 0600); err != nil {
		t.Fatal(err)
	}

	rootPath := filepath.Join(dir, "main.wk")
	rootSource := `import "library.wk"
fn helper(value: i64) {
}
fn main(): i32 {
	library.convert<string>("from caller")
	return 0
}`
	lex := lexer.NewLexer(rootSource, rootPath)
	tokens := make(chan types.LexerResult, 4096)
	go lex.Tokenize(tokens)
	program, diagnostics := parser.NewParser().Parse(tokens, dir)
	if len(diagnostics) > 0 {
		var err error
		for _, diagnostic := range diagnostics {
			err = errors.Join(err, diagnostic.Err)
		}
		t.Fatalf("parse test program: %v", err)
	}
	if diagnostics := analysis.NewAnalyzer().CheckProgram(&program); len(diagnostics) > 0 {
		var err error
		for _, diagnostic := range diagnostics {
			err = errors.Join(err, diagnostic.Err)
		}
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
	start := strings.Index(ir, "define void @wick_library_convert_generic_")
	if start < 0 {
		t.Fatalf("generated IR has no specialized library.convert function:\n%s", ir)
	}
	end := strings.Index(ir[start:], "\n}")
	if end < 0 {
		t.Fatalf("specialized library.convert function has no closing brace:\n%s", ir[start:])
	}
	body := ir[start : start+end]
	if !strings.Contains(body, "call void @wick_library_helper") {
		t.Errorf("specialized body did not resolve library.helper:\n%s", body)
	}
	if strings.Contains(body, "wick_main_helper") {
		t.Errorf("specialized body resolved caller helper instead:\n%s", body)
	}
}

func TestGenericDefaultCanResolveLaterOrdinaryFunction(t *testing.T) {
	source := `fn generic<T>(value: i64 = seed()): i64 {
	return value
}
fn seed(): i64 {
	return 7
}
fn main(): i32 {
	let value = generic<string>()
	return 0
}`
	lex := lexer.NewLexer(source, "main.wk")
	tokens := make(chan types.LexerResult, 4096)
	go lex.Tokenize(tokens)
	program, diagnostics := parser.NewParser().Parse(tokens, ".")
	if len(diagnostics) > 0 {
		var err error
		for _, diagnostic := range diagnostics {
			err = errors.Join(err, diagnostic.Err)
		}
		t.Fatalf("parse test program: %v", err)
	}
	if diagnostics := analysis.NewAnalyzer().CheckProgram(&program); len(diagnostics) > 0 {
		var err error
		for _, diagnostic := range diagnostics {
			err = errors.Join(err, diagnostic.Err)
		}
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
	if !strings.Contains(ir, "wick_main_generic_generic_") {
		t.Fatalf("generated IR has no specialized generic function:\n%s", ir)
	}
	if !strings.Contains(ir, "call i64 @wick_main_seed") {
		t.Errorf("generic default did not call seed:\n%s", ir)
	}
}

func TestGenericInitializerUsesSpecializedReturnType(t *testing.T) {
	source := `fn main(): i32 {
	let message: string = identity<string>("initialized")
	return 0
}
fn identity<T>(value: T): T {
	return value
}`
	lex := lexer.NewLexer(source, "main.wk")
	tokens := make(chan types.LexerResult, 4096)
	go lex.Tokenize(tokens)
	program, diagnostics := parser.NewParser().Parse(tokens, ".")
	if len(diagnostics) > 0 {
		var err error
		for _, diagnostic := range diagnostics {
			err = errors.Join(err, diagnostic.Err)
		}
		t.Fatalf("parse test program: %v", err)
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
	if !strings.Contains(ir, "wick_main_identity_generic_") {
		t.Errorf("generated IR has no specialized identity function:\n%s", ir)
	}
	if strings.Contains(ir, "@wick_main_identity(") {
		t.Errorf("generated IR contains an unspecialized identity function:\n%s", ir)
	}
}

func TestGenericRecursiveCallsReuseAndInferSpecializations(t *testing.T) {
	source := `fn recur<T>(value: T) {
	recur<T>(value)
	recur(1)
}
fn main(): i32 {
	recur<string>("start")
	return 0
}`
	lex := lexer.NewLexer(source, "main.wk")
	tokens := make(chan types.LexerResult, 4096)
	go lex.Tokenize(tokens)
	program, diagnostics := parser.NewParser().Parse(tokens, ".")
	if len(diagnostics) > 0 {
		var err error
		for _, diagnostic := range diagnostics {
			err = errors.Join(err, diagnostic.Err)
		}
		t.Fatalf("parse test program: %v", err)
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
	if got := strings.Count(ir, "define void @wick_main_recur_generic_"); got != 2 {
		t.Fatalf("generated %d recursive specializations, want 2:\n%s", got, ir)
	}
	for _, name := range []string{"wick_main_recur_generic_0", "wick_main_recur_generic_1"} {
		if !strings.Contains(ir, "call void @"+name+"(") {
			t.Errorf("generated IR has no recursive call to %s:\n%s", name, ir)
		}
	}
}

func TestGenericFunctionSpecializesWithFunctionExpressionType(t *testing.T) {
	source := `fn identity<T>(value: T): T {
		let copied: T = value
		return copied
	}
	fn main(): i32 {
		let callback = fn(): i32 {
			return 1
		}
		let returned = identity(callback)
		return 0
	}`
	lex := lexer.NewLexer(source, "main.wk")
	tokens := make(chan types.LexerResult, 4096)
	go lex.Tokenize(tokens)
	program, diagnostics := parser.NewParser().Parse(tokens, ".")
	if len(diagnostics) > 0 {
		var err error
		for _, diagnostic := range diagnostics {
			err = errors.Join(err, diagnostic.Err)
		}
		t.Fatalf("parse test program: %v", err)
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

	if !strings.Contains(mod.String(), "wick_main_identity_generic_") {
		t.Fatalf("generated IR has no specialized identity function:\n%s", mod.String())
	}
}
