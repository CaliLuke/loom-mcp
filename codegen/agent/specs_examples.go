package codegen

import (
	"fmt"
	"strings"

	"github.com/CaliLuke/loom/expr"
)

// payloadExample projects an authored example through the public payload shape.
// Only absent examples are synthesized, directly from the advertised fields.
func payloadExample(source, transport, advertised *expr.AttributeExpr) ([]byte, error) {
	if advertised == nil || advertised.Type == nil || advertised.Type == expr.Empty {
		return nil, nil
	}
	values := expr.NewValueContext()
	original, err := values.NewOccurrence(source)
	if err != nil {
		return nil, err
	}
	policy := expr.ExamplePolicy{Reachable: true}
	authored, supplied := values.SelectExample(original, policy).Source()
	if !supplied {
		transport = advertised
	}
	occurrence, err := values.NewOccurrence(transport)
	if err != nil {
		return nil, err
	}
	var result expr.ValueResult
	if supplied {
		result = values.Resolve(occurrence, authored, expr.ValueRoleExample)
	} else {
		selection := values.SelectExample(occurrence, policy)
		result = values.Synthesize(selection, &expr.ExampleGenerator{Randomizer: expr.NewDeterministicRandomizer()})
	}
	if result.Outcome() == expr.ValueSuppressed {
		return nil, nil
	}
	if diagnostics := result.Diagnostics(); len(diagnostics) > 0 {
		d := diagnostics[0]
		path := strings.Join(append([]string{"payload"}, d.Path...), ".")
		if d.Code == "union" && result.Outcome() == expr.ValueInvalid {
			return nil, fmt.Errorf("union example at %s does not match any variant", path)
		}
		return nil, fmt.Errorf("example at %s: %s", path, d.Message)
	}
	request := expr.ValuePlanRequest{Codec: expr.ValueCodecJSON, Use: expr.ValuePlanDocumentation}
	if advertised == transport {
		request.TargetOccurrence = occurrence
	} else {
		request.Target = advertised
	}
	plan, err := values.NewValuePlan(occurrence, request)
	if err != nil {
		return nil, err
	}
	projected := values.ProjectJSON(result, plan)
	if err := projected.Err(); err != nil {
		return nil, err
	}
	wire, ok := projected.JSON()
	if !ok {
		return nil, fmt.Errorf("project payload example: %v", projected.Diagnostics())
	}
	if string(wire) == "{}" {
		return nil, nil
	}
	return wire, nil
}
