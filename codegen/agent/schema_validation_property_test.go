package codegen

import (
	"testing"

	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/tools"
	"github.com/leanovate/gopter"
	"github.com/leanovate/gopter/gen"
	"github.com/leanovate/gopter/prop"
	"github.com/stretchr/testify/require"
)

func TestSchemaValidationSharedHelperResolvesLocalRefsAndUnicodeLengths(t *testing.T) {
	schema := []byte(`{"type":"object","properties":{"label":{"$ref":"#/$defs/Label"}},"required":["label"],"$defs":{"Label":{"type":"string","minLength":2,"maxLength":2}}}`)
	if err := tools.ValidateJSONSchema(schema, map[string]any{"label": "你好"}); err != nil {
		t.Fatalf("expected valid two-code-point string: %v", err)
	}
	if err := tools.ValidateJSONSchema(schema, map[string]any{"label": "界"}); err == nil {
		t.Fatal("expected one-code-point string to violate minLength")
	}
}

func TestSchemaValidationRejectsInvalidPayloads(t *testing.T) {
	for _, tc := range []struct {
		name, schema string
		payload      any
	}{
		{"missing age", `{"type":"object","properties":{"name":{"type":"string"},"age":{"type":"integer"}},"required":["name","age"]}`, map[string]any{"name": "test"}},
		{"empty object", `{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`, map[string]any{}},
		{"missing middle field", `{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"string"},"c":{"type":"string"}},"required":["a","b","c"]}`, map[string]any{"a": "x", "c": "z"}},
		{"number for string", `{"type":"string"}`, 123},
		{"string for integer", `{"type":"integer"}`, "not a number"},
		{"string for boolean", `{"type":"boolean"}`, "true"},
		{"string for array", `{"type":"array","items":{"type":"string"}}`, "not an array"},
		{"array for object", `{"type":"object","properties":{"name":{"type":"string"}}}`, []any{"not", "an", "object"}},
		{"wrong nested type", `{"type":"object","properties":{"count":{"type":"integer"}}}`, map[string]any{"count": "not an integer"}},
		{"short string", `{"type":"string","minLength":5}`, "abc"},
		{"long string", `{"type":"string","maxLength":3}`, "toolong"},
		{"below minimum", `{"type":"integer","minimum":10}`, float64(5)},
		{"above maximum", `{"type":"integer","maximum":10}`, float64(15)},
		{"short array", `{"type":"array","minItems":2}`, []any{"one"}},
		{"long array", `{"type":"array","maxItems":2}`, []any{"one", "two", "three"}},
		{"unknown enum", `{"type":"string","enum":["a","b","c"]}`, "d"},
		{"exclusive minimum", `{"type":"number","exclusiveMinimum":10}`, float64(10)},
		{"exclusive maximum", `{"type":"number","exclusiveMaximum":10}`, float64(10)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var invalid *tools.SchemaValidationErrors
			require.ErrorAs(t, tools.ValidateJSONSchema([]byte(tc.schema), tc.payload), &invalid)
			require.NotEmpty(t, invalid.Errors)
		})
	}
}

func TestSchemaValidationAcceptsValidPayloadsProperty(t *testing.T) {
	parameters := gopter.DefaultTestParameters()
	parameters.MinSuccessfulTests = 100
	properties := gopter.NewProperties(parameters)

	properties.Property("valid payloads are accepted by schema validation", prop.ForAll(
		func(tc validPayloadTestCase) bool {
			return tools.ValidateJSONSchema(tc.Schema, tc.Payload) == nil
		},
		genValidPayloadTestCase(),
	))

	properties.TestingRun(t)
}

type validPayloadTestCase struct {
	Schema  []byte
	Payload any
}

func genValidPayloadTestCase() gopter.Gen {
	return gen.OneGenOf(
		genValidStringPayload(),
		genValidIntegerPayload(),
		genValidObjectPayload(),
		genValidArrayPayload(),
		genValidBooleanPayload(),
	)
}

func genValidStringPayload() gopter.Gen {
	return gen.AlphaString().
		SuchThat(func(s string) bool { return len(s) >= 1 && len(s) <= 100 }).
		Map(func(s string) validPayloadTestCase {
			schema := []byte(`{"type":"string","minLength":1,"maxLength":100}`)
			return validPayloadTestCase{Schema: schema, Payload: s}
		})
}

func genValidIntegerPayload() gopter.Gen {
	return gen.IntRange(0, 100).Map(func(n int) validPayloadTestCase {
		schema := []byte(`{"type":"integer","minimum":0,"maximum":100}`)
		return validPayloadTestCase{Schema: schema, Payload: float64(n)}
	})
}

func genValidObjectPayload() gopter.Gen {
	return gen.AlphaString().
		SuchThat(func(s string) bool { return len(s) >= 1 }).
		Map(func(name string) validPayloadTestCase {
			schema := []byte(`{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}`)
			payload := map[string]any{"name": name}
			return validPayloadTestCase{Schema: schema, Payload: payload}
		})
}

func genValidArrayPayload() gopter.Gen {
	return gen.SliceOfN(3, gen.AlphaString()).Map(func(items []string) validPayloadTestCase {
		schema := []byte(`{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":10}`)
		payload := make([]any, len(items))
		for i, item := range items {
			payload[i] = item
		}
		return validPayloadTestCase{Schema: schema, Payload: payload}
	})
}

func genValidBooleanPayload() gopter.Gen {
	return gen.Bool().Map(func(b bool) validPayloadTestCase {
		schema := []byte(`{"type":"boolean"}`)
		return validPayloadTestCase{Schema: schema, Payload: b}
	})
}
