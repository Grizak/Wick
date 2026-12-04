package parser

import (
	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
)

func (p *Parser) parseExternStmt() *ast.NodeExtern {
	var externNode ast.NodeExtern

	p.expect(types.TokenOpenParen)
	token := p.expect(types.TokenStringLit)
	if *token.Value != "c" {
		p.error("only 'c' is supported for extern statements", token)
		return nil
	}

	token = p.peek(0)
	if token.Type == types.TokenComma {
		p.consume()
		p.expect(types.TokenLibs)
		p.expect(types.TokenEquals)
		token = p.expect(types.TokenStringLit)
		if token.Value == nil {
			return nil
		}
		p.AddLibs(*token.Value)
	}

	p.expect(types.TokenCloseParen)

	p.tryConsumeSep()
	p.expect(types.TokenFunctionDecl)
	token = p.expect(types.TokenIdent)
	externNode.Name = *token.Value
	externNode.Pos = token.Pos

	params := p.parseParams()
	externNode.Params = &params

	token = p.peek(0)
	if token.Type == types.TokenColon {
		p.consume()
		token = p.expect(types.TokenIdent)
		externNode.ReturnType = token.Value
	}

	return &externNode
}
