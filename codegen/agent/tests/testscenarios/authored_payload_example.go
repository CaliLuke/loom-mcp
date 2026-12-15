package testscenarios

import (
	. "github.com/CaliLuke/loom-mcp/v2/dsl"
	. "github.com/CaliLuke/loom/dsl"
)

// AuthoredPayloadExample returns a DSL design where the tool payload defines an
// explicit top-level Example(...) that should be preserved in generated specs.
func AuthoredPayloadExample() func() {
	return func() {
		API("alpha", func() {})

		var SummarizePayload = Type("SummarizePayload", func() {
			Attribute("query", String, "Search query.")
			Attribute("limit", Int, "Maximum number of rows.")
			Attribute("cursor", UInt64)
			Attribute("scale", Float64)
			Required("query")
			Example(Val{
				"query":  "battery alarms",
				"limit":  7,
				"cursor": uint64(18446744073709551615),
				"scale":  1e20,
			})
		})

		var SummarizeResult = Type("SummarizeResult", func() {
			Attribute("summary", String, "Summarized response.")
			Required("summary")
		})

		Service("alpha", func() {
			Agent("scribe", "Doc helper", func() {
				Use("helpers", func() {
					Tool("summarize_doc", "Summarize a document", func() {
						Args(SummarizePayload)
						Return(SummarizeResult)
					})
				})
			})
		})
	}
}
