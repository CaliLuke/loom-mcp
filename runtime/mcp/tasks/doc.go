// Package tasks implements the MCP Tasks extension (io.modelcontextprotocol/tasks,
// SEP-2663) for generated MCP servers. A Selvedge workflow owns each task: its
// instance ID is the task ID, each tool attempt is an activity, tasks/update is
// a signal and tasks/cancel is a workflow cancellation. docs/formal/MCPTasks.tla
// models the lifecycle rules this package implements.
package tasks
