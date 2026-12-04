package parser

import (
	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
)

func (p *Parser) parseVarDecl(isConst bool) *ast.NodeVarDecl {
	name := p.expect(types.TokenIdent)

	if name.Value == nil {
		return nil
	}

	var typeName *string
	if token := p.peek(0); token.Type == types.TokenColon {
		p.consume()
		typeStr := p.parseType()
		typeName = &typeStr
	}

	p.expect(types.TokenEquals)

	expr := p.parseComparison()

	return &ast.NodeVarDecl{
		Name:  *name.Value,
		Type:  typeName,
		Expr:  expr,
		Const: isConst,
		Pos:   expr.Pos,
	}
}

func (p *Parser) parseVarAssign() *ast.NodeVarAssign {
	name := p.expect(types.TokenIdent)
	p.expect(types.TokenEquals)
	expr := p.parseComparison()

	return &ast.NodeVarAssign{
		Name: *name.Value,
		Expr: expr,
		Pos:  expr.Pos,
	}
}
