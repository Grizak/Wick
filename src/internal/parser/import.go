package parser

import (
	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
)

func (p *Parser) parseImportStmt() *ast.NodeImport {
	// Consume the 'import' keyword
	p.expect(types.TokenImport)

	// Expect a string literal for the module path
	pathToken := p.expect(types.TokenStringLit)
	if pathToken.Value == nil {
		return nil
	}
	// Create the import statement node
	importStmt := &ast.NodeImport{
		Module: *pathToken.Value,
		Pos:    pathToken.Pos,
	}
	return importStmt
}
