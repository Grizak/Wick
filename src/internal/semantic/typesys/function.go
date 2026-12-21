package typesys

import (
	"fmt"
	"strings"

	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
)

// FunctionType represents a function signature
type FunctionType struct {
	TypeParams []string
	ParamTypes []types.Type
	ReturnType types.Type
	Defaults   []*ast.NodeExpression // parallel to ParamTypes; nil = required, no default. Deliberately NOT compared in Equals() — two functions with the same signature but different defaults are still the same type for assignability purposes.
}

type TypeParameter struct {
	ParamName string
}

func (t *TypeParameter) Name() string {
	return t.ParamName
}

func (t *TypeParameter) LLVMType() string {
	return t.ParamName
}

func (t *TypeParameter) SizeBytes() int {
	return 0
}

func (t *TypeParameter) Equals(other types.Type) bool {
	parameter, ok := other.(*TypeParameter)
	return ok && t.ParamName == parameter.ParamName
}

func (t *FunctionType) Name() string {
	paramNames := make([]string, len(t.ParamTypes))
	for i, p := range t.ParamTypes {
		paramNames[i] = p.Name()
	}
	return fmt.Sprintf("fn(%s) -> %s", strings.Join(paramNames, ",  "), t.ReturnType.Name())
}

func (t *FunctionType) LLVMType() string {
	// LLVM function types are written as: returnType(paramTypes)
	paramLLVMs := make([]string, len(t.ParamTypes))
	for i, p := range t.ParamTypes {
		paramLLVMs[i] = p.LLVMType()
	}
	return fmt.Sprintf("%s (%s)", t.ReturnType.LLVMType(), strings.Join(paramLLVMs, ", "))
}

func (t *FunctionType) SizeBytes() int {
	return 0 // Functions don't have a runtime size
}

func (t *FunctionType) Equals(other types.Type) bool {
	if fn, ok := other.(*FunctionType); ok {
		if len(t.TypeParams) != len(fn.TypeParams) {
			return false
		}
		for i := range t.TypeParams {
			if t.TypeParams[i] != fn.TypeParams[i] {
				return false
			}
		}
		if len(t.ParamTypes) != len(fn.ParamTypes) {
			return false
		}
		for i := range t.ParamTypes {
			if !t.ParamTypes[i].Equals(fn.ParamTypes[i]) {
				return false
			}
		}
		return t.ReturnType.Equals(fn.ReturnType)
	}
	return false
}

func (t *FunctionType) RequiredArgCount() int {
	for i, d := range t.Defaults {
		if d != nil {
			return i
		}
	}
	return len(t.Defaults)
}

func InferTypeArguments(fn *FunctionType, argTypes []types.Type) (map[string]types.Type, error) {
	inferred := make(map[string]types.Type, len(fn.TypeParams))
	inferredAt := make(map[string]int, len(fn.TypeParams))
	typeParams := make(map[string]bool, len(fn.TypeParams))
	for _, name := range fn.TypeParams {
		typeParams[name] = true
	}

	for i, argType := range argTypes {
		if i >= len(fn.ParamTypes) {
			break
		}
		if err := inferTypeArgument(fn.ParamTypes[i], argType, i+1, typeParams, inferred, inferredAt); err != nil {
			return nil, err
		}
	}
	for _, name := range fn.TypeParams {
		if _, ok := inferred[name]; !ok {
			return nil, fmt.Errorf("cannot infer type parameter %s from function arguments", name)
		}
	}
	return inferred, nil
}

func inferTypeArgument(
	paramType, argType types.Type,
	argIndex int,
	typeParams map[string]bool,
	inferred map[string]types.Type,
	inferredAt map[string]int,
) error {
	switch paramType := paramType.(type) {
	case *TypeParameter:
		if !typeParams[paramType.ParamName] {
			return nil
		}
		if previous, ok := inferred[paramType.ParamName]; ok {
			if !previous.Equals(argType) {
				return fmt.Errorf(
					"type parameter %s inferred as %s from argument %d and %s from argument %d",
					paramType.ParamName, previous.Name(), inferredAt[paramType.ParamName], argType.Name(), argIndex,
				)
			}
			return nil
		}
		inferred[paramType.ParamName] = argType
		inferredAt[paramType.ParamName] = argIndex
	case *PointerType:
		if argPointer, ok := argType.(*PointerType); ok {
			return inferTypeArgument(paramType.PointsTo, argPointer.PointsTo, argIndex, typeParams, inferred, inferredAt)
		}
	case *ArrayType:
		if argArray, ok := argType.(*ArrayType); ok && paramType.Length == argArray.Length {
			return inferTypeArgument(paramType.ElementType, argArray.ElementType, argIndex, typeParams, inferred, inferredAt)
		}
	}
	return nil
}
