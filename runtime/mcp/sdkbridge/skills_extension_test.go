package sdkbridge

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	mcpskills "github.com/CaliLuke/loom-mcp/v2/runtime/mcp/skills"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSkillsCapabilitiesPreservesCallerCapabilities(t *testing.T) {
	caller := &mcpsdk.ServerCapabilities{Extensions: map[string]any{"example/other": map[string]any{}}}
	declared := skillsCapabilities(caller)

	assert.Equal(t, map[string]any{"directoryRead": true}, declared.Extensions[SkillsExtensionID])
	assert.Contains(t, declared.Extensions, "example/other")
	assert.NotNil(t, declared.Resources, "the Skills extension requires the resources capability")
	assert.NotContains(t, caller.Extensions, SkillsExtensionID, "caller capabilities must not be modified")
	assert.Nil(t, caller.Resources)

	assert.Contains(t, skillsCapabilities(nil).Extensions, SkillsExtensionID)
}

func TestSkillsPagination(t *testing.T) {
	items := []string{"a", "b", "c"}
	identity := func(item string) string {
		return item
	}
	tests := []struct {
		name     string
		cursor   string
		size     int
		want     []string
		wantNext string
	}{
		{name: "first page", size: 2, want: []string{"a", "b"}, wantNext: encodeCursor("b")},
		{name: "last page", cursor: encodeCursor("b"), size: 2, want: []string{"c"}},
		{name: "single page", size: 5, want: []string{"a", "b", "c"}},
		{name: "cursor between keys", cursor: encodeCursor("a0"), size: 5, want: []string{"b", "c"}},
		{name: "cursor past the end", cursor: encodeCursor("z"), size: 5, want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, next, err := page(items, identity, tt.cursor, tt.size)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantNext, next)
		})
	}
	for _, cursor := range []string{"not-a-cursor", "%%%", encodeCursor("")} {
		_, _, err := page(items, identity, cursor, 1)
		assert.Error(t, err, cursor)
	}
}

func TestSkillsExtensionRequiresResourceHandler(t *testing.T) {
	_, err := NewServer(Config{
		CompatibilityVersion: CompatibilityVersion,
		Implementation:       mcpsdk.Implementation{Name: "skills", Version: "1.0.0"},
		Skills:               &SkillsConfig{Sources: []mcpskills.Source{{Root: t.TempDir()}}},
	})
	require.ErrorContains(t, err, "requires a resource handler")
}

func TestSkillsExtensionFailsOnInvalidSkillAtConstruction(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, writeTestSkill(root, "bad", "# no frontmatter\n"))
	_, err := NewServer(Config{
		CompatibilityVersion: CompatibilityVersion,
		Implementation:       mcpsdk.Implementation{Name: "skills", Version: "1.0.0"},
		Skills: &SkillsConfig{
			Sources: []mcpskills.Source{{Root: root}},
			Handler: func(context.Context, *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
				return nil, nil
			},
		},
	})
	require.ErrorIs(t, err, mcpskills.ErrInvalidMetadata)
}

func writeTestSkill(root, name, contents string) error {
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(contents), 0o600)
}

func TestSkillsExtensionEnforcesLimitsAtConstruction(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, writeTestSkill(root, "large", "---\nname: large\ndescription: Too many files.\n---\n"))
	for i := range mcpskills.MaxSkillFiles {
		require.NoError(t, os.WriteFile(filepath.Join(root, "large", fmt.Sprintf("%03d.txt", i)), nil, 0o600))
	}
	_, err := NewServer(Config{
		CompatibilityVersion: CompatibilityVersion,
		Implementation:       mcpsdk.Implementation{Name: "skills", Version: "1.0.0"},
		Skills: &SkillsConfig{
			Sources: []mcpskills.Source{{Root: root}},
			Handler: func(context.Context, *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
				return nil, nil
			},
		},
	})
	require.ErrorIs(t, err, mcpskills.ErrLimitExceeded)
}

func TestSkillsDirectoryReadFollowsFilePolicy(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, writeTestSkill(root, "notes", "---\nname: notes\ndescription: Notes.\n---\n"))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "notes", "examples"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(root, "notes", "examples", "a.md"), []byte("a\n"), 0o600))
	for name, policy := range map[string]ResourcePolicy{
		"exact file allowlist": {AllowedURIs: []string{"skill://notes/SKILL.md", "skill://notes/examples/a.md"}},
		"prefix allowlist":     {AllowedURIs: []string{"skill://notes/"}},
		"no policy":            {},
	} {
		t.Run(name, func(t *testing.T) {
			extension := &skillsExtension{config: SkillsConfig{Sources: []mcpskills.Source{{Root: root}}, Policy: policy}, pageSize: mcpsdk.DefaultPageSize}
			for _, uri := range []string{"skill://notes", "skill://notes/examples"} {
				result, err := extension.readDirectory(t.Context(), nil, &ReadResourceDirectoryParams{URI: uri})
				require.NoError(t, err, "every directory of a served skill must be readable: %s", uri)
				assert.NotEmpty(t, result.Resources)
			}
		})
	}
	denied := &skillsExtension{
		config:   SkillsConfig{Sources: []mcpskills.Source{{Root: root}}, Policy: ResourcePolicy{DeniedURIs: []string{"skill://notes/examples/"}}},
		pageSize: mcpsdk.DefaultPageSize,
	}
	_, err := denied.readDirectory(t.Context(), nil, &ReadResourceDirectoryParams{URI: "skill://notes"})
	require.ErrorContains(t, err, "is not a directory resource", "denying any file hides the whole skill")
}
