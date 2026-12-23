package parser

import (
	"fmt"

	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
	"github.com/Grizak/Wick/src/internal/utils"
)

func (p *Parser) parseBlock() *ast.NodeBlock {
	openBrace := p.expect(types.TokenOpenBrace)
	stmts := p.parseStatements(types.TokenCloseBrace)
	p.expect(types.TokenCloseBrace)
	return &ast.NodeBlock{
		Statements: stmts,
		Pos:        openBrace.Pos,
	}
}

func (p *Parser) parseStatements(terminator types.TokenType) []ast.NodeStatement {
	var stmts []ast.NodeStatement

	for {
		utils.Debug("[parseStatements loop]")
		tok := p.peek(0)
		utils.Debug(fmt.Sprintf("[parseStatements peek=%s]", tok.Type))

		token := p.peek(0)

		if token.Type == types.TokenSemicolon || token.Type == types.TokenNewline {
			p.consume()
			continue
		}

		if token.Type == terminator {
			return stmts
		}
		if token.Type == types.TokenEOF {
			if terminator != types.TokenEOF {
				p.error("unexpected end of file", token)
				return nil
			}
			return stmts
		}

		switch token.Type {
		case types.TokenTypeDecl:
			p.consume()
			name := p.expect(types.TokenIdent)
			p.expect(types.TokenEquals)
			node := &ast.NodeSumType{Name: "", Pos: token.Pos}
			if name.Value != nil {
				node.Name = *name.Value
				p.typeNames[node.Name] = true
			}
			for {
				variant := p.expect(types.TokenIdent)
				v := ast.NodeVariant{}
				if variant.Value != nil {
					v.Name = *variant.Value
				}
				if p.tryConsume(types.TokenOpenParen) {
					typ := p.parseType()
					v.Payload = &typ
					p.expect(types.TokenCloseParen)
				}
				node.Variants = append(node.Variants, v)
				if !p.tryConsume(types.TokenPipe) {
					break
				}
			}
			stmts = append(stmts, ast.NodeStatement{SumType: node})
		case types.TokenMatch:
			p.consume()
			expr := p.parseComparison()
			p.expect(types.TokenOpenBrace)
			node := &ast.NodeMatch{Expr: expr, Pos: token.Pos}
			for !p.lexerFailed {
				next := p.peek(0)
				if next.Type == types.TokenCloseBrace || next.Type == types.TokenEOF {
					break
				}
				if next.Type == types.TokenNewline || next.Type == types.TokenSemicolon {
					p.consume()
					continue
				}
				arm := p.expect(types.TokenIdent)
				a := ast.NodeMatchArm{Pos: arm.Pos}
				if arm.Value != nil {
					a.Variant = *arm.Value
				}
				if p.tryConsume(types.TokenOpenParen) {
					binding := p.expect(types.TokenIdent)
					a.Binding = binding.Value
					p.expect(types.TokenCloseParen)
				}
				a.Body = *p.parseBlock()
				node.Arms = append(node.Arms, a)
			}
			p.expect(types.TokenCloseBrace)
			stmts = append(stmts, ast.NodeStatement{Match: node})
		case types.TokenExit:
			p.consume()
			exit := p.parseExit()
			stmts = append(stmts, ast.NodeStatement{Exit: exit})
		case types.TokenLet:
			p.consume()
			decl := p.parseVarDecl(false)
			stmts = append(stmts, ast.NodeStatement{VarDecl: decl})
		case types.TokenConst:
			p.consume()
			decl := p.parseVarDecl(true)
			stmts = append(stmts, ast.NodeStatement{VarDecl: decl})
		case types.TokenIdent:
			ident := p.parseIdent(token)
			if ident == nil {
				p.consume()
				continue
			}
			stmts = append(stmts, *ident)
		case types.TokenOpenBrace:
			block := p.parseBlock()
			stmts = append(stmts, ast.NodeStatement{Block: block})
		case types.TokenIf:
			ifTok := p.consume()
			ifStmt := p.parseIf(ifTok.Pos)
			stmts = append(stmts, ast.NodeStatement{If: ifStmt})
		case types.TokenFor:
			forTok := p.consume()
			forStmt := p.parseFor(forTok.Pos)
			stmts = append(stmts, ast.NodeStatement{For: forStmt})
		case types.TokenBreak:
			brkTok := p.consume()
			stmts = append(stmts, ast.NodeStatement{Break: &ast.NodeBreak{Pos: brkTok.Pos}})

		case types.TokenContinue:
			contTok := p.consume()
			stmts = append(stmts, ast.NodeStatement{Continue: &ast.NodeContinue{Pos: contTok.Pos}})
		case types.TokenFunctionDecl:
			fnToken := p.consume()
			name := p.expect(types.TokenIdent)
			funcDecl := p.parseFuncDecl()
			funcDecl.Pos = fnToken.Pos
			expr := ast.NodeExpression{FuncDecl: funcDecl, Pos: fnToken.Pos}
			if name.Value == nil {
				continue
			}
			stmts = append(stmts, ast.NodeStatement{VarDecl: &ast.NodeVarDecl{
				Name:  *name.Value,
				Type:  nil,
				Expr:  expr,
				Const: true,
				Pos:   expr.Pos,
			}})
		case types.TokenReturnStmt:
			returnstmt := p.parseReturnStmt()
			stmts = append(stmts, ast.NodeStatement{Return: returnstmt})
		case types.TokenImport:
			importstmt := p.parseImportStmt()
			stmts = append(stmts, ast.NodeStatement{Import: importstmt})
		case types.TokenAt:
			p.consume()
			token := p.peek(0)
			switch token.Type {
			case types.TokenExtern:
				p.consume()
				externStmt := p.parseExternStmt()
				stmts = append(stmts, ast.NodeStatement{Extern: externStmt})
			default:
				p.error("unexpected token", token)
				return nil
			}
		default:
			p.error("unexpected token", token)
			return nil
		}

		token = p.peek(0)
		if token.Type != terminator && token.Type != types.TokenEOF &&
			token.Type != types.TokenSemicolon && token.Type != types.TokenNewline {
			p.expectSep()
		}
	}
}
