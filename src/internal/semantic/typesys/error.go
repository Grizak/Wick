package typesys

import "github.com/Grizak/Wick/src/internal/types"

// ErrorType is returned when type inference fails. The real
// diagnostic has already been recorded, so ErrorType exists
// only to let callers continue without nil dereferences or
// cascading secondary errors.
type ErrorType struct{}

func (t *ErrorType) Name() string     { return "<error>" }
func (t *ErrorType) LLVMType() string { return "i64" }
func (t *ErrorType) SizeBytes() int   { return 8 }

// Equals returns true for everything: a mismatch against an
// error type is never a new error worth reporting.
func (t *ErrorType) Equals(other types.Type) bool { return true }

func IsError(t types.Type) bool {
	_, ok := t.(*ErrorType)
	return ok
}
