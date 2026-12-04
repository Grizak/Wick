package lsp

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/lexer"
	"github.com/Grizak/Wick/src/internal/parser"
	"github.com/Grizak/Wick/src/internal/semantic/analysis"
	"github.com/Grizak/Wick/src/internal/types"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

// parseAndCheck: Lexer -> Parser -> Analyzer on in-memory text.
// No LLVM, no codegen. Returns ALL diags, parse + check.
func ParseAndCheck(uri string, text string) []types.Diagnostic {
	filename := strings.TrimPrefix(uri, "file://")
	dir := filepath.Dir(filename)

	output := make(chan types.LexerResult, 4096)
	go func() {
		lex := lexer.NewLexer(text, filename)
		lex.Tokenize(output)
	}()

	p := parser.NewParser()
	program, parseDiags := p.Parse(output, dir)
	diags := append([]types.Diagnostic(nil), parseDiags...)

	// Don't early-return like compileInputs does — collect check diags too
	sa := analysis.NewAnalyzer()
	// v1: empty externs, don't call parseRuntimeHeaders() per keystroke
	var runtimeExterns []ast.NodeExtern
	if checkDiags := sa.CheckProgramWithExterns(&program, runtimeExterns); len(checkDiags) > 0 {
		diags = append(diags, checkDiags...)
	}

	return diags
}

// ToLSP unwraps Diagnostic{Err} -> LSP Diagnostic
// Err is usually *types.CompileError with File/Pos/Msg
func ToLSP(d types.Diagnostic) protocol.Diagnostic {
	sev := protocol.DiagnosticSeverityError

	// Default if we can't unwrap — line 0, col 0, whole error string
	msg := d.Err.Error()
	line := uint32(0)
	char := uint32(0)

	var ce *types.CompileError
	if errors.As(d.Err, &ce) {
		msg = ce.Msg
		if ce.Pos != nil {
			// Your Pos is 1-based, LSP is 0-based
			if ce.Pos.Line > 0 {
				line = uint32(ce.Pos.Line - 1)
			}
			if ce.Pos.Column > 0 {
				char = uint32(ce.Pos.Column - 1)
			}
		}
		// TODO: warnings — right now Diagnostic has no Warn field.
		// If you add `Warn bool` to Diagnostic later, do:
		// if d.Warn { sev = Warning }
		// Or if Msg starts with "warning:", check here.
	}

	return protocol.Diagnostic{
		Range: protocol.Range{
			Start: protocol.Position{Line: line, Character: char},
			End:   protocol.Position{Line: line, Character: char + 1},
		},
		Severity: &sev,
		Source:   ptr("wick"),
		Message:  msg,
	}
}

func ptr(s string) *string { return &s }
