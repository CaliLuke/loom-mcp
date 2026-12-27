package agent

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProviderKind_String(t *testing.T) {
	tests := []struct {
		kind ProviderKind
		want string
	}{
		{ProviderLocal, "local"},
		{ProviderMCP, "mcp"},
		{ProviderRegistry, "registry"},
		{ProviderKind(99), "unknown(99)"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			require.Equal(t, tt.want, tt.kind.String())
		})
	}
}

func TestProviderExpr_EvalName(t *testing.T) {
	tests := []struct {
		name     string
		provider *ProviderExpr
		want     string
	}{
		{
			name:     "local provider",
			provider: &ProviderExpr{Kind: ProviderLocal},
			want:     "local provider",
		},
		{
			name: "MCP provider",
			provider: &ProviderExpr{
				Kind:       ProviderMCP,
				MCPService: "assistant-service",
				MCPToolset: "assistant-mcp",
			},
			want: `MCP provider (service="assistant-service", toolset="assistant-mcp")`,
		},
		{
			name: "registry provider with registry",
			provider: &ProviderExpr{
				Kind:        ProviderRegistry,
				Registry:    &RegistryExpr{Name: "corp-registry"},
				ToolsetName: "data-tools",
			},
			want: `registry provider (registry="corp-registry", toolset="data-tools")`,
		},
		{
			name: "registry provider without registry",
			provider: &ProviderExpr{
				Kind:        ProviderRegistry,
				ToolsetName: "data-tools",
			},
			want: `registry provider (registry="", toolset="data-tools")`,
		},
		{
			name:     "unknown kind defaults to local",
			provider: &ProviderExpr{Kind: ProviderKind(99)},
			want:     "local provider",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, tt.provider.EvalName())
		})
	}
}
