package parser

import (
	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
)

func (p *Parser) parseIf(pos types.Position) *ast.NodeIf {
	condition := p.parseComparison()

	then := p.parseBlock()

	var elseBlock *ast.NodeBlock
	if token := p.peek(0); token.Type == types.TokenElse {
		p.consume()
		// else if
		if token := p.peek(0); token.Type == types.TokenIf {
			ifTok := p.consume()
			elseIf := p.parseIf(ifTok.Pos)
			// wrap the else if in a block
			elseBlock = &ast.NodeBlock{
				Statements: []ast.NodeStatement{{If: elseIf}},
				Pos:        elseIf.Pos,
			}
		} else {
			elseBlock = p.parseBlock()
		}
	}

	return &ast.NodeIf{
		Condition: condition,
		Then:      *then,
		Else:      elseBlock,
		Pos:       pos,
	}
}
