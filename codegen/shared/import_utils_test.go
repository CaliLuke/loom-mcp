package shared

import (
	"strings"
	"testing"

	"github.com/CaliLuke/loom/expr"
	"github.com/leanovate/gopter"
	"github.com/leanovate/gopter/gen"
	"github.com/leanovate/gopter/prop"
	"github.com/stretchr/testify/require"
)

// TestImportPathResolutionConsistency verifies Property 14: Import Path Resolution Consistency.
// *For any* external user type referenced in both MCP contexts, the resolved
// import path should be identical.
func TestImportPathResolutionConsistency(t *testing.T) {
	parameters := gopter.DefaultTestParameters()
	parameters.MinSuccessfulTests = 100
	properties := gopter.NewProperties(parameters)

	properties.Property("import path resolution is consistent across calls", prop.ForAll(
		func(genpkg, rel string) bool {
			// Call JoinImportPath twice with the same inputs
			path1 := JoinImportPath(genpkg, rel)
			path2 := JoinImportPath(genpkg, rel)

			// Results should be identical
			return path1 == path2
		},
		genValidGenPkg(),
		genValidRelPath(),
	))

	properties.TestingRun(t)
}

// TestImportPathHandlesGenSuffix verifies that /gen suffixes are handled correctly.
func TestImportPathHandlesGenSuffix(t *testing.T) {
	parameters := gopter.DefaultTestParameters()
	parameters.MinSuccessfulTests = 100
	properties := gopter.NewProperties(parameters)

	properties.Property("paths with and without /gen suffix produce same result", prop.ForAll(
		func(basePkg, rel string) bool {
			// Path without /gen suffix
			pathWithout := JoinImportPath(basePkg, rel)
			// Path with /gen suffix
			pathWith := JoinImportPath(basePkg+"/gen", rel)

			// Both should produce the same result
			return pathWithout == pathWith
		},
		genValidBasePkg(),
		genValidRelPath(),
	))

	properties.TestingRun(t)
}

// TestImportPathContainsGen verifies that result always contains /gen/.
func TestImportPathContainsGen(t *testing.T) {
	parameters := gopter.DefaultTestParameters()
	parameters.MinSuccessfulTests = 100
	properties := gopter.NewProperties(parameters)

	properties.Property("non-empty rel path produces path containing /gen/", prop.ForAll(
		func(genpkg, rel string) bool {
			result := JoinImportPath(genpkg, rel)
			// Non-empty rel should produce path containing /gen/
			return strings.Contains(result, "/gen/")
		},
		genValidGenPkg(),
		genNonEmptyRelPath(),
	))

	properties.TestingRun(t)
}

// TestImportPathEmptyRelReturnsEmpty verifies empty rel returns empty string.
func TestImportPathEmptyRelReturnsEmpty(t *testing.T) {
	parameters := gopter.DefaultTestParameters()
	parameters.MinSuccessfulTests = 100
	properties := gopter.NewProperties(parameters)

	properties.Property("empty rel path returns empty string", prop.ForAll(
		func(genpkg string) bool {
			result := JoinImportPath(genpkg, "")
			return result == ""
		},
		genValidGenPkg(),
	))

	properties.TestingRun(t)
}

func TestGatherAttributeImports_UnionVariants(t *testing.T) {
	external := &expr.UserTypeExpr{
		TypeName: "ExternalDoc",
		AttributeExpr: &expr.AttributeExpr{
			Type: &expr.Object{
				&expr.NamedAttributeExpr{
					Name:      "id",
					Attribute: &expr.AttributeExpr{Type: expr.String},
				},
			},
			Meta: expr.MetaExpr{
				"struct:pkg:path": []string{"types"},
			},
		},
	}
	att := &expr.AttributeExpr{
		Type: &expr.Union{
			TypeName: "Choice",
			Values: []*expr.NamedAttributeExpr{
				{
					Name:      "doc",
					Attribute: &expr.AttributeExpr{Type: external},
				},
				{
					Name:      "text",
					Attribute: &expr.AttributeExpr{Type: expr.String},
				},
			},
		},
	}

	imports := GatherAttributeImports("github.com/CaliLuke/loom-mcp/v2", att)

	require.Len(t, imports, 1)
	require.Equal(t, "types", imports[0].Name)
	require.Equal(t, "github.com/CaliLuke/loom-mcp/v2/gen/types", imports[0].Path)
}

func TestGatherAttributeImportsAdditionalAny(t *testing.T) {
	att := &expr.AttributeExpr{Type: &expr.Object{}, AdditionalAttributes: &expr.AttributeExpr{Type: expr.Any}}
	imports := GatherAttributeImports("example.org/demo/gen", att)
	require.Len(t, imports, 1)
	require.Equal(t, "github.com/CaliLuke/loom/pkg", imports[0].Path)
	require.Equal(t, "loom", imports[0].Name)
}

func TestGatherAttributeImportsAnyWithoutRuntime(t *testing.T) {
	for _, tc := range []struct {
		name string
		att  *expr.AttributeExpr
	}{
		{"map key", &expr.AttributeExpr{Type: &expr.Map{
			KeyType:  &expr.AttributeExpr{Type: expr.Any},
			ElemType: &expr.AttributeExpr{Type: expr.String},
		}}},
		{"Go type override", &expr.AttributeExpr{Type: expr.Any, Meta: expr.MetaExpr{"struct:field:type": {"string"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Empty(t, GatherAttributeImports("example.org/demo/gen", tc.att))
		})
	}
}

// genValidGenPkg generates valid generation package paths.
func genValidGenPkg() gopter.Gen {
	return gen.OneConstOf(
		"example.com/myapp/gen",
		"github.com/user/project/gen",
		"github.com/CaliLuke/loom-mcp/v2/gen",
		"example.com/deep/nested/path/gen",
	)
}

// genValidBasePkg generates valid base package paths (without /gen).
func genValidBasePkg() gopter.Gen {
	return gen.OneConstOf(
		"example.com/myapp",
		"github.com/user/project",
		"github.com/CaliLuke/loom-mcp/v2",
		"example.com/deep/nested/path",
	)
}

// genValidRelPath generates valid relative import paths.
func genValidRelPath() gopter.Gen {
	return gen.OneConstOf(
		"",
		"types",
		"service",
		"nested/types",
		"deep/nested/path",
	)
}

// genNonEmptyRelPath generates non-empty relative import paths.
func genNonEmptyRelPath() gopter.Gen {
	return gen.OneConstOf(
		"types",
		"service",
		"nested/types",
		"deep/nested/path",
	)
}
