package parser

import (
	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
)

func (p *Parser) parseFor(pos types.Position) *ast.NodeFor {
	// Infinite loop: for {
	if token := p.peek(0); token.Type == types.TokenOpenBrace {
		body := p.parseBlock()
		return &ast.NodeFor{
			Body: *body,
			Pos:  pos,
		}
	}

	// Peek ahead to see if this is a C-style for
	// by checking if the first statement is followed by a semicolon
	// We need to try parsing an init statement and see if ; follows
	isCStyle := p.isCStyleFor()

	if isCStyle {
		return p.parseCStyleFor(pos)
	}

	// While-style: for <condition> { }
	condition := p.parseComparison()
	body := p.parseBlock()
	return &ast.NodeFor{
		Condition: &condition,
		Body:      *body,
		Pos:       pos,
	}
}

func (p *Parser) isCStyleFor() bool {
	i := 0
	depth := 0
	for {
		token := p.peek(i)
		if token.Type == "" {
			return false
		}
		switch token.Type {
		case types.TokenOpenParen:
			depth++
		case types.TokenCloseParen:
			depth--
		case types.TokenSemicolon:
			if depth == 0 {
				return true
			}
		case types.TokenOpenBrace, types.TokenEOF:
			return false
		}
		i++
	}
}

func (p *Parser) parseCStyleFor(pos types.Position) *ast.NodeFor {
	// Init statement
	init := p.parseForStatement()
	p.expect(types.TokenSemicolon)

	// Condition
	condition := p.parseComparison()
	p.expect(types.TokenSemicolon)

	// Post statement
	post := p.parseForStatement()

	// Body
	body := p.parseBlock()

	return &ast.NodeFor{
		Init:      init,
		Condition: &condition,
		Post:      post,
		Body:      *body,
		Pos:       pos,
	}
}

func (p *Parser) parseForStatement() *ast.NodeStatement {
	token := p.peek(0)

	switch token.Type {
	case types.TokenLet:
		p.consume()
		decl := p.parseVarDecl(false)
		return &ast.NodeStatement{VarDecl: decl}
	case types.TokenIdent:
		if token := p.peek(1); token.Type == types.TokenEquals {
			assign := p.parseVarAssign()
			return &ast.NodeStatement{VarAssign: assign}
		}
		p.error("expected `=` after identifier", token)
		return nil
	default:
		p.error("expected variable declaration or assignment", token)
		return nil
	}
}
