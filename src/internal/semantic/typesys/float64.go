package typesys

import "github.com/Grizak/Wick/src/internal/types"

// FloatType represents a 64-bit floating point
type FloatType struct{}

type Float64Type struct {
	FloatType
}

func (t *FloatType) Name() string {
	return "float"
}

func (t *FloatType) LLVMType() string {
	return "double"
}

func (t *FloatType) SizeBytes() int {
	return 8
}

func (t *FloatType) Equals(other types.Type) bool {
	_, ok := other.(*FloatType)
	return ok
}
