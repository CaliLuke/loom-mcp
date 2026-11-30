// Package design declares the minimal MCP Skills extension fixture.
package design

import (
	. "github.com/CaliLuke/loom-mcp/v2/dsl"
	. "github.com/CaliLuke/loom/dsl"
)

var _ = API("skills-extension", func() {
	Title("MCP Skills Extension Fixture")
	Version("1.0.0")
	DisableAgentDocs()
})

var _ = Service("library", func() {
	Description("Minimal MCP server that serves agent skills through the Skills extension")
	MCP("library-mcp", "1.0.0", SkillDirectory("skills"))
})
