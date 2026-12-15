package shared

import (
	"github.com/CaliLuke/loom/codegen"
	"github.com/CaliLuke/loom/expr"
)

// JoinImportPath resolves a package relative to Loom's generated tree.
func JoinImportPath(genpkg, rel string) string {
	return codegen.JoinImportPath(genpkg, rel)
}

// GatherAttributeImports returns the imports required by Loom's Go type renderer.
func GatherAttributeImports(genpkg string, att *expr.AttributeExpr) []*codegen.ImportSpec {
	return codegen.GatherAttributeImports(genpkg, att)
}
