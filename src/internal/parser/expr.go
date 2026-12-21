package parser

import (
	"fmt"
	"strconv"

	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
)

func (p *Parser) parseComparison() ast.NodeExpression {
	token := p.peek(0)
	if token.Type == types.TokenFunctionDecl {
		funcDecl := p.parseFuncDecl()
		return ast.NodeExpression{
			FuncDecl: funcDecl,
			Pos:      funcDecl.Pos,
		}
	}

	left := p.parseExpression()

	token = p.peek(0)

	var op types.BinOp
	switch token.Type {
	case types.TokenEqEq:
		op = types.BinOpEq
	case types.TokenNotEq:
		op = types.BinOpNotEq
	case types.TokenLt:
		op = types.BinOpLt
	case types.TokenGt:
		op = types.BinOpGt
	case types.TokenLtEq:
		op = types.BinOpLtEq
	case types.TokenGtEq:
		op = types.BinOpGtEq
	default:
		return left
	}

	p.consume()

	right := p.parseExpression()

	return ast.NodeExpression{
		BinExpr: &ast.NodeBinExpr{
			Left:  left,
			Op:    op,
			Right: right,
			Pos:   left.Pos,
		},
	}
}

func (p *Parser) parseExpression() ast.NodeExpression {
	left := p.parseTerm()

	for {
		token := p.peek(0)

		var op types.BinOp
		switch token.Type {
		case types.TokenPlus:
			op = types.BinOpAdd
		case types.TokenMinus:
			op = types.BinOpSub
		default:
			return left
		}

		p.consume()

		right := p.parseTerm()

		left = ast.NodeExpression{
			BinExpr: &ast.NodeBinExpr{
				Left:  left,
				Op:    op,
				Right: right,
				Pos:   left.Pos,
			},
		}
	}
}

func (p *Parser) parseTerm() ast.NodeExpression {
	left := p.parseFactor()
	for {
		token := p.peek(0)

		var op types.BinOp
		switch token.Type {
		case types.TokenStar:
			op = types.BinOpMul
		case types.TokenFSlash:
			op = types.BinOpDiv
		default:
			return left
		}

		p.consume()

		right := p.parseFactor()

		left = ast.NodeExpression{
			BinExpr: &ast.NodeBinExpr{
				Left:  left,
				Op:    op,
				Right: right,
				Pos:   left.Pos,
			},
		}
	}
}

func (p *Parser) parseFactor() ast.NodeExpression {
	token := p.peek(0)

	if token.Type == types.TokenOpenParen {
		p.consume()
		expr := p.parseExpression()
		p.expect(types.TokenCloseParen)
		return expr
	}

	if token.Type == types.TokenIdent {
		p.consume()
		module := ""
		name := *token.Value
		if token := p.peek(0); token.Type == types.TokenDot {
			p.consume()
			member := p.expect(types.TokenIdent)
			module = name
			if member.Value == nil {
				return ast.NodeExpression{}
			}
			name = *member.Value
		}
		var typeArgs []string
		if p.peek(0).Type == types.TokenLt && p.looksLikeTypeArgs(0) {
			typeArgs = p.parseTypeArgs()
		}
		// Check if this is a function call
		if token := p.peek(0); token.Type == types.TokenOpenParen {
			p.consume() // consume (
			var args []ast.NodeExpression
			if token := p.peek(0); token.Type != types.TokenCloseParen {
				for {
					arg := p.parseExpression()
					args = append(args, arg)
					if token := p.peek(0); token.Type != types.TokenComma {
						break
					}
					p.consume() // consume comma
				}
			}
			p.expect(types.TokenCloseParen)
			return ast.NodeExpression{
				FuncCall: &ast.NodeFuncCall{
					Module:   module,
					Name:     name,
					TypeArgs: typeArgs,
					Args:     args,
					Pos:      token.Pos,
				},
			}
		}
		if module != "" {
			p.error("expected function call after module namespace", token)
			return ast.NodeExpression{}
		}
		return ast.NodeExpression{Ident: token.Value, Pos: token.Pos}
	}

	if token.Type == types.TokenIntLit {
		p.consume()
		i, err := strconv.Atoi(*token.Value)
		if err != nil {
			p.error("invalid int literal", token)
		}
		return ast.NodeExpression{IntLit: &i, Pos: token.Pos}
	}

	if token.Type == types.TokenFloatLit {
		p.consume()

		f, err := strconv.ParseFloat(*token.Value, 64)
		if err != nil {
			p.error("invalid float literal", token)
		}
		return ast.NodeExpression{FloatLit: &f, Pos: token.Pos}
	}

	if token.Type == types.TokenStringLit {
		p.consume()
		return ast.NodeExpression{StringLit: token.Value, Pos: token.Pos}
	}

	if token.Type == types.TokenTrue {
		p.consume()
		t := true
		return ast.NodeExpression{BoolLit: &t, Pos: token.Pos}
	}

	if token.Type == types.TokenFalse {
		p.consume()
		f := false
		return ast.NodeExpression{BoolLit: &f, Pos: token.Pos}
	}
	p.error(fmt.Sprintf("expected literal or identifier, got %s", token.Type), token)
	return ast.NodeExpression{}
}
