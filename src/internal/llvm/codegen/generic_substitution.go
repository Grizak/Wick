package codegen

import (
	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
)

func cloneSpecializedFunctionDecl(decl *ast.NodeFuncDecl, typeArgs map[string]types.Type) *ast.NodeFuncDecl {
	specialized := cloneFunctionDecl(decl, typeArgs, true)
	specialized.TypeParams = nil
	return specialized
}

func cloneFunctionDecl(decl *ast.NodeFuncDecl, typeArgs map[string]types.Type, root bool) *ast.NodeFuncDecl {
	bindings := typeArgs
	if !root && len(decl.TypeParams) > 0 {
		bindings = make(map[string]types.Type, len(typeArgs))
		for name, typ := range typeArgs {
			bindings[name] = typ
		}
		for _, name := range decl.TypeParams {
			delete(bindings, name)
		}
	}

	cloned := *decl
	cloned.TypeParams = append([]string(nil), decl.TypeParams...)
	cloned.Params = make([]ast.NodeParam, len(decl.Params))
	for i := range decl.Params {
		cloned.Params[i] = cloneParam(decl.Params[i], bindings)
	}
	cloned.ReturnType = substituteType(decl.ReturnType, bindings)
	cloned.Body = cloneBlock(decl.Body, bindings)
	return &cloned
}

func cloneParam(param ast.NodeParam, bindings map[string]types.Type) ast.NodeParam {
	cloned := param
	cloned.Type = substituteType(param.Type, bindings)
	if param.Default != nil {
		expr := cloneExpression(*param.Default, bindings)
		cloned.Default = &expr
	}
	return cloned
}

func cloneBlock(block ast.NodeBlock, bindings map[string]types.Type) ast.NodeBlock {
	cloned := block
	cloned.Statements = make([]ast.NodeStatement, len(block.Statements))
	for i := range block.Statements {
		cloned.Statements[i] = cloneStatement(block.Statements[i], bindings)
	}
	return cloned
}

func cloneStatement(stmt ast.NodeStatement, bindings map[string]types.Type) ast.NodeStatement {
	cloned := stmt
	if stmt.Exit != nil {
		exit := *stmt.Exit
		exit.Expr = cloneExpression(stmt.Exit.Expr, bindings)
		cloned.Exit = &exit
	}
	if stmt.FuncCall != nil {
		call := cloneFuncCall(stmt.FuncCall, bindings)
		cloned.FuncCall = &call
	}
	if stmt.VarDecl != nil {
		decl := *stmt.VarDecl
		decl.Type = substituteType(stmt.VarDecl.Type, bindings)
		decl.Expr = cloneExpression(stmt.VarDecl.Expr, bindings)
		cloned.VarDecl = &decl
	}
	if stmt.VarAssign != nil {
		assign := *stmt.VarAssign
		assign.Expr = cloneExpression(stmt.VarAssign.Expr, bindings)
		cloned.VarAssign = &assign
	}
	if stmt.Block != nil {
		block := cloneBlock(*stmt.Block, bindings)
		cloned.Block = &block
	}
	if stmt.If != nil {
		node := *stmt.If
		node.Condition = cloneExpression(stmt.If.Condition, bindings)
		node.Then = cloneBlock(stmt.If.Then, bindings)
		if stmt.If.Else != nil {
			elseBlock := cloneBlock(*stmt.If.Else, bindings)
			node.Else = &elseBlock
		}
		cloned.If = &node
	}
	if stmt.For != nil {
		node := *stmt.For
		if stmt.For.Init != nil {
			init := cloneStatement(*stmt.For.Init, bindings)
			node.Init = &init
		}
		if stmt.For.Condition != nil {
			condition := cloneExpression(*stmt.For.Condition, bindings)
			node.Condition = &condition
		}
		if stmt.For.Post != nil {
			post := cloneStatement(*stmt.For.Post, bindings)
			node.Post = &post
		}
		node.Body = cloneBlock(stmt.For.Body, bindings)
		cloned.For = &node
	}
	if stmt.Break != nil {
		node := *stmt.Break
		cloned.Break = &node
	}
	if stmt.Continue != nil {
		node := *stmt.Continue
		cloned.Continue = &node
	}
	if stmt.Match != nil {
		node := *stmt.Match
		node.Expr = cloneExpression(stmt.Match.Expr, bindings)
		node.Arms = make([]ast.NodeMatchArm, len(stmt.Match.Arms))
		for i, arm := range stmt.Match.Arms {
			node.Arms[i] = arm
			node.Arms[i].Body = cloneBlock(arm.Body, bindings)
		}
		cloned.Match = &node
	}
	if stmt.Return != nil {
		node := *stmt.Return
		if stmt.Return.Expr != nil {
			expr := cloneExpression(*stmt.Return.Expr, bindings)
			node.Expr = &expr
		}
		cloned.Return = &node
	}
	if stmt.Import != nil {
		node := *stmt.Import
		cloned.Import = &node
	}
	if stmt.Extern != nil {
		node := *stmt.Extern
		if stmt.Extern.Params != nil {
			params := make([]ast.NodeParam, len(*stmt.Extern.Params))
			for i := range *stmt.Extern.Params {
				params[i] = cloneParam((*stmt.Extern.Params)[i], bindings)
			}
			node.Params = &params
		}
		node.ReturnType = substituteType(stmt.Extern.ReturnType, bindings)
		cloned.Extern = &node
	}
	return cloned
}

func cloneExpression(expr ast.NodeExpression, bindings map[string]types.Type) ast.NodeExpression {
	cloned := expr
	if expr.BinExpr != nil {
		node := *expr.BinExpr
		node.Left = cloneExpression(expr.BinExpr.Left, bindings)
		node.Right = cloneExpression(expr.BinExpr.Right, bindings)
		cloned.BinExpr = &node
	}
	if expr.FuncCall != nil {
		call := cloneFuncCall(expr.FuncCall, bindings)
		cloned.FuncCall = &call
	}
	if expr.FuncDecl != nil {
		cloned.FuncDecl = cloneFunctionDecl(expr.FuncDecl, bindings, false)
	}
	if expr.IntLit != nil {
		value := *expr.IntLit
		cloned.IntLit = &value
	}
	if expr.FloatLit != nil {
		value := *expr.FloatLit
		cloned.FloatLit = &value
	}
	if expr.BoolLit != nil {
		value := *expr.BoolLit
		cloned.BoolLit = &value
	}
	if expr.StringLit != nil {
		value := *expr.StringLit
		cloned.StringLit = &value
	}
	if expr.Ident != nil {
		value := *expr.Ident
		cloned.Ident = &value
	}
	return cloned
}

func cloneFuncCall(call *ast.NodeFuncCall, bindings map[string]types.Type) ast.NodeFuncCall {
	cloned := *call
	cloned.TypeArgs = make([]string, len(call.TypeArgs))
	for i, typeArg := range call.TypeArgs {
		cloned.TypeArgs[i] = specializeTypeName(typeArg, bindings)
	}
	cloned.Args = make([]ast.NodeExpression, len(call.Args))
	for i := range call.Args {
		cloned.Args[i] = cloneExpression(call.Args[i], bindings)
	}
	return cloned
}

func substituteType(typeName *string, bindings map[string]types.Type) *string {
	if typeName == nil {
		return nil
	}
	specialized := specializeTypeName(*typeName, bindings)
	return &specialized
}
