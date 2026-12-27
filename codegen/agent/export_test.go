package codegen

import "github.com/CaliLuke/loom/eval"

// BuildDataForTest exposes buildGeneratorData to external tests.
func BuildDataForTest(genpkg string, roots []eval.Root) (*GeneratorData, error) {
	return buildGeneratorData(genpkg, roots)
}

// BuildToolSpecsDataForTest exposes buildToolSpecsDataFor to external tests.
func BuildToolSpecsDataForTest(agent *AgentData) (*toolSpecsData, error) {
	return buildToolSpecsDataFor(agent.Genpkg, agent.Tools)
}

// CollectTypeInfoForTest returns a map of type name to definition for all
// types captured in the tool specs data (in declaration order).
func CollectTypeInfoForTest(specs *toolSpecsData) map[string]string {
	out := make(map[string]string)
	if specs == nil {
		return out
	}
	for _, td := range specs.typesList() {
		out[td.TypeName] = td.Def
	}
	return out
}

// CollectTypeSchemasForTest returns a map of type name to JSON schema bytes for
// all types captured in tool specs data.
func CollectTypeSchemasForTest(specs *toolSpecsData) map[string][]byte {
	out := make(map[string][]byte)
	if specs == nil {
		return out
	}
	for _, td := range specs.typesList() {
		if len(td.SchemaJSON) == 0 {
			continue
		}
		out[td.TypeName] = td.SchemaJSON
	}
	return out
}
