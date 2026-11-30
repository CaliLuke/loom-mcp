package sdkbridge

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"sort"
	"strings"

	mcpskills "github.com/CaliLuke/loom-mcp/v2/runtime/mcp/skills"
	loom "github.com/CaliLuke/loom/pkg"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type (
	// SkillsConfig serves design-declared skill directories through the MCP
	// Skills extension (io.modelcontextprotocol/skills, SEP-2640).
	SkillsConfig struct {
		// Sources are the skill roots the server serves.
		Sources []mcpskills.Source
		// Policy is the resource access policy. A skill is served only when
		// the policy allows its SKILL.md and every file of the skill; a
		// partially denied skill is not served at all.
		Policy ResourcePolicy
		// Handler serves resources/read for skill files through the
		// generated resource dispatch.
		Handler mcpsdk.ResourceHandler
		// Log receives the causes of internal errors. It may be nil.
		Log func(context.Context, string, any)
	}

	// ListSkillsParams are the skills/list request parameters.
	ListSkillsParams struct {
		mcpsdk.ParamsBase
		// Cursor is the opaque nextCursor of the previous page.
		Cursor string `json:"cursor,omitempty"`
	}

	// ListSkillsResult is the skills/list result.
	ListSkillsResult struct {
		mcpsdk.ResultBase
		mcpsdk.Cacheable
		// ResultType is always "complete".
		ResultType string `json:"resultType"` //nolint:tagliatelle // SEP-2640 wire name.
		// Skills are the entries of this page.
		Skills []mcpskills.Skill `json:"skills"`
		// NextCursor retrieves the next page when set.
		NextCursor string `json:"nextCursor,omitempty"` //nolint:tagliatelle // SEP-2640 wire name.
	}

	// GetSkillParams are the skills/get request parameters.
	GetSkillParams struct {
		mcpsdk.ParamsBase
		// URI is the resource URI of the skill's SKILL.md.
		URI string `json:"uri"`
	}

	// GetSkillResult is the skills/get result.
	GetSkillResult struct {
		mcpsdk.ResultBase
		mcpsdk.Cacheable
		// ResultType is always "complete".
		ResultType string `json:"resultType"` //nolint:tagliatelle // SEP-2640 wire name.
		// Skill is the requested skill entry.
		Skill mcpskills.Skill `json:"skill"`
	}

	// ReadResourceDirectoryParams are the resources/directory/read request parameters.
	ReadResourceDirectoryParams struct {
		mcpsdk.ParamsBase
		// URI is the directory resource URI.
		URI string `json:"uri"`
		// Cursor is the opaque nextCursor of the previous page.
		Cursor string `json:"cursor,omitempty"`
	}

	// ReadResourceDirectoryResult is the resources/directory/read result.
	ReadResourceDirectoryResult struct {
		mcpsdk.ResultBase
		mcpsdk.Cacheable
		// ResultType is always "complete".
		ResultType string `json:"resultType"` //nolint:tagliatelle // SEP-2640 wire name.
		// Resources are the direct children of the directory on this page.
		Resources []*mcpsdk.Resource `json:"resources"`
		// NextCursor retrieves the next page when set.
		NextCursor string `json:"nextCursor,omitempty"` //nolint:tagliatelle // SEP-2640 wire name.
	}

	// skillsExtension serves the extension methods for one server.
	skillsExtension struct {
		config   SkillsConfig
		pageSize int
	}
)

const (
	// SkillsExtensionID identifies the MCP Skills extension in server capabilities.
	SkillsExtensionID = "io.modelcontextprotocol/skills"
	// MethodListSkills lists the skills a server serves.
	MethodListSkills = "skills/list"
	// MethodGetSkill returns one skill entry.
	MethodGetSkill = "skills/get"
	// MethodReadResourceDirectory lists the direct children of a directory resource.
	MethodReadResourceDirectory = "resources/directory/read"

	resultTypeComplete = "complete"
	// skillsCacheScope is private because resource policies can narrow a
	// response per request.
	skillsCacheScope = "private"
	// cursorPrefix versions the opaque pagination cursor.
	cursorPrefix = "skills-cursor-v1:"
)

// skillsCapabilities returns caps with the Skills extension declared,
// without modifying caps.
func skillsCapabilities(caps *mcpsdk.ServerCapabilities) *mcpsdk.ServerCapabilities {
	declared := &mcpsdk.ServerCapabilities{}
	if caps != nil {
		copied := *caps
		copied.Extensions = maps.Clone(caps.Extensions)
		declared = &copied
	}
	declared.AddExtension(SkillsExtensionID, map[string]any{"directoryRead": true})
	if declared.Resources == nil {
		declared.Resources = &mcpsdk.ResourceCapabilities{ListChanged: true}
	}
	return declared
}

// addSkillsExtension registers skill resources and the Skills extension
// methods on server. Each SKILL.md is a listed resource; every skill file is
// readable through the skill:// resource template.
func addSkillsExtension(server *mcpsdk.Server, config *SkillsConfig, pageSize int) error {
	if config == nil {
		return nil
	}
	if config.Handler == nil {
		return errors.New("MCP Skills extension requires a resource handler")
	}
	resources, err := mcpskills.List(context.Background(), config.Sources)
	if err != nil {
		return fmt.Errorf("load MCP skill resources: %w", err)
	}
	for _, resource := range resources {
		server.AddResource(&mcpsdk.Resource{
			URI:         resource.URI,
			Name:        resource.Name,
			Description: resource.Description,
			MIMEType:    resource.MimeType,
		}, config.Handler)
	}
	server.AddResourceTemplate(&mcpsdk.ResourceTemplate{
		URITemplate: mcpskills.FileURITemplate,
		Name:        "skill-files",
		Description: "Files of the agent skills listed by skills/list.",
	}, config.Handler)
	if pageSize <= 0 {
		pageSize = mcpsdk.DefaultPageSize
	}
	extension := &skillsExtension{config: *config, pageSize: pageSize}
	if err := mcpsdk.AddReceivingCustomMethod(server, MethodListSkills, extension.listSkills); err != nil {
		return fmt.Errorf("register %s: %w", MethodListSkills, err)
	}
	if err := mcpsdk.AddReceivingCustomMethod(server, MethodGetSkill, extension.getSkill); err != nil {
		return fmt.Errorf("register %s: %w", MethodGetSkill, err)
	}
	if err := mcpsdk.AddReceivingCustomMethod(server, MethodReadResourceDirectory, extension.readDirectory); err != nil {
		return fmt.Errorf("register %s: %w", MethodReadResourceDirectory, err)
	}
	return nil
}

// visibleSkills returns the skills the policy serves for this request, keyed
// by skill name. A skill is visible only when the policy allows its SKILL.md
// and every one of its files.
func visibleSkills(ctx context.Context, policy ResourcePolicy, resources []mcpskills.Resource) map[string]mcpskills.Resource {
	uris := make([]string, 0, len(resources))
	for _, resource := range resources {
		uris = append(uris, resource.URI)
	}
	names := skillPolicyNames(uris)
	visible := make(map[string]mcpskills.Resource, len(resources))
	for _, resource := range resources {
		if skillAllowed(ctx, policy, resource, names) {
			visible[resource.Name] = resource
		}
	}
	return visible
}

// skillAllowed reports whether the policy allows the SKILL.md and every file
// of resource.
func skillAllowed(ctx context.Context, policy ResourcePolicy, resource mcpskills.Resource, names map[string]string) bool {
	if policy.Authorize(ctx, resource.URI, names) != nil {
		return false
	}
	for _, file := range resource.Files {
		if policy.Authorize(ctx, file, names) != nil {
			return false
		}
	}
	return true
}

// skillPolicyNames maps the name of each skill, given by the URI of its
// SKILL.md, to its skill://<name>/ policy prefix.
func skillPolicyNames(skillURIs []string) map[string]string {
	names := make(map[string]string, len(skillURIs))
	for _, uri := range skillURIs {
		prefix := strings.TrimSuffix(uri, "SKILL.md")
		names[strings.TrimSuffix(strings.TrimPrefix(prefix, "skill://"), "/")] = prefix
	}
	return names
}

// skillNameOf returns the skill name addressed by a skill:// URI, or "".
func skillNameOf(uri string) string {
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Scheme != "skill" {
		return ""
	}
	return parsed.Host
}

// logSkillError reports the cause of an internal skill error to log, which
// may be nil.
func logSkillError(log func(context.Context, string, any), ctx context.Context, method, uri string, err error) {
	if log == nil {
		return
	}
	details := map[string]any{"method": method, "error": err.Error()}
	if uri != "" {
		details["uri"] = uri
	}
	log(ctx, "error", details)
}

// encodeCursor returns the opaque cursor that resumes after key.
func encodeCursor(key string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(cursorPrefix + key))
}

// decodeCursor returns the key a cursor resumes after.
func decodeCursor(cursor string) (string, error) {
	if cursor == "" {
		return "", nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	key, ok := strings.CutPrefix(string(decoded), cursorPrefix)
	if err != nil || !ok || key == "" {
		return "", loom.PermanentError("invalid_params", "Invalid cursor.")
	}
	return key, nil
}

// page sorts items by key and returns those after the cursor key, at most
// size of them, and the cursor of the next page.
func page[T any](items []T, key func(T) string, cursor string, size int) ([]T, string, error) {
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	sorted := slices.Clone(items)
	sort.SliceStable(sorted, func(i, j int) bool {
		return key(sorted[i]) < key(sorted[j])
	})
	start := 0
	if after != "" {
		start = sort.Search(len(sorted), func(i int) bool {
			return key(sorted[i]) > after
		})
	}
	end := min(start+size, len(sorted))
	next := ""
	if end < len(sorted) {
		next = encodeCursor(key(sorted[end-1]))
	}
	return sorted[start:end], next, nil
}

// identity returns its argument; it keys pages of URIs.
func identity(value string) string {
	return value
}

// directoryEntryURI keys pages of directory entries.
func directoryEntryURI(entry mcpskills.DirectoryEntry) string {
	return entry.URI
}

func (e *skillsExtension) listSkills(ctx context.Context, _ *mcpsdk.ServerSession, params *ListSkillsParams) (*ListSkillsResult, error) {
	cursor := ""
	if params != nil {
		cursor = params.Cursor
	}
	visible, err := e.visible(ctx)
	if err != nil {
		return nil, e.internalError(ctx, MethodListSkills, err)
	}
	uris := make([]string, 0, len(visible))
	for _, resource := range visible {
		uris = append(uris, resource.URI)
	}
	pageURIs, next, err := page(uris, identity, cursor, e.pageSize)
	if err != nil {
		return nil, err
	}
	skills, err := mcpskills.Entries(ctx, e.config.Sources, pageURIs)
	if err != nil {
		return nil, e.internalError(ctx, MethodListSkills, err)
	}
	return &ListSkillsResult{
		Cacheable:  mcpsdk.Cacheable{CacheScope: skillsCacheScope},
		ResultType: resultTypeComplete,
		Skills:     skills,
		NextCursor: next,
	}, nil
}

func (e *skillsExtension) getSkill(ctx context.Context, _ *mcpsdk.ServerSession, params *GetSkillParams) (*GetSkillResult, error) {
	if params == nil || params.URI == "" {
		return nil, loom.PermanentError("invalid_params", "Missing skill URI.")
	}
	notServed := loom.PermanentError("invalid_params", "No skill is served at %s", params.URI)
	visible, err := e.visible(ctx)
	if err != nil {
		return nil, e.internalError(ctx, MethodGetSkill, err)
	}
	resource, ok := visible[skillNameOf(params.URI)]
	if !ok || resource.URI != params.URI {
		return nil, notServed
	}
	entries, err := mcpskills.Entries(ctx, e.config.Sources, []string{params.URI})
	if err != nil {
		return nil, e.internalError(ctx, MethodGetSkill, err)
	}
	if len(entries) == 0 {
		return nil, notServed
	}
	return &GetSkillResult{
		Cacheable:  mcpsdk.Cacheable{CacheScope: skillsCacheScope},
		ResultType: resultTypeComplete,
		Skill:      entries[0],
	}, nil
}

func (e *skillsExtension) readDirectory(ctx context.Context, _ *mcpsdk.ServerSession, params *ReadResourceDirectoryParams) (*ReadResourceDirectoryResult, error) {
	if params == nil || params.URI == "" {
		return nil, loom.PermanentError("invalid_params", "Missing directory URI.")
	}
	notDirectory := loom.PermanentError("invalid_params", "%s is not a directory resource", params.URI)
	visible, err := e.visible(ctx)
	if err != nil {
		return nil, e.internalError(ctx, MethodReadResourceDirectory, err)
	}
	if _, ok := visible[skillNameOf(params.URI)]; !ok {
		return nil, notDirectory
	}
	children, err := mcpskills.ReadDirectory(ctx, e.config.Sources, params.URI)
	if err != nil {
		if errors.Is(err, mcpskills.ErrNotFound) || errors.Is(err, mcpskills.ErrInvalidURI) {
			return nil, notDirectory
		}
		return nil, e.internalError(ctx, MethodReadResourceDirectory, err)
	}
	// Every file of a visible skill is allowed, so the children need no
	// further policy check. A directory is checked only through its files.
	entries, next, err := page(children, directoryEntryURI, params.Cursor, e.pageSize)
	if err != nil {
		return nil, err
	}
	resources := make([]*mcpsdk.Resource, 0, len(entries))
	for _, entry := range entries {
		resources = append(resources, &mcpsdk.Resource{URI: entry.URI, Name: entry.Name, MIMEType: entry.MimeType})
	}
	return &ReadResourceDirectoryResult{
		Cacheable:  mcpsdk.Cacheable{CacheScope: skillsCacheScope},
		ResultType: resultTypeComplete,
		Resources:  resources,
		NextCursor: next,
	}, nil
}

// visible discovers the skills and returns those the policy serves for this request.
func (e *skillsExtension) visible(ctx context.Context) (map[string]mcpskills.Resource, error) {
	resources, err := mcpskills.List(ctx, e.config.Sources)
	if err != nil {
		return nil, err
	}
	return visibleSkills(ctx, e.config.Policy, resources), nil
}

// internalError logs the cause of an internal failure and returns the
// client-safe internal error.
func (e *skillsExtension) internalError(ctx context.Context, method string, err error) error {
	logSkillError(e.config.Log, ctx, method, "", err)
	return loom.PermanentError("internal_error", "Unable to serve skills.")
}
