package codegen

import (
	"testing"

	"github.com/CaliLuke/loom/expr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPayloadExampleWireShape(t *testing.T) {
	for _, tc := range []struct {
		name    string
		shape   expr.DataType
		example any
		want    string
	}{
		{"untagged", &expr.Union{Untagged: true, TypeName: "Choice", Values: []*expr.NamedAttributeExpr{
			{Name: "text", Attribute: &expr.AttributeExpr{Type: expr.String}},
			{Name: "flag", Attribute: &expr.AttributeExpr{Type: expr.Boolean}},
		}}, "hello", `"hello"`},
		{"wire name", &expr.Object{{Name: "field:wire", Attribute: &expr.AttributeExpr{Type: expr.String}}}, map[string]any{"field:wire": "hello"}, `{"wire":"hello"}`},
		{"exact integer", expr.Int64, int64(9007199254740993), "9007199254740993"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			att := &expr.AttributeExpr{Type: tc.shape, UserExamples: []*expr.ExampleExpr{{Value: tc.example}}}
			got, err := payloadExample(att, att, att)
			require.NoError(t, err)
			assert.Equal(t, tc.want, string(got))
		})
	}
}
