package parser

import (
	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
	"github.com/Grizak/Wick/src/internal/utils"
)

func (p *Parser) parseFuncDecl() *ast.NodeFuncDecl {
	start := p.peek(0)

	if start.Type == types.TokenFunctionDecl {
		p.consume()
	}

	params := p.parseParams()

	var returnType *string
	token := p.peek(0)
	if token.Type == types.TokenColon {
		p.consume()

		typeName := p.parseType()
		returnType = &typeName
	}

	body := p.parseBlock()

	return &ast.NodeFuncDecl{
		Body:       *body,
		Params:     params,
		ReturnType: returnType,
		Pos:        start.Pos,
	}
}

func (p *Parser) parseReturnStmt() *ast.NodeReturn {
	token := p.expect(types.TokenReturnStmt)

	expr := p.parseExpression()

	return &ast.NodeReturn{Expr: &expr, Pos: token.Pos}
}

func (p *Parser) parseParam() *ast.NodeParam {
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

	var defaultExpr *ast.NodeExpression
	if token := p.peek(0); token.Type == types.TokenEquals {
		p.consume()
		expr := p.parseComparison()
		defaultExpr = &expr
	}

	return &ast.NodeParam{
		Name:    *name.Value,
		Type:    typeName,
		Default: defaultExpr,
		Pos:     name.Pos,
	}
}

func (p *Parser) parseParams() []ast.NodeParam {
	var params []ast.NodeParam

	p.expect(types.TokenOpenParen)

	token := p.peek(0)
	if token.Type != types.TokenCloseParen {
		for {
			param := p.parseParam()
			if param == nil {
				return params
			}
			params = append(params, *param)

			hasComma := p.tryConsume(types.TokenComma)
			if !hasComma {
				break
			}
		}
	}

	p.expect(types.TokenCloseParen)

	return params
}

func (p *Parser) parseFuncCall() ast.NodeFuncCall {
	utils.Debug("parseFuncCall called")
	token := p.consume()
	if token.Value == nil {
		p.error("Expected identifier after `.`", token)
		return ast.NodeFuncCall{}
	}
	module := ""
	name := *token.Value
	if token := p.peek(0); token.Type == types.TokenDot {
		p.consume()
		member := p.expect(types.TokenIdent)
		module = name
		name = *member.Value
	}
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
	return ast.NodeFuncCall{
		Module: module,
		Name:   name,
		Args:   args,
		Pos:    token.Pos,
	}
}
