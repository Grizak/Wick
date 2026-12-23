package parser

import (
	"fmt"
	"strings"

	"github.com/Grizak/Wick/src/internal/types"
)

// parseType parses type annotations (e.g., i32, *i64, [10]bool, string)
func (p *Parser) parseType() string {
	var typeStr strings.Builder

	token := p.peek(0)
	// Handle pointer types
	for {
		tok := p.peek(0)
		if tok.Type != types.TokenStar {
			break
		}
		p.consume()
		typeStr.WriteString("*")
	}

	// Handle array types
	if token := p.peek(0); token.Type == types.TokenOpenBracket {
		p.consume()
		lenToken := p.peek(0)
		if lenToken.Type != types.TokenIntLit {
			p.error("expected array length", lenToken)
			return ""
		}
		p.consume()
		typeStr.WriteString("[")
		typeStr.WriteString(*lenToken.Value)
		typeStr.WriteString("]")
		p.expect(types.TokenCloseBracket)
	}

	// Parse base type
	token = p.peek(0)
	switch token.Type {
	case types.TokenIdent:
		p.consume()
		typeStr.WriteString(*token.Value)
	default:
		p.error(fmt.Sprintf("expected type, got %s", token.Type), token)
		return ""
	}

	return typeStr.String()
}
