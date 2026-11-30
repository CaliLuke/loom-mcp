package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/rawjson"
	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/tools"
	mcpskills "github.com/CaliLuke/loom-mcp/v2/runtime/mcp/skills"
	"github.com/stretchr/testify/require"
)

func TestSkillToolsetRegistrationExposesSkillsAsModelTools(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, "code-review")
	require.NoError(t, os.MkdirAll(skillDir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: code-review\ndescription: Review code.\nallowed-tools: shell git\n---\n# Code Review\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(skillDir, "reference.md"), []byte("# Reference\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(skillDir, "my notes.md"), []byte("# Notes\n"), 0o600))

	rt := New()
	reg := NewSkillToolsetRegistration(SkillToolsetConfig{
		Name:    "assistant.skills",
		Roots:   []string{root},
		Preload: SkillPreloadOnStart,
		Reload:  SkillReloadPerCall,
	})
	require.NoError(t, rt.RegisterToolset(reg))

	listOut, err := rt.ExecuteToolActivity(context.Background(), &ToolInput{
		RootRunID:   "root",
		ToolsetName: "assistant.skills",
		ToolName:    tools.Ident("assistant.skills.list_skills"),
		ToolCallID:  "call-list",
		Payload:     rawjson.Message([]byte(`{}`)),
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"skills":[{"name":"code-review","description":"Review code.","uri":"skill://code-review/SKILL.md","allowed_tools":["shell","git"],"preloaded":true}]}`, string(testStoredBytes(t, rt, "root", listOut.Refs.Result)))

	loadOut, err := rt.ExecuteToolActivity(context.Background(), &ToolInput{
		RootRunID:   "root",
		ToolsetName: "assistant.skills",
		ToolName:    tools.Ident("assistant.skills.load_skill_resource"),
		ToolCallID:  "call-load",
		Payload:     rawjson.Message([]byte(`{"skill":"code-review","path":"reference.md"}`)),
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"uri":"skill://code-review/reference.md","mime_type":"text/markdown","text":"# Reference\n","reloaded":true}`, string(testStoredBytes(t, rt, "root", loadOut.Refs.Result)))

	spacedOut, err := rt.ExecuteToolActivity(context.Background(), &ToolInput{
		RootRunID:   "root",
		ToolsetName: "assistant.skills",
		ToolName:    tools.Ident("assistant.skills.load_skill_resource"),
		ToolCallID:  "call-load-spaced",
		Payload:     rawjson.Message([]byte(`{"skill":"code-review","path":"my notes.md"}`)),
	})
	require.NoError(t, err, "supporting files whose names need escaping must load")
	require.JSONEq(t, `{"uri":"skill://code-review/my%20notes.md","mime_type":"text/markdown","text":"# Notes\n","reloaded":true}`, string(testStoredBytes(t, rt, "root", spacedOut.Refs.Result)))
}

func TestSkillToolsetReloadModes(t *testing.T) {
	for _, tt := range []struct {
		name     string
		reload   mcpskills.ReloadMode
		want     string
		reloaded bool
	}{
		{name: "per call rereads files", reload: SkillReloadPerCall, want: "# Second", reloaded: true},
		{name: "never reuses cached content", reload: SkillReloadNever, want: "# First"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			testSkillToolsetReload(t, tt.reload, tt.want, tt.reloaded)
		})
	}
}

func testSkillToolsetReload(t *testing.T, reload mcpskills.ReloadMode, want string, reloaded bool) {
	t.Helper()
	root := t.TempDir()
	skillDir := filepath.Join(root, "code-review")
	require.NoError(t, os.MkdirAll(skillDir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: code-review\ndescription: Review code.\n---\n# First\n"), 0o600))

	rt := New()
	reg := NewSkillToolsetRegistration(SkillToolsetConfig{
		Name:   "assistant.skills",
		Roots:  []string{root},
		Reload: reload,
	})
	require.NoError(t, rt.RegisterToolset(reg))

	payload := rawjson.Message([]byte(`{"skill":"code-review"}`))
	first, err := rt.ExecuteToolActivity(context.Background(), &ToolInput{
		RootRunID:   "root",
		ToolsetName: "assistant.skills",
		ToolName:    tools.Ident("assistant.skills.load_skill"),
		ToolCallID:  "call-first",
		Payload:     payload,
	})
	require.NoError(t, err)
	require.Contains(t, string(testStoredBytes(t, rt, "root", first.Refs.Result)), "# First")

	require.NoError(t, os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: code-review\ndescription: Review code.\n---\n# Second\n"), 0o600))
	second, err := rt.ExecuteToolActivity(context.Background(), &ToolInput{
		RootRunID:   "root",
		ToolsetName: "assistant.skills",
		ToolName:    tools.Ident("assistant.skills.load_skill"),
		ToolCallID:  "call-second",
		Payload:     payload,
	})
	require.NoError(t, err)
	result := string(testStoredBytes(t, rt, "root", second.Refs.Result))
	require.Contains(t, result, want)
	require.Equal(t, reloaded, strings.Contains(result, `"reloaded":true`))
}

func TestSkillToolsetCacheSupportsConcurrentListAndLoad(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, "code-review")
	require.NoError(t, os.MkdirAll(skillDir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: code-review\ndescription: Review code.\n---\n# Code Review\n"), 0o600))

	rt := New()
	reg := NewSkillToolsetRegistration(SkillToolsetConfig{
		Name:   "assistant.skills",
		Roots:  []string{root},
		Reload: SkillReloadNever,
	})
	require.NoError(t, rt.RegisterToolset(reg))

	ctx := context.Background()
	start := make(chan struct{})
	errs := make(chan error, 128)
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, err := rt.ExecuteToolActivity(ctx, &ToolInput{
				RootRunID:   "root",
				ToolsetName: "assistant.skills",
				ToolName:    tools.Ident("assistant.skills.list_skills"),
				ToolCallID:  "call-list",
				Payload:     rawjson.Message([]byte(`{}`)),
			})
			errs <- err
		}()
		go func() {
			defer wg.Done()
			<-start
			_, err := rt.ExecuteToolActivity(ctx, &ToolInput{
				RootRunID:   "root",
				ToolsetName: "assistant.skills",
				ToolName:    tools.Ident("assistant.skills.load_skill"),
				ToolCallID:  "call-load",
				Payload:     rawjson.Message([]byte(`{"skill":"code-review"}`)),
			})
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
}
