// Package shared provides common infrastructure for protocol code generation
// shared between MCP implementations.
package shared

import (
	"github.com/CaliLuke/loom/eval"
	"github.com/CaliLuke/loom/expr"
)

type (
	// ProtocolExprBuilderBase provides common expression building functionality
	// shared between MCP protocol implementations.
	ProtocolExprBuilderBase struct {
		types                   map[string]*expr.UserTypeExpr
		insertKeys              []string // tracks insertion order for deterministic iteration
		pendingValidationErrors eval.MultiError
	}
)

// NewProtocolExprBuilderBase creates a new base expression builder.
func NewProtocolExprBuilderBase() *ProtocolExprBuilderBase {
	return &ProtocolExprBuilderBase{
		types: make(map[string]*expr.UserTypeExpr),
	}
}

// PrepareAndValidate runs Loom's isolated lifecycle only when the builder
// has no outstanding errors. A failed build must never finalize its root.
func (b *ProtocolExprBuilderBase) PrepareAndValidate(root *expr.RootExpr) error {
	if len(b.pendingValidationErrors) > 0 {
		pending := b.pendingValidationErrors
		b.pendingValidationErrors = nil
		return pending
	}
	return expr.PrepareValidateFinalize(root)
}

// RecordValidationError saves a construction error for the next validation.
func (b *ProtocolExprBuilderBase) RecordValidationError(err error) {
	if err != nil {
		b.pendingValidationErrors = append(b.pendingValidationErrors, &eval.Error{GoError: err})
	}
}

// CollectUserTypes returns all user types referenced by the protocol service
// in a deterministic order for stable code generation. The order is based on
// insertion order, then sorted alphabetically using insertion sort.
func (b *ProtocolExprBuilderBase) CollectUserTypes() []expr.UserType {
	keys := make([]string, 0, len(b.types))
	for k := range b.types {
		keys = append(keys, k)
	}
	// Simple insertion sort for deterministic ordering
	for i := 1; i < len(keys); i++ {
		j := i
		for j > 0 && keys[j-1] > keys[j] {
			keys[j-1], keys[j] = keys[j], keys[j-1]
			j--
		}
	}
	out := make([]expr.UserType, 0, len(keys))
	for _, k := range keys {
		out = append(out, b.types[k])
	}
	return out
}

// GetOrCreateType retrieves or creates a named user type used by the protocol model.
func (b *ProtocolExprBuilderBase) GetOrCreateType(name string, builder func() *expr.AttributeExpr) *expr.UserTypeExpr {
	if t, ok := b.types[name]; ok {
		return t
	}

	t := &expr.UserTypeExpr{
		TypeName:      name,
		AttributeExpr: builder(),
	}
	b.types[name] = t
	b.insertKeys = append(b.insertKeys, name)
	return t
}

// UserTypeAttr returns an attribute that references the user type with the
// given name. This ensures downstream codegen treats the payload/result as a
// user type instead of inlining the underlying object.
func (b *ProtocolExprBuilderBase) UserTypeAttr(name string, builder func() *expr.AttributeExpr) *expr.AttributeExpr {
	return &expr.AttributeExpr{Type: b.GetOrCreateType(name, builder)}
}

// Types returns the internal types map for direct access when needed.
func (b *ProtocolExprBuilderBase) Types() map[string]*expr.UserTypeExpr {
	return b.types
}
