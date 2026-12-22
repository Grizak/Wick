package ast

import (
	"github.com/Grizak/Wick/src/internal/types"
)

type NodeProgram struct {
	Statements []NodeStatement
	Dir        string
}

type NodeStatement struct {
	Exit      *NodeExit
	FuncCall  *NodeFuncCall
	VarDecl   *NodeVarDecl
	VarAssign *NodeVarAssign
	Block     *NodeBlock
	If        *NodeIf
	For       *NodeFor
	Break     *NodeBreak
	Continue  *NodeContinue
	Return    *NodeReturn
	Import    *NodeImport
	Extern    *NodeExtern
	SumType   *NodeSumType
	Match     *NodeMatch
}

type NodeSumType struct {
	Name     string
	Variants []NodeVariant
	Pos      types.Position
}
type NodeVariant struct {
	Name    string
	Payload *string
}
type NodeMatch struct {
	Expr NodeExpression
	Arms []NodeMatchArm
	Pos  types.Position
}
type NodeMatchArm struct {
	Variant string
	Binding *string
	Body    NodeBlock
	Pos     types.Position
}

type NodeExit struct {
	Expr NodeExpression
	Pos  types.Position
}

type NodeExpression struct {
	BinExpr   *NodeBinExpr
	FuncCall  *NodeFuncCall
	FuncDecl  *NodeFuncDecl
	IntLit    *int
	FloatLit  *float64
	BoolLit   *bool
	StringLit *string
	Ident     *string
	Pos       types.Position
}

type NodeFuncCall struct {
	Module   string
	Name     string
	TypeArgs []string
	Args     []NodeExpression
	Pos      types.Position
}

type NodeBinExpr struct {
	Left  NodeExpression
	Op    types.BinOp
	Right NodeExpression
	Pos   types.Position
}

type NodeVarDecl struct {
	Name  string
	Type  *string // nil if inferred
	Expr  NodeExpression
	Const bool
	Pos   types.Position
}

type NodeVarAssign struct {
	Name string
	Expr NodeExpression
	Pos  types.Position
}

type NodeBlock struct {
	Statements []NodeStatement
	Pos        types.Position
}

type NodeIf struct {
	Condition NodeExpression
	Then      NodeBlock
	Else      *NodeBlock // Nil if no else branch
	Pos       types.Position
}

type NodeFor struct {
	Init      *NodeStatement  // nil for while-style and infinite
	Condition *NodeExpression // nil for infinite loop
	Post      *NodeStatement  // nil for while-style and infinite
	Body      NodeBlock
	Pos       types.Position
}

type NodeBreak struct {
	Pos types.Position
}

type NodeContinue struct {
	Pos types.Position
}

type NodeFuncDecl struct {
	TypeParams []string
	Params     []NodeParam
	Body       NodeBlock
	Pos        types.Position
	ReturnType *string
}

type NodeReturn struct {
	Expr *NodeExpression // nil for bare return in void function
	Pos  types.Position
}

type NodeParam struct {
	Name    string
	Type    *string         // nil if inferred from Default
	Default *NodeExpression // nil = required, no default
	Const   bool
	Pos     types.Position
}

type NodeImport struct {
	Module       string
	Namespace    string
	ResolvedPath string
	Program      *NodeProgram
	Pos          types.Position
}

type NodeExtern struct {
	Name       string
	Params     *[]NodeParam
	ReturnType *string
	Pos        types.Position
}
