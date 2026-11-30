// Package design declares the minimal MCP Tasks extension fixture.
package design

import (
	. "github.com/CaliLuke/loom-mcp/v2/dsl"
	. "github.com/CaliLuke/loom/dsl"
)

var _ = API("tasks", func() {
	Title("MCP Tasks Extension Fixture")
	Version("1.0.0")
	DisableAgentDocs()
})

var _ = Service("jobs", func() {
	Description("Minimal MCP Tasks extension conformance fixture")
	MCP("jobs-mcp", "1.0.0")

	Method("sum", func() {
		Payload(func() {
			Attribute("values", ArrayOf(Int), "Values to add")
			Attribute("gate", String, "Test gate that holds the call until released")
			Required("values")
		})
		Result(func() {
			Attribute("total", Int, "Sum of the values")
			Required("total")
		})
		Tool("sum", "Add values in a task", ToolTask())
	})

	Method("approve", func() {
		Payload(func() {
			Attribute("item", String, "Item to approve")
			Required("item")
		})
		Result(func() {
			Attribute("approved", Boolean, "Whether the user approved the item")
			Attribute("note", String, "Note supplied with the decision")
			Required("approved")
		})
		Tool("approve", "Ask the user to approve an item", ToolTask())
	})

	Method("archive", func() {
		Payload(func() {
			Attribute("prefix", String, "Prefix of the records to archive")
			Required("prefix")
		})
		Result(func() {
			Attribute("archived", Int, "Number of archived records")
			Required("archived")
		})
		Tool("archive", "Archive records; requires the tasks extension", ToolTask(TaskRequired()))
	})

	Method("echo", func() {
		Payload(func() {
			Attribute("text", String, "Text to echo")
			Required("text")
		})
		Result(func() {
			Attribute("text", String, "Echoed text")
			Required("text")
		})
		Tool("echo", "Echo text synchronously")
	})
})
