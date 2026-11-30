package parser

import (
	"fmt"

	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
	"github.com/Grizak/Wick/src/internal/utils"
)

func (p *Parser) parseIdent(token types.Token) (*ast.NodeStatement, error) {
	next, err := p.peek(1)
	utils.Debug(fmt.Sprintf("[parseIdent]: next=%s", next.Type))
	if err != nil {
		return nil, err
	}
	switch next.Type {
	case types.TokenEquals:
		assign, err := p.parseVarAssign()
		if err != nil {
			return nil, err
		}
		return &ast.NodeStatement{VarAssign: assign}, nil
	case types.TokenOpenParen:
		call, err := p.parseFuncCall()
		if err != nil {
			return nil, err
		}
		return &ast.NodeStatement{FuncCall: &call}, nil
	case types.TokenDot:
		call, err := p.parseFuncCall()
		if err != nil {
			return nil, err
		}
		return &ast.NodeStatement{FuncCall: &call}, nil
	default:
		return nil, p.error("expected `=` or `(` after identifier", token)
	}
}
