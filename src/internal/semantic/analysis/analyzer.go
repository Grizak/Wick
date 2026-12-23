package analysis

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/lexer"
	"github.com/Grizak/Wick/src/internal/llvm/toolchain"
	"github.com/Grizak/Wick/src/internal/parser"
	"github.com/Grizak/Wick/src/internal/semantic/typesys"
	"github.com/Grizak/Wick/src/internal/types"
	"github.com/Grizak/Wick/src/internal/utils"
)

type Analyzer struct {
	programs       []*ast.NodeProgram
	programsByPath map[string]*ast.NodeProgram
	visiting       map[string]bool
	loaded         map[string]bool
	stack          []string
	Diags          []types.Diagnostic
}

func NewAnalyzer() *Analyzer {
	return &Analyzer{}
}

func (a *Analyzer) CheckProgram(prog *ast.NodeProgram) []types.Diagnostic {
	return a.CheckProgramWithExterns(prog, nil)
}

func (a *Analyzer) CheckProgramWithExterns(prog *ast.NodeProgram, externs []ast.NodeExtern) []types.Diagnostic {
	a.programs = nil
	a.programsByPath = make(map[string]*ast.NodeProgram)
	a.visiting = make(map[string]bool)
	a.loaded = make(map[string]bool)
	a.stack = nil
	a.validateTopLevelImports(prog)
	rootPath := prog.Dir
	for _, stmt := range prog.Statements {
		if stmt.Import != nil && stmt.Import.Pos.Filename != "" {
			rootPath = stmt.Import.Pos.Filename
			break
		}
	}
	rootPath, err := filepath.Abs(rootPath)
	if err != nil {
		a.AddDiag(types.Diagnostic{Err: fmt.Errorf("resolve source path %q: %w", prog.Dir, err)})
	}
	rootPath = filepath.Clean(rootPath)
	a.programsByPath[rootPath] = prog
	a.visiting[rootPath] = true
	a.stack = []string{rootPath}
	a.resolveImports(prog, rootPath)
	a.stack = nil
	delete(a.visiting, rootPath)
	a.loaded[rootPath] = true
	a.programs = append(a.programs, prog)

	for _, module := range a.programs {
		module.Statements = addExterns(module.Statements, externs)
	}

	for _, module := range a.programs {
		tc := typesys.NewTypeChecker()
		a.defineImportedModules(tc, module)
		tc.CheckProgram(module)
		a.AddDiag(tc.Diags...)
	}
	return a.Diags
}

func addExterns(statements []ast.NodeStatement, externs []ast.NodeExtern) []ast.NodeStatement {
	declared := make(map[string]bool)
	for _, stmt := range statements {
		switch {
		case stmt.Extern != nil:
			declared[stmt.Extern.Name] = true
		case stmt.VarDecl != nil && stmt.VarDecl.Expr.FuncDecl != nil:
			declared[stmt.VarDecl.Name] = true
		}
	}

	added := make([]ast.NodeStatement, 0, len(externs)+len(statements))
	for _, extern := range externs {
		// The runtime's main is a linker entry point; Wick's main is its implementation.
		if extern.Name == "main" || declared[extern.Name] {
			continue
		}
		externCopy := extern
		added = append(added, ast.NodeStatement{Extern: &externCopy})
		declared[extern.Name] = true
	}
	return append(added, statements...)
}

func (a *Analyzer) resolveImports(prog *ast.NodeProgram, currentPath string) {
	if prog == nil {
		return
	}

	namespaces := make(map[string]string)
	for i := range prog.Statements {
		importNode := prog.Statements[i].Import
		if importNode == nil {
			continue
		}

		utils.Debug(fmt.Sprintf("[resolveImports]: importNode.module=%s, resolvedPath=%s", importNode.Module, importNode.ResolvedPath))

		resolvedPath := importNode.Module
		if strings.HasPrefix(resolvedPath, "std/") {
			utils.Debug("std hit")
			dir, err := toolchain.StdlibPath()
			if err != nil {
				a.AddDiag(types.Diagnostic{Err: err})
			}
			utils.Debug(fmt.Sprintf("resolvedPath=%s", resolvedPath))
			trimmed := strings.TrimPrefix(resolvedPath, "std/")
			resolvedPath = filepath.Join(dir, strings.TrimSuffix(trimmed, ".wk"), trimmed)
			utils.Debug(fmt.Sprintf("resolvedPath=%s", resolvedPath))
		}
		if !filepath.IsAbs(resolvedPath) {
			resolvedPath = filepath.Join(filepath.Dir(currentPath), resolvedPath)
		}
		resolvedPath, err := filepath.Abs(resolvedPath)
		if err != nil {
			a.errorAt(prog.Dir, fmt.Sprintf("cannot resolve module path %q: %v", importNode.Module, err), importNode.Pos)
		}
		resolvedPath = filepath.Clean(resolvedPath)

		namespace := moduleNamespace(resolvedPath)
		if !validIdentifier(namespace) {
			a.errorAt(prog.Dir, fmt.Sprintf("module filename %q does not produce a valid namespace", filepath.Base(resolvedPath)), importNode.Pos)
		}
		if previousPath, exists := namespaces[namespace]; exists && previousPath != resolvedPath {
			a.errorAt(prog.Dir, fmt.Sprintf("multiple modules use namespace %q", namespace), importNode.Pos)
		}
		namespaces[namespace] = resolvedPath

		if a.visiting[resolvedPath] {
			cycle := append(append([]string(nil), a.stack...), resolvedPath)
			a.errorAt(prog.Dir, "cyclic module import: "+strings.Join(cycle, " -> "), importNode.Pos)
			continue
		}

		module, exists := a.programsByPath[resolvedPath]
		if !exists {
			module = a.parseModule(resolvedPath, prog.Dir, importNode)
			if module == nil {
				// parseModule should already have recorded a diagnostic.
				continue
			}
			a.programsByPath[resolvedPath] = module
		}

		importNode.Namespace = namespace
		importNode.ResolvedPath = resolvedPath
		importNode.Program = module

		if a.loaded[resolvedPath] {
			continue
		}
		a.visiting[resolvedPath] = true
		a.stack = append(a.stack, resolvedPath)
		a.resolveImports(module, resolvedPath)
		a.stack = a.stack[:len(a.stack)-1]
		delete(a.visiting, resolvedPath)
		a.loaded[resolvedPath] = true
		a.programs = append(a.programs, module)
	}
}

func (a *Analyzer) parseModule(path, importer string, importNode *ast.NodeImport) *ast.NodeProgram {
	content, err := os.ReadFile(path)
	if err != nil {
		a.errorAt(importer, fmt.Sprintf("failed to read module %q: %v", importNode.Module, err), importNode.Pos)
		return nil
	}

	lex := lexer.NewLexer(string(content), path)
	tokens := make(chan types.LexerResult, 4096)
	go lex.Tokenize(tokens)
	module, diags := parser.NewParser().Parse(tokens, filepath.Dir(path))
	a.AddDiag(diags...)
	a.validateTopLevelImports(&module)

	for _, stmt := range module.Statements {
		if stmt.Import != nil || (stmt.VarDecl != nil && stmt.VarDecl.Expr.FuncDecl != nil) {
			continue
		}
		a.errorAt(path, "imported modules may only contain function declarations and imports", stmtPosition(stmt))
	}
	return &module
}

func (a *Analyzer) validateTopLevelImports(program *ast.NodeProgram) []types.Diagnostic {
	a.validateStatements(program.Statements, true, program.Dir)
	return a.Diags
}

func (a *Analyzer) validateStatements(statements []ast.NodeStatement, topLevel bool, filename string) {
	for _, stmt := range statements {
		if stmt.Import != nil && !topLevel {
			a.errorAt(filename, "imports are only allowed at the top level", stmt.Import.Pos)
		}
		switch {
		case stmt.VarDecl != nil:
			a.validateExpressionImports(stmt.VarDecl.Expr, filename)
		case stmt.VarAssign != nil:
			a.validateExpressionImports(stmt.VarAssign.Expr, filename)
		case stmt.Block != nil:
			a.validateStatements(stmt.Block.Statements, false, filename)
		case stmt.If != nil:
			a.validateExpressionImports(stmt.If.Condition, filename)
			a.validateStatements(stmt.If.Then.Statements, false, filename)
			if stmt.If.Else != nil {
				a.validateStatements(stmt.If.Else.Statements, false, filename)
			}
		case stmt.For != nil:
			if stmt.For.Init != nil {
				a.validateStatements([]ast.NodeStatement{*stmt.For.Init}, false, filename)
			}
			if stmt.For.Condition != nil {
				a.validateExpressionImports(*stmt.For.Condition, filename)
			}
			if stmt.For.Post != nil {
				a.validateStatements([]ast.NodeStatement{*stmt.For.Post}, false, filename)
			}
			a.validateStatements(stmt.For.Body.Statements, false, filename)
		case stmt.Exit != nil:
			a.validateExpressionImports(stmt.Exit.Expr, filename)
		case stmt.Return != nil && stmt.Return.Expr != nil:
			a.validateExpressionImports(*stmt.Return.Expr, filename)
		}
	}
}

func (a *Analyzer) validateExpressionImports(expr ast.NodeExpression, filename string) {
	if expr.FuncDecl != nil {
		a.validateStatements(expr.FuncDecl.Body.Statements, false, filename)
	}
	if expr.BinExpr != nil {
		a.validateExpressionImports(expr.BinExpr.Left, filename)
		a.validateExpressionImports(expr.BinExpr.Right, filename)
		return
	}
	if expr.FuncCall != nil {
		for _, arg := range expr.FuncCall.Args {
			a.validateExpressionImports(arg, filename)
		}
	}
}

func (a *Analyzer) defineImportedModules(tc *typesys.TypeChecker, prog *ast.NodeProgram) {
	for _, stmt := range prog.Statements {
		if stmt.Import == nil || stmt.Import.Program == nil {
			continue
		}
		functions := make(map[string]types.Type)
		declaringChecker := typesys.NewTypeChecker()
		declaringChecker.RegisterSumTypes(stmt.Import.Program)
		a.defineImportedModules(declaringChecker, stmt.Import.Program)
		for _, moduleStmt := range stmt.Import.Program.Statements {
			decl := moduleStmt.VarDecl
			if decl == nil || decl.Expr.FuncDecl == nil {
				continue
			}
			expr := decl.Expr
			functionType := declaringChecker.InferType(&expr)
			if _, exists := functions[decl.Name]; exists {
				a.errorAt(stmt.Import.Program.Dir, fmt.Sprintf("duplicate function declaration: %s", decl.Name), decl.Pos)
			}
			functions[decl.Name] = functionType
		}
		tc.DefineModule(stmt.Import.Namespace, functions)
	}
}

func moduleNamespace(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func validIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if r == '_' || unicode.IsLetter(r) || (i > 0 && unicode.IsDigit(r)) {
			continue
		}
		return false
	}
	return true
}

func stmtPosition(stmt ast.NodeStatement) types.Position {
	switch {
	case stmt.VarDecl != nil:
		return stmt.VarDecl.Pos
	case stmt.Import != nil:
		return stmt.Import.Pos
	case stmt.Exit != nil:
		return stmt.Exit.Pos
	case stmt.VarAssign != nil:
		return stmt.VarAssign.Pos
	case stmt.Block != nil:
		return stmt.Block.Pos
	case stmt.If != nil:
		return stmt.If.Pos
	case stmt.For != nil:
		return stmt.For.Pos
	case stmt.Break != nil:
		return stmt.Break.Pos
	case stmt.Continue != nil:
		return stmt.Continue.Pos
	case stmt.Return != nil:
		return stmt.Return.Pos
	default:
		return types.Position{}
	}
}

func (a *Analyzer) errorAt(file, msg string, pos types.Position) {
	a.AddDiag(types.Diagnostic{Err: &types.CompileError{
		File: file,
		Pos:  &pos,
		Msg:  msg,
	}})
}

func (a *Analyzer) AddDiag(diags ...types.Diagnostic) {
	a.Diags = append(a.Diags, diags...)
}
