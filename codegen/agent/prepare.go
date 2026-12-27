package codegen

import (
	"github.com/CaliLuke/loom/eval"
	goaexpr "github.com/CaliLuke/loom/expr"

	agentsExpr "github.com/CaliLuke/loom-mcp/v2/expr/agent"
	gcodegen "github.com/CaliLuke/loom/codegen"
)

// Prepare ensures that any external user types referenced by agent tool shapes
// (including method-backed tools) are present in the Goa root and marked for
// generation. This allows core Goa codegen to emit the corresponding Go types
// in their intended packages when only referenced indirectly by agent specs.
//
// The function is intentionally conservative: it walks tool Args/Return and, if
// available, bound method payload/result attributes to collect all referenced
// user types. For each user type, if it is not already part of goaexpr.Root.Types,
// it is appended and marked with the "type:generate:force" meta so core codegen
// generates it even when not directly used by a service method payload/result.
//
// This function must not synthesize additional user types (for example, union
// branch aliases). Goa's generators already emit all required union helpers when
// the containing user types are forced for generation; injecting synthetic alias
// user types can create duplicate names and broken references across packages.
func Prepare(_ string, _ []eval.Root) error {
	if agentsExpr.Root == nil {
		return nil
	}
	// Build quick lookups of existing user type IDs/names to avoid duplicates.
	existingByID := make(map[string]struct{})
	existingByName := make(map[string]struct{})
	for _, ut := range goaexpr.Root.Types {
		existingByID[ut.ID()] = struct{}{}
		existingByName[ut.Name()] = struct{}{}
	}
	for _, a := range agentsExpr.Root.Agents {
		// Collect toolsets from both Used and Exported groups.
		var toolsets []*agentsExpr.ToolsetExpr
		if a.Used != nil {
			toolsets = append(toolsets, a.Used.Toolsets...)
		}
		if a.Exported != nil {
			toolsets = append(toolsets, a.Exported.Toolsets...)
		}
		for _, ts := range toolsets {
			for _, t := range ts.Tools {
				// Prepare the tool expression (inheritance from method)
				if t.Method != nil {
					if t.Args.Type == goaexpr.Empty {
						t.Args = goaexpr.DupAtt(t.Method.Payload)
					}
					if t.Return.Type == goaexpr.Empty {
						t.Return = goaexpr.DupAtt(t.Method.Result)
					}
				}

				// Preserve the unmodified shapes for dependency forcing. Tool schemas
				// may hide injected fields, but code generation must still force
				// generation of all Go types required by the original design.
				argsForForce := t.Args
				returnForForce := t.Return

				// Handle injected fields by hiding them from JSON (LLM view)
				if len(t.InjectedFields) > 0 {
					t.Args = flattenAndHide(t.Args, t.InjectedFields)
				}

				// Walk Args and Return shapes only. Goa will generate method
				// payloads and results as part of service generation.
				if err := collectAndForceTypes(argsForForce, existingByID, existingByName); err != nil {
					return err
				}
				if err := collectAndForceTypes(returnForForce, existingByID, existingByName); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// copyInjectionPayload keeps both the named payload's requirements and any
// additional fields required by this tool when unwrapping a named type.
func copyInjectionPayload(att *goaexpr.AttributeExpr) *goaexpr.AttributeExpr {
	out := goaexpr.DupAtt(att)
	if ut, ok := out.Type.(goaexpr.UserType); ok {
		inner := ut.Attribute()
		if out.Validation == nil {
			out.Validation = inner.Validation
		} else {
			out.Validation.AddRequired(inner.AllRequired()...)
		}
		out.Type = inner.Type
	}
	return out
}

// flattenAndHide preserves injected fields for dispatch but omits them from JSON.
func flattenAndHide(att *goaexpr.AttributeExpr, injected []string) *goaexpr.AttributeExpr {
	if att == nil {
		return nil
	}
	out := copyInjectionPayload(att)
	if obj, ok := out.Type.(*goaexpr.Object); ok {
		for _, fieldName := range injected {
			if field := obj.Attribute(fieldName); field != nil {
				if field.Meta == nil {
					field.Meta = make(goaexpr.MetaExpr)
				}
				field.Meta["struct:tag:json"] = []string{"-"}
				if out.Validation != nil {
					out.Validation.RemoveRequired(fieldName)
				}
			}
		}
	}
	return out
}

// collectAndForceTypes walks the attribute recursively and ensures any
// encountered user types are marked with the "type:generate:force" meta and
// present in goaexpr.Root.Types. The walk recurses into user type attributes
// as well (including alias bases and extended bases) using a visited set.
func collectAndForceTypes(att *goaexpr.AttributeExpr, existingByID, existingByName map[string]struct{}) error {
	if att == nil || att.Type == nil || att.Type == goaexpr.Empty {
		return nil
	}
	visited := make(map[string]struct{})
	var walkUT func(ut goaexpr.UserType) error
	walkUT = func(ut goaexpr.UserType) error {
		if ut == nil {
			return nil
		}
		if _, seen := visited[ut.ID()]; seen {
			return nil
		}
		visited[ut.ID()] = struct{}{}

		// Mark for generation across services. Preserve any existing meta.
		ut.Attribute().AddMeta("type:generate:force")
		if _, ok := existingByID[ut.ID()]; !ok {
			goaexpr.Root.Types = append(goaexpr.Root.Types, ut)
			existingByID[ut.ID()] = struct{}{}
			existingByName[ut.Name()] = struct{}{}
		}

		// Recurse into the user type attribute to catch nested user types as well as
		// dependencies captured via attribute bases/references and union branches.
		if err := gcodegen.Walk(ut.Attribute(), func(a *goaexpr.AttributeExpr) error {
			if a == nil || a.Type == nil || a.Type == goaexpr.Empty {
				return nil
			}
			return walkAttributeDependencyTypes(a, walkUT)
		}); err != nil {
			return err
		}

		return nil
	}

	if err := gcodegen.Walk(att, func(a *goaexpr.AttributeExpr) error {
		if a == nil || a.Type == nil || a.Type == goaexpr.Empty {
			return nil
		}
		return walkAttributeDependencyTypes(a, walkUT)
	}); err != nil {
		return err
	}

	return nil
}

func walkAttributeDependencyTypes(att *goaexpr.AttributeExpr, walkUT func(goaexpr.UserType) error) error {
	if att == nil || att.Type == nil || att.Type == goaexpr.Empty {
		return nil
	}

	// Primary type reference.
	if ut, ok := att.Type.(goaexpr.UserType); ok && ut != nil {
		if err := walkUT(ut); err != nil {
			return err
		}
	}

	// Bases and references may carry user types even when att.Type is a primitive.
	for _, dt := range att.Bases {
		ut, ok := dt.(goaexpr.UserType)
		if !ok || ut == nil {
			continue
		}
		if err := walkUT(ut); err != nil {
			return err
		}
	}
	for _, dt := range att.References {
		ut, ok := dt.(goaexpr.UserType)
		if !ok || ut == nil {
			continue
		}
		if err := walkUT(ut); err != nil {
			return err
		}
	}

	return nil
}
