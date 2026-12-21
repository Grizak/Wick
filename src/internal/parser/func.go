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

	var typeParams []string
	if p.peek(0).Type == types.TokenLt {
		p.consume()
		seenTypeParams := make(map[string]bool)
		for {
			tok := p.expect(types.TokenIdent)
			if tok.Value == nil {
				return &ast.NodeFuncDecl{Pos: start.Pos}
			}
			if seenTypeParams[*tok.Value] {
				p.error("duplicate type parameter: "+*tok.Value, tok)
			} else {
				seenTypeParams[*tok.Value] = true
				typeParams = append(typeParams, *tok.Value)
			}
			if !p.tryConsume(types.TokenComma) {
				break
			}
		}
		p.expect(types.TokenGt)
	}

	previousTypeParams := p.typeParams
	p.typeParams = make(map[string]bool, len(previousTypeParams)+len(typeParams))
	for name := range previousTypeParams {
		p.typeParams[name] = true
	}
	for _, name := range typeParams {
		p.typeParams[name] = true
	}
	defer func() { p.typeParams = previousTypeParams }()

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
		TypeParams: typeParams,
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

	if tok := p.expect(types.TokenOpenParen); tok.Type != types.TokenOpenParen {
		return nil
	}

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
		if member.Value == nil {
			return ast.NodeFuncCall{}
		}
		name = *member.Value
	}
	typeArgs := p.parseTypeArgs()
	p.expect(types.TokenOpenParen)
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
		Module:   module,
		Name:     name,
		TypeArgs: typeArgs,
		Args:     args,
		Pos:      token.Pos,
	}
}

func (p *Parser) parseTypeArgs() []string {
	if !p.tryConsume(types.TokenLt) {
		return nil
	}
	var typeArgs []string
	for {
		typeArgs = append(typeArgs, p.parseType())
		if !p.tryConsume(types.TokenComma) {
			break
		}
	}
	p.expect(types.TokenGt)
	return typeArgs
}

func (p *Parser) looksLikeTypeArgs(offset int) bool {
	if p.peek(offset).Type != types.TokenLt {
		return false
	}
	for i := offset + 1; ; i++ {
		token := p.peek(i)
		switch token.Type {
		case types.TokenIdent, types.TokenStar, types.TokenOpenBracket, types.TokenIntLit, types.TokenCloseBracket, types.TokenComma:
			continue
		case types.TokenGt:
			return p.peek(i+1).Type == types.TokenOpenParen
		default:
			return false
		}
	}
}
