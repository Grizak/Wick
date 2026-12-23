package codegen

import (
	"fmt"

	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/semantic/typesys"
	"github.com/Grizak/Wick/src/internal/types"
	"tinygo.org/x/go-llvm"
)

func (g *Generator) generateSumConstructor(call *ast.NodeFuncCall, sum *typesys.SumType, tag int, variant typesys.SumVariant) (llvm.Value, error) {
	resultType := g.llvmType(sum)
	result := llvm.ConstNull(resultType)
	result = g.builder.CreateInsertValue(result, llvm.ConstInt(g.context.Int32Type(), uint64(tag), false), 0, g.newValueName("sum_tag"))
	if variant.HasPayload {
		payloadType := g.typeChecker.InferType(&call.Args[0])
		payload, err := g.generateExpression(call.Args[0])
		if err != nil {
			return llvm.Value{}, err
		}
		payload, err = g.coerceValue(payload, payloadType, variant.Payload, g.newValueName("sum_payload_coerce"))
		if err != nil {
			return llvm.Value{}, g.error(err.Error(), call.Pos)
		}
		encoded, err := g.encodeSumPayload(payload, variant.Payload, call.Pos)
		if err != nil {
			return llvm.Value{}, err
		}
		result = g.builder.CreateInsertValue(result, encoded, 1, g.newValueName("sum_payload"))
	}
	return result, nil
}

func (g *Generator) encodeSumPayload(value llvm.Value, source types.Type, pos types.Position) (llvm.Value, error) {
	to := g.context.Int64Type()
	switch source.(type) {
	case *typesys.PointerType, *typesys.StringType, *typesys.FunctionType:
		return g.builder.CreatePtrToInt(value, to, g.newValueName("sum_payload_ptr")), nil
	case *typesys.FloatType:
		return g.builder.CreateBitCast(value, to, g.newValueName("sum_payload_float")), nil
	default:
		from := g.llvmType(source)
		if from.TypeKind() != llvm.IntegerTypeKind {
			return llvm.Value{}, g.error("aggregate sum payloads are not supported", pos)
		}
		if from.IntTypeWidth() < 64 {
			if _, ok := source.(*typesys.BoolType); ok {
				return g.builder.CreateZExt(value, to, g.newValueName("sum_payload_int")), nil
			}
			return g.builder.CreateSExt(value, to, g.newValueName("sum_payload_int")), nil
		}
		if from.IntTypeWidth() == 64 {
			return value, nil
		}
		return llvm.Value{}, g.error("sum payloads wider than 64 bits are not supported", pos)
	}
}

func (g *Generator) decodeSumPayload(value llvm.Value, target types.Type, pos types.Position) (llvm.Value, error) {
	to := g.llvmType(target)
	switch target.(type) {
	case *typesys.PointerType, *typesys.StringType, *typesys.FunctionType:
		return g.builder.CreateIntToPtr(value, to, g.newValueName("sum_payload_ptr")), nil
	case *typesys.FloatType:
		return g.builder.CreateBitCast(value, to, g.newValueName("sum_payload_float")), nil
	default:
		if to.TypeKind() != llvm.IntegerTypeKind {
			return llvm.Value{}, g.error("aggregate sum payloads are not supported", pos)
		}
		width := to.IntTypeWidth()
		if width < 64 {
			return g.builder.CreateTrunc(value, to, g.newValueName("sum_payload_int")), nil
		}
		if width == 64 {
			return value, nil
		}
		return llvm.Value{}, g.error("sum payloads wider than 64 bits are not supported", pos)
	}
}

func (g *Generator) generateMatch(node *ast.NodeMatch) error {
	diagStart := len(g.typeChecker.Diags)
	g.typeChecker.CheckMatch(node)
	if len(g.typeChecker.Diags) > diagStart {
		return g.typeChecker.Diags[diagStart].Err
	}
	sum, ok := g.typeChecker.InferType(&node.Expr).(*typesys.SumType)
	if !ok {
		return g.error("match requires a sum type", node.Pos)
	}
	value, err := g.generateExpression(node.Expr)
	if err != nil {
		return err
	}
	tagValue := g.builder.CreateExtractValue(value, 0, g.newValueName("match_tag"))
	payloadValue := g.builder.CreateExtractValue(value, 1, g.newValueName("match_payload"))
	merge := g.newBlock("match_end")
	invalid := g.newBlock("match_invalid")
	switchValue := g.builder.CreateSwitch(tagValue, invalid, len(node.Arms))
	armBlocks := make([]llvm.BasicBlock, len(node.Arms))
	for i, arm := range node.Arms {
		_, tag, _, found := g.typeChecker.SumVariant(sum.Name(), arm.Variant)
		if !found {
			return g.error(fmt.Sprintf("unknown variant %s for %s", arm.Variant, sum.Name()), arm.Pos)
		}
		armBlocks[i] = g.newBlock("match_" + arm.Variant)
		switchValue.AddCase(llvm.ConstInt(g.context.Int32Type(), uint64(tag), false), armBlocks[i])
	}
	g.builder.SetInsertPointAtEnd(invalid)
	g.builder.CreateUnreachable()
	for i, arm := range node.Arms {
		g.builder.SetInsertPointAtEnd(armBlocks[i])
		g.enterScope()
		g.typeChecker.EnterScope()
		if arm.Binding != nil {
			_, _, variant, found := g.typeChecker.SumVariant(sum.Name(), arm.Variant)
			if !found || !variant.HasPayload || variant.Payload == nil {
				g.typeChecker.ExitScope()
				g.exitScope()
				return g.error("invalid payload binding in match arm", arm.Pos)
			}
			payload, err := g.decodeSumPayload(payloadValue, variant.Payload, arm.Pos)
			if err != nil {
				g.typeChecker.ExitScope()
				g.exitScope()
				return err
			}
			if err := g.scope.declare(*arm.Binding, Symbol{llvmValue: payload, isConst: true, symbolType: variant.Payload}); err != nil {
				g.typeChecker.ExitScope()
				g.exitScope()
				return g.error(err.Error(), arm.Pos)
			}
			g.typeChecker.Environment().Define(*arm.Binding, variant.Payload)
		}
		if err := g.generateStatements(arm.Body.Statements); err != nil {
			g.typeChecker.ExitScope()
			g.exitScope()
			return err
		}
		g.typeChecker.ExitScope()
		g.exitScope()
		if !g.currentBlockTerminated() {
			g.builder.CreateBr(merge)
		}
	}
	g.builder.SetInsertPointAtEnd(merge)
	return nil
}
