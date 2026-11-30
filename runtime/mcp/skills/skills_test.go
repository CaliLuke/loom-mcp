package skills

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const pdfSkill = "---\nname: pdf-processing\ndescription: Extract, fill, and assemble PDF documents\n---\n\n# PDF processing\n\nChoose the matching template from `templates/`.\n"

func TestSkillsBuildsCompleteManifest(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "pdf-processing/SKILL.md", pdfSkill)
	writeFile(t, root, "pdf-processing/templates/invoice.md", "# Invoice\n\nCustomer:\nAmount:\n")
	writeFile(t, root, "pdf-processing/a-first.txt", "sorted before SKILL.md by name\n")
	writeFile(t, root, "pdf-processing/templates/regional/eu.md", "# EU\n")
	require.NoError(t, os.Symlink(filepath.Join(root, "pdf-processing", "templates", "invoice.md"), filepath.Join(root, "pdf-processing", "link.md")))
	writeFile(t, root, "not-a-skill/README.md", "no SKILL.md\n")

	sources := []Source{{Root: root}}
	resources, err := List(t.Context(), sources)
	require.NoError(t, err)
	require.Len(t, resources, 1)
	assert.Equal(t, []string{
		"skill://pdf-processing/SKILL.md",
		"skill://pdf-processing/a-first.txt",
		"skill://pdf-processing/templates/invoice.md",
		"skill://pdf-processing/templates/regional/eu.md",
	}, resources[0].Files)
	entries, err := Entries(t.Context(), sources, []string{"skill://pdf-processing/SKILL.md", "skill://missing/SKILL.md"})
	require.NoError(t, err)
	require.Len(t, entries, 1, "a URI that names no skill is skipped")
	entry := entries[0]
	assert.Equal(t, "skill://pdf-processing/SKILL.md", entry.URI)
	assert.Equal(t, map[string]any{"name": "pdf-processing", "description": "Extract, fill, and assemble PDF documents"}, entry.Frontmatter)
	assert.Equal(t, []SkillResource{
		{URI: "skill://pdf-processing/SKILL.md", Digest: "sha256:99b737495721155ece826d57521e2d66141ebdc1344a400487481ea2642ab19e", Size: 151},
		resourceFor(t, root, "pdf-processing", "a-first.txt"),
		{URI: "skill://pdf-processing/templates/invoice.md", Digest: "sha256:61f4ea6d2c75fde1b4977219e7e3107d491c3c26aefb6686e84d6281c088d9ee", Size: 29},
		resourceFor(t, root, "pdf-processing", "templates/regional/eu.md"),
	}, entry.Resources, "SKILL.md comes first, other files sort by path, symbolic links are excluded")

	entry.Frontmatter["name"] = "mutated"
	again, err := Entries(t.Context(), sources, []string{"skill://pdf-processing/SKILL.md"})
	require.NoError(t, err)
	assert.Equal(t, "pdf-processing", again[0].Frontmatter["name"], "entries must not share frontmatter state")
}

func TestDiscoveryOrdersByURI(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "a/SKILL.md", "---\nname: a\ndescription: d\n---\n")
	writeFile(t, root, "a-b/SKILL.md", "---\nname: a-b\ndescription: d\n---\n")
	writeFile(t, root, "a/b.md", "b\n")
	writeFile(t, root, "a/c.md", "c\n")
	writeFile(t, root, "a/\u00e9.md", "e\n")
	sources := []Source{{Root: root}}

	resources, err := List(t.Context(), sources)
	require.NoError(t, err)
	require.Len(t, resources, 2)
	assert.Equal(t, []string{"skill://a-b/SKILL.md", "skill://a/SKILL.md"}, []string{resources[0].URI, resources[1].URI}, "skills sort by URI, where - sorts before /")
	assert.Equal(t, []string{"skill://a/SKILL.md", "skill://a/%C3%A9.md", "skill://a/b.md", "skill://a/c.md"}, resources[1].Files)

	children, err := ReadDirectory(t.Context(), sources, "skill://a")
	require.NoError(t, err)
	uris := make([]string, 0, len(children))
	for _, child := range children {
		uris = append(uris, child.URI)
	}
	assert.Equal(t, []string{"skill://a/%C3%A9.md", "skill://a/SKILL.md", "skill://a/b.md", "skill://a/c.md"}, uris, "directory children sort by URI")
}

func TestFrontmatterBoundsAndWideIntegers(t *testing.T) {
	frontmatter, _, err := parseSkillFrontmatter([]byte("---\nname: skill\ndescription: d\nbig: 12345678901234567890\n---\n"))
	require.NoError(t, err)
	assert.InDelta(t, 12345678901234567890.0, frontmatter["big"], 1)

	bomb := "---\nname: skill\ndescription: d\na: &a [x, x, x, x, x, x, x, x, x, x]\n"
	previous := "a"
	for _, level := range []string{"b", "c", "d", "e", "f"} {
		bomb += level + ": &" + level + " [*" + previous + ", *" + previous + ", *" + previous + ", *" + previous + ", *" + previous + ", *" + previous + ", *" + previous + ", *" + previous + ", *" + previous + ", *" + previous + "]\n"
		previous = level
	}
	_, _, err = parseSkillFrontmatter([]byte(bomb + "---\n"))
	require.ErrorContains(t, err, "YAML nodes")
}

func TestFrontmatterRendersVerbatim(t *testing.T) {
	front := strings.Join([]string{
		"name: refunds",
		"description: Process refunds",
		"license: Apache-2.0",
		"compatibility: Requires billing access",
		"allowed-tools: billing_lookup  billing_refund",
		"metadata:",
		"  author: example-org",
		"  version: \"1.0\"",
		"when_to_use: Customer asks for money back",
		"released: 2026-01-02",
		"priority: 3",
		"ratio: 0.5",
		"enabled: true",
		"empty:",
		"tags: [a, 1]",
		"anchor: &shared {nested: value}",
		"alias: *shared",
		"1: numeric key",
	}, "\n")
	frontmatter, metadata, err := parseSkillFrontmatter([]byte("---\r\n" + strings.ReplaceAll(front, "\n", "\r\n") + "\r\n---\r\n# Refunds\r\n"))
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"name":          "refunds",
		"description":   "Process refunds",
		"license":       "Apache-2.0",
		"compatibility": "Requires billing access",
		"allowed-tools": "billing_lookup  billing_refund",
		"metadata":      map[string]any{"author": "example-org", "version": "1.0"},
		"when_to_use":   "Customer asks for money back",
		"released":      "2026-01-02",
		"priority":      int64(3),
		"ratio":         0.5,
		"enabled":       true,
		"empty":         nil,
		"tags":          []any{"a", int64(1)},
		"anchor":        map[string]any{"nested": "value"},
		"alias":         map[string]any{"nested": "value"},
		"1":             "numeric key",
	}, frontmatter)
	assert.Equal(t, Metadata{Name: "refunds", Description: "Process refunds", AllowedTools: []string{"billing_lookup", "billing_refund"}}, metadata)
}

func TestFrontmatterRejectsNonConformingSkills(t *testing.T) {
	long := strings.Repeat("a", 65)
	tests := map[string]string{
		"missing frontmatter":     "# Skill\n",
		"unterminated":            "---\nname: skill\ndescription: d\n",
		"not a mapping":           "---\n- a\n---\n",
		"empty frontmatter":       "---\n---\n",
		"missing name":            "---\ndescription: d\n---\n",
		"name not a string":       "---\nname: [skill]\ndescription: d\n---\n",
		"uppercase name":          "---\nname: Skill\ndescription: d\n---\n",
		"leading hyphen":          "---\nname: -skill\ndescription: d\n---\n",
		"trailing hyphen":         "---\nname: skill-\ndescription: d\n---\n",
		"consecutive hyphens":     "---\nname: sk--ill\ndescription: d\n---\n",
		"long name":               "---\nname: " + long + "\ndescription: d\n---\n",
		"missing description":     "---\nname: skill\n---\n",
		"blank description":       "---\nname: skill\ndescription: \" \"\n---\n",
		"long description":        "---\nname: skill\ndescription: " + strings.Repeat("d", 1025) + "\n---\n",
		"long compatibility":      "---\nname: skill\ndescription: d\ncompatibility: " + strings.Repeat("c", 501) + "\n---\n",
		"empty compatibility":     "---\nname: skill\ndescription: d\ncompatibility: \"\"\n---\n",
		"license not a string":    "---\nname: skill\ndescription: d\nlicense: [MIT]\n---\n",
		"metadata not a mapping":  "---\nname: skill\ndescription: d\nmetadata: value\n---\n",
		"metadata number value":   "---\nname: skill\ndescription: d\nmetadata:\n  version: 1.0\n---\n",
		"allowed-tools list":      "---\nname: skill\ndescription: d\nallowed-tools: [shell]\n---\n",
		"retired id":              "---\nname: skill\ndescription: d\nid: skill\n---\n",
		"retired allowed_tools":   "---\nname: skill\ndescription: d\nallowed_tools: [shell]\n---\n",
		"retired preload":         "---\nname: skill\ndescription: d\npreload: on_start\n---\n",
		"retired reload":          "---\nname: skill\ndescription: d\nreload: per_call\n---\n",
		"duplicate key":           "---\nname: skill\nname: skill\ndescription: d\n---\n",
		"merge key":               "---\nbase: &b {x: 1}\nname: skill\ndescription: d\n<<: *b\n---\n",
		"not a number":            "---\nname: skill\ndescription: d\nvalue: .nan\n---\n",
		"invalid yaml":            "---\nname: [\n---\n",
		"name mismatch directory": "---\nname: other\ndescription: d\n---\n",
	}
	for name, contents := range tests {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, root, "skill/SKILL.md", contents)
			_, err := List(t.Context(), []Source{{Root: root}})
			require.ErrorIs(t, err, ErrInvalidMetadata)
		})
	}
}

func TestDiscoveryRejectsDuplicateNamesAcrossRoots(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	writeFile(t, first, "pdf-processing/SKILL.md", pdfSkill)
	writeFile(t, second, "pdf-processing/SKILL.md", pdfSkill)
	_, err := List(t.Context(), []Source{{Root: first}, {Root: second}})
	require.ErrorIs(t, err, ErrInvalidMetadata)
}

func TestSkillLimits(t *testing.T) {
	tests := []struct {
		name    string
		files   int
		bytes   int64
		wantErr bool
	}{
		{name: "512 files", files: MaxSkillFiles},
		{name: "513 files", files: MaxSkillFiles + 1, wantErr: true},
		{name: "16 MiB", files: 2, bytes: MaxSkillBytes - int64(len(pdfSkill))},
		{name: "16 MiB plus one byte", files: 2, bytes: MaxSkillBytes - int64(len(pdfSkill)) + 1, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, root, "pdf-processing/SKILL.md", pdfSkill)
			for i := 1; i < tt.files; i++ {
				path := filepath.Join(root, "pdf-processing", "files", fmt.Sprintf("%03d.txt", i))
				writeFile(t, root, filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator))), "")
				if tt.bytes > 0 {
					require.NoError(t, os.Truncate(path, tt.bytes))
				}
			}
			resources, err := List(t.Context(), []Source{{Root: root}})
			if tt.wantErr {
				require.ErrorIs(t, err, ErrLimitExceeded, "discovery enforces the limits before any file is read")
				return
			}
			require.NoError(t, err)
			entries, err := Entries(t.Context(), []Source{{Root: root}}, []string{resources[0].URI})
			require.NoError(t, err)
			assert.Len(t, entries[0].Resources, tt.files)
		})
	}
}

func TestSkillURIs(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "pdf-processing/SKILL.md", pdfSkill)
	writeFile(t, root, "pdf-processing/with space.md", "# Spaced\n")
	sources := []Source{{Root: root}}

	content, err := Read(t.Context(), sources, "skill://pdf-processing/with%20space.md")
	require.NoError(t, err)
	assert.Equal(t, "skill://pdf-processing/with%20space.md", content.URI)

	for _, uri := range []string{
		"http://pdf-processing/SKILL.md",
		"skill:///SKILL.md",
		"skill://pdf-processing/",
		"skill://pdf-processing/./SKILL.md",
		"skill://pdf-processing/templates//x.md",
		"skill://pdf-processing/%2e%2e/SKILL.md",
		"skill://pdf-processing/a%2Fb.md",
		"skill://pdf-processing/a%5Cb.md",
		"skill://pdf-processing/SKILL.md?x=1",
		"skill://pdf-processing/SKILL.md#top",
		"skill://user@pdf-processing/SKILL.md",
		"skill://pdf-processing:80/SKILL.md",
		"skill://pdf-processing/with space.md",
		"skill://pdf-processing/%zz",
	} {
		t.Run(uri, func(t *testing.T) {
			_, err := Read(t.Context(), sources, uri)
			assert.ErrorIs(t, err, ErrInvalidURI)
		})
	}

	assert.Equal(t, "skill://pdf-processing/with%20space.md", FileURI("pdf-processing", "with space.md"))
	for _, uri := range []string{"skill://pdf-processing/SKILL.md/x", "skill://pdf-processing/with%20space.md/x"} {
		_, err := Read(t.Context(), sources, uri)
		require.ErrorIs(t, err, ErrNotFound, "a path below a file is a missing file, not an internal error")
		_, err = ReadDirectory(t.Context(), sources, uri)
		require.ErrorIs(t, err, ErrNotFound)
	}
}

func TestReadDirectory(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "pdf-processing/SKILL.md", pdfSkill)
	writeFile(t, root, "pdf-processing/templates/invoice.md", "# Invoice\n")
	writeFile(t, root, "pdf-processing/templates/regional/eu.md", "# EU\n")
	require.NoError(t, os.Mkdir(filepath.Join(root, "pdf-processing", "empty"), 0o750))
	require.NoError(t, os.Symlink(filepath.Join(root, "pdf-processing", "templates"), filepath.Join(root, "pdf-processing", "linked")))
	sources := []Source{{Root: root}}

	entries, err := ReadDirectory(t.Context(), sources, "skill://pdf-processing")
	require.NoError(t, err)
	assert.Equal(t, []DirectoryEntry{
		{URI: "skill://pdf-processing/SKILL.md", Name: "SKILL.md", MimeType: "text/markdown"},
		{URI: "skill://pdf-processing/empty", Name: "empty", MimeType: DirectoryMimeType},
		{URI: "skill://pdf-processing/templates", Name: "templates", MimeType: DirectoryMimeType},
	}, entries, "symbolic links are not children")

	entries, err = ReadDirectory(t.Context(), sources, "skill://pdf-processing/empty")
	require.NoError(t, err)
	assert.Empty(t, entries)

	for _, uri := range []string{"skill://pdf-processing/SKILL.md", "skill://pdf-processing/missing", "skill://pdf-processing/linked", "skill://other"} {
		t.Run(uri, func(t *testing.T) {
			_, err := ReadDirectory(t.Context(), sources, uri)
			require.Error(t, err)
			assert.True(t, isProtocolError(err), "%s must map to a client error, got %v", uri, err)
		})
	}

	_, err = Read(t.Context(), sources, "skill://pdf-processing/templates")
	require.ErrorIs(t, err, ErrNotFound, "resources/read of a directory is not a file read")
	_, err = Read(t.Context(), sources, "skill://pdf-processing")
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestListReturnsSkillResources(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "pdf-processing/SKILL.md", pdfSkill)
	resources, err := List(t.Context(), []Source{{Root: " "}, {Root: filepath.Join(root, "missing")}, {Root: root}})
	require.NoError(t, err)
	assert.Equal(t, []Resource{{
		URI:         "skill://pdf-processing/SKILL.md",
		Name:        "pdf-processing",
		Description: "Extract, fill, and assemble PDF documents",
		MimeType:    "text/markdown",
		Metadata:    &Metadata{Name: "pdf-processing", Description: "Extract, fill, and assemble PDF documents"},
		Files:       []string{"skill://pdf-processing/SKILL.md"},
	}}, resources)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for name, call := range map[string]func() error{
		"list": func() error {
			_, err := List(ctx, nil)
			return err
		},
		"entries": func() error {
			_, err := Entries(ctx, nil, nil)
			return err
		},
		"read": func() error {
			_, err := Read(ctx, nil, "skill://x/SKILL.md")
			return err
		},
		"directory": func() error {
			_, err := ReadDirectory(ctx, nil, "skill://x")
			return err
		},
	} {
		assert.ErrorIs(t, call(), context.Canceled, name)
	}
}

func isProtocolError(err error) bool {
	return errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalidURI)
}

func resourceFor(t *testing.T, root, skillName, rel string) SkillResource {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS(root), path.Join(skillName, rel))
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	return SkillResource{URI: FileURI(skillName, rel), Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: int64(len(data))}
}

func writeFile(t *testing.T, root, rel, contents string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(contents), 0o600))
}
