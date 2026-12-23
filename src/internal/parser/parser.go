package parser

import (
	"fmt"
	"strings"

	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
	"github.com/Grizak/Wick/src/internal/utils"
)

type Parser struct {
	input       chan types.LexerResult
	buffer      []types.LexerResult
	Libs        []string
	libsSeen    map[string]bool
	sawEOF      bool
	lexerFailed bool
	Diags       []types.Diagnostic
	typeParams  map[string]bool
	typeNames   map[string]bool
}

func NewParser() *Parser {
	return &Parser{
		libsSeen:  make(map[string]bool),
		typeNames: make(map[string]bool),
	}
}

// Read from input, block when input is empty
func (p *Parser) Parse(input chan types.LexerResult, dir string) (ast.NodeProgram, []types.Diagnostic) {
	p.input = input
	var program ast.NodeProgram
	stmts := p.parseStatements(types.TokenEOF)
	program.Statements = stmts
	program.Dir = dir
	return program, p.Diags
}

func (p *Parser) parseExit() *ast.NodeExit {
	p.expect(types.TokenOpenParen)
	expr := p.parseComparison()
	p.expect(types.TokenCloseParen)
	return &ast.NodeExit{Expr: expr, Pos: expr.Pos}
}

func (p *Parser) error(msg string, token types.Token) {
	p.AppendDiag(types.Diagnostic{Err: &types.CompileError{
		File: token.Pos.Filename,
		Pos:  &token.Pos,
		Msg:  msg,
	}})
}

func (p *Parser) expect(tokenType types.TokenType) types.Token {
	token := p.consume()
	if token.Type != tokenType {
		p.error(fmt.Sprintf("expected `%s` but got `%s`", tokenType, token.Type), token)
		return token
	}
	return token
}

func (p *Parser) peek(offset int) types.Token {
	utils.Debug(fmt.Sprintf("[peek offset=%d buffer=%d sawEOF=%v]", offset, len(p.buffer), p.sawEOF))
	if offset < 0 {
		p.AppendDiag(types.Diagnostic{Err: fmt.Errorf("negative lookahead offset: %d", offset)})
		return types.Token{}
	}

	for len(p.buffer) <= offset && !p.sawEOF {
		result, ok := <-p.input
		if !ok {
			// The lexer should emit EOF before closing the channel.
			p.lexerFailed = true
			p.AppendDiag(types.Diagnostic{Err: fmt.Errorf("lexer input closed before EOF (peek)")})
			return types.Token{}
		}
		if result.Err != nil {
			p.lexerFailed = true
			p.sawEOF = true
			p.AppendDiag(types.Diagnostic{Err: result.Err})
			return types.Token{}
		}

		p.buffer = append(p.buffer, result)

		utils.Debug(fmt.Sprintf("[peek got %s ok=%v]", result.Token.Type, ok))

		if result.Token.Type == types.TokenEOF {
			p.sawEOF = true
			break
		}
	}

	if offset < len(p.buffer) {
		return p.buffer[offset].Token
	}
	return types.Token{Type: types.TokenEOF}
}

func (p *Parser) consume() types.Token {
	utils.Debug(fmt.Sprintf("[consume buffer=%d sawEOF=%v]", len(p.buffer), p.sawEOF))
	if len(p.buffer) > 0 {
		result := p.buffer[0]
		p.buffer = p.buffer[1:]
		if result.Err != nil {
			p.sawEOF = true
			p.AppendDiag(types.Diagnostic{Err: result.Err})
			return types.Token{}
		}
		if result.Token.Type == types.TokenEOF {
			p.sawEOF = true
		}
		return result.Token
	}

	if p.sawEOF {
		return types.Token{Type: types.TokenEOF}
	}

	result, ok := <-p.input
	if !ok {
		p.AppendDiag(types.Diagnostic{Err: fmt.Errorf("lexer input closed before EOF (consume)")})
		return types.Token{}
	}
	if result.Err != nil {
		p.AppendDiag(types.Diagnostic{Err: result.Err})
		return types.Token{}
	}
	if result.Token.Type == types.TokenEOF {
		p.sawEOF = true
	}
	return result.Token
}

func (p *Parser) tryConsume(tokenType types.TokenType) bool {
	utils.Debug(fmt.Sprintf("[tryConsume want=%s buffer=%d sawEOF=%v]", tokenType, len(p.buffer), p.sawEOF))
	if len(p.buffer) == 0 {
		if p.sawEOF {
			return false
		}
		result, ok := <-p.input
		if !ok {
			p.AppendDiag(types.Diagnostic{Err: fmt.Errorf("lexer input closed before EOF (tryConsume)")})
			return false
		}
		if result.Err != nil {
			p.sawEOF = true
			p.AppendDiag(types.Diagnostic{Err: result.Err})
			return false
		}
		p.buffer = append(p.buffer, result)
	}

	result := p.buffer[0]
	if result.Err != nil {
		p.AppendDiag(types.Diagnostic{Err: result.Err})
		return false
	}

	if result.Token.Type == types.TokenEOF {
		p.sawEOF = true
	}

	if result.Token.Type != tokenType {
		return false
	}

	p.buffer = p.buffer[1:]
	return true
}

func (p *Parser) AddLibs(libs string) {
	libsSlice := strings.SplitSeq(libs, ",")
	for lib := range libsSlice {
		lib = strings.TrimSpace(lib)
		if _, ok := p.libsSeen[lib]; ok {
			continue
		}
		p.Libs = append(p.Libs, lib)
		p.libsSeen[lib] = true
	}
}

func (p *Parser) expectSep() {
	consumedAny := false

	for {
		if p.tryConsume(types.TokenSemicolon) {
			consumedAny = true
			continue
		}
		if p.tryConsume(types.TokenNewline) {
			consumedAny = true
			continue
		}

		if !consumedAny {
			token := p.peek(0)
			p.error("expected semicolon or newline", token)
		}
		return
	}
}

func (p *Parser) tryConsumeSep() bool {
	utils.Debug("[expectSep]")
	consumed := false
	for {
		if ok := p.tryConsume(types.TokenSemicolon); ok {
			consumed = true
			continue
		}

		if ok := p.tryConsume(types.TokenNewline); ok {
			consumed = true
			continue
		}

		return consumed
	}
}

func (p *Parser) AppendDiag(diag types.Diagnostic) {
	p.Diags = append(p.Diags, diag)
}
