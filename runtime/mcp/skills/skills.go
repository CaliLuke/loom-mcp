// Package skills serves Agent Skills directories through MCP.
//
// A skill is a child directory of a configured root that contains a SKILL.md
// file in the Agent Skills format (https://agentskills.io/specification). The
// package implements the content side of the MCP Skills extension
// (io.modelcontextprotocol/skills, SEP-2640): skill entries with verbatim
// frontmatter and a digest manifest, file reads, and directory reads.
package skills

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

type (
	// PreloadMode controls when model-facing skill tools should preload SKILL.md.
	PreloadMode string

	// ReloadMode controls when model-facing skill tools should refresh disk content.
	ReloadMode string

	// Source is one filesystem root containing skill subdirectories.
	Source struct {
		Root string
	}

	// Metadata describes the Agent Skills frontmatter fields Loom interprets.
	Metadata struct {
		// Name is the skill name. It equals the skill directory name.
		Name string `json:"name"`
		// Description is the frontmatter description.
		Description string `json:"description"`
		// AllowedTools is the space-separated allowed-tools field split into
		// tool names. It is a request from the skill author, not a grant.
		AllowedTools []string `json:"allowed_tools,omitempty"`
	}

	// Resource describes the SKILL.md resource of one skill.
	Resource struct {
		URI         string
		Name        string
		Description string
		MimeType    string
		Metadata    *Metadata
		// Files are the URIs of every file of the skill, SKILL.md first.
		Files []string
	}

	// Content is one resources/read content item.
	Content struct {
		URI      string
		MimeType string
		Text     *string
		Blob     *string
	}

	// Skill is one skill entry of the MCP Skills extension. It is the result
	// item of skills/list and the skill of skills/get.
	Skill struct {
		// URI is the resource URI of the skill's SKILL.md.
		URI string `json:"uri"`
		// Frontmatter is the SKILL.md YAML frontmatter rendered verbatim as a
		// JSON object.
		Frontmatter map[string]any `json:"frontmatter"`
		// Resources enumerates every file of the skill, SKILL.md first.
		Resources []SkillResource `json:"resources"`
	}

	// SkillResource is one file of a skill with the digest and size of its
	// raw bytes.
	SkillResource struct {
		// URI is the resource URI of the file.
		URI string `json:"uri"`
		// Digest is the SHA-256 digest of the raw bytes as sha256:<lowercase hex>.
		Digest string `json:"digest"`
		// Size is the length of the raw bytes.
		Size int64 `json:"size"`
	}

	// DirectoryEntry is one direct child of a skill directory resource.
	DirectoryEntry struct {
		// URI is the child resource URI, without a trailing slash.
		URI string
		// Name is the child file or directory name.
		Name string
		// MimeType is the file media type, or DirectoryMimeType.
		MimeType string
	}
)

const (
	// PreloadNone does not preload skill instructions.
	PreloadNone PreloadMode = "none"
	// PreloadOnStart preloads SKILL.md when the toolset is constructed.
	PreloadOnStart PreloadMode = "on_start"

	// ReloadNever reuses loaded content until the process rebuilds the toolset.
	ReloadNever ReloadMode = "never"
	// ReloadPerCall reloads skill files from disk for every load request.
	ReloadPerCall ReloadMode = "per_call"

	// FileURITemplate is the RFC 6570 template that matches every skill file URI.
	FileURITemplate = "skill://{+path}"
	// DirectoryMimeType is the media type of a directory resource.
	DirectoryMimeType = "inode/directory"
	// MaxSkillFiles is the per-skill resource limit of the MCP Skills extension.
	MaxSkillFiles = 512
	// MaxSkillBytes is the per-skill total file size limit of the MCP Skills extension.
	MaxSkillBytes = 16 << 20

	skillFile = "SKILL.md"
)

var (
	// ErrInvalidURI reports a malformed or unsupported skill resource URI.
	ErrInvalidURI = errors.New("invalid skill URI")
	// ErrNotFound reports a missing skill, skill file, or skill directory.
	ErrNotFound = errors.New("skill resource not found")
	// ErrInvalidMetadata reports a SKILL.md that does not conform to the
	// Agent Skills format.
	ErrInvalidMetadata = errors.New("invalid skill metadata")
	// ErrLimitExceeded reports a skill larger than MaxSkillFiles or MaxSkillBytes.
	ErrLimitExceeded = errors.New("skill exceeds MCP Skills extension limits")
)

// List scans sources and returns the SKILL.md resource of every skill, sorted
// by URI. Discovery enforces the Agent Skills format and the per-skill limits
// without reading file contents.
func List(ctx context.Context, sources []Source) ([]Resource, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	skills, err := discover(sources)
	if err != nil {
		return nil, err
	}
	resources := make([]Resource, 0, len(skills))
	for _, s := range skills {
		metadata := s.metadata
		metadata.AllowedTools = cloneStrings(s.metadata.AllowedTools)
		files := make([]string, 0, len(s.files))
		for _, file := range s.files {
			files = append(files, FileURI(s.metadata.Name, file.rel))
		}
		resources = append(resources, Resource{
			URI:         FileURI(s.metadata.Name, skillFile),
			Name:        s.metadata.Name,
			Description: s.metadata.Description,
			MimeType:    mimeMarkdown,
			Metadata:    &metadata,
			Files:       files,
		})
	}
	return resources, nil
}

// Entries returns the extension entries of the skills whose SKILL.md URIs are
// uris, in the order of uris. Only these skills' files are read and hashed. A
// URI that no longer names a skill is skipped.
func Entries(ctx context.Context, sources []Source, uris []string) ([]Skill, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	skills, err := discover(sources)
	if err != nil {
		return nil, err
	}
	byURI := make(map[string]skill, len(skills))
	for _, s := range skills {
		byURI[FileURI(s.metadata.Name, skillFile)] = s
	}
	entries := make([]Skill, 0, len(uris))
	for _, uri := range uris {
		s, ok := byURI[uri]
		if !ok {
			continue
		}
		entry, err := s.entry()
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// FileURI returns the canonical URI of the file or directory rel, a
// slash-separated path, within the skill name. An empty rel is the skill root
// directory. Each path segment is percent-encoded.
func FileURI(name, rel string) string {
	if rel == "" {
		return "skill://" + name
	}
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return "skill://" + name + "/" + strings.Join(parts, "/")
}

// Read reads one skill file.
func Read(ctx context.Context, sources []Source, rawURI string) (*Content, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name, rel, err := parseURI(rawURI)
	if err != nil {
		return nil, err
	}
	if rel == "" {
		return nil, fmt.Errorf("%w: %s is a directory", ErrNotFound, rawURI)
	}
	selected, err := findSkill(sources, name)
	if err != nil {
		return nil, err
	}
	data, err := readSkillFile(selected.dir, rel)
	if err != nil {
		return nil, err
	}
	content := &Content{URI: FileURI(selected.metadata.Name, rel), MimeType: mimeType(rel, data)}
	if utf8.Valid(data) {
		text := string(data)
		content.Text = &text
	} else {
		blob := base64.StdEncoding.EncodeToString(data)
		content.Blob = &blob
	}
	return content, nil
}

// ReadDirectory returns the direct children of the skill directory resource
// at rawURI, sorted by URI. The skill root is skill://<name>; subdirectories
// are skill://<name>/<path>. Directory URIs have no trailing slash.
func ReadDirectory(ctx context.Context, sources []Source, rawURI string) ([]DirectoryEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name, rel, err := parseURI(rawURI)
	if err != nil {
		return nil, err
	}
	selected, err := findSkill(sources, name)
	if err != nil {
		return nil, err
	}
	return readDirectory(selected, rel)
}
