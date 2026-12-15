package shared

import (
	"cmp"
	"slices"

	"github.com/CaliLuke/loom/codegen"
	"github.com/CaliLuke/loom/expr"
)

// JoinImportPath resolves a package relative to Loom's generated tree.
func JoinImportPath(genpkg, rel string) string {
	return codegen.JoinImportPath(genpkg, rel)
}

// GatherAttributeImports includes the runtime type used by Any attributes.
func GatherAttributeImports(genpkg string, att *expr.AttributeExpr) []*codegen.ImportSpec {
	imports := codegen.GatherAttributeImports(genpkg, att)
	// Remove this additional walk when Loom collects JSONValue imports itself.
	// https://github.com/CaliLuke/loom/issues/1092
	var usesAny bool
	if err := codegen.Walk(att, func(a *expr.AttributeExpr) error {
		if a.Type == expr.Any {
			usesAny = true
		}
		return nil
	}); err != nil {
		panic(err)
	}
	if !usesAny {
		return imports
	}
	runtime := codegen.LoomImport("")
	i, found := slices.BinarySearchFunc(imports, runtime.Path, func(im *codegen.ImportSpec, path string) int {
		return cmp.Compare(im.Path, path)
	})
	if found {
		return imports
	}
	return slices.Insert(imports, i, runtime)
}
