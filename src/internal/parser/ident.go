package parser

import (
	"fmt"

	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
	"github.com/Grizak/Wick/src/internal/utils"
)

func (p *Parser) parseIdent(token types.Token) *ast.NodeStatement {
	next := p.peek(1)
	utils.Debug(fmt.Sprintf("[parseIdent]: next=%s", next.Type))
	switch next.Type {
	case types.TokenEquals:
		assign := p.parseVarAssign()
		return &ast.NodeStatement{VarAssign: assign}
	case types.TokenOpenParen:
		call := p.parseFuncCall()
		return &ast.NodeStatement{FuncCall: &call}
	case types.TokenDot:
		call := p.parseFuncCall()
		return &ast.NodeStatement{FuncCall: &call}
	case types.TokenLt:
		if p.looksLikeTypeArgs(1) {
			call := p.parseFuncCall()
			return &ast.NodeStatement{FuncCall: &call}
		}
	}
	p.error("expected `=`, `(`, or type arguments after identifier", token)
	return nil
}
