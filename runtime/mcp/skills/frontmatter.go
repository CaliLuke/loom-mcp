package skills

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const (
	maxNameLength          = 64
	maxDescriptionLength   = 1024
	maxCompatibilityLength = 500
	// maxFrontmatterNodes bounds YAML alias expansion.
	maxFrontmatterNodes = 10000
)

// retiredFields are Loom's former SKILL.md fields. They are rejected rather
// than ignored so an authored intent is never discarded silently.
var retiredFields = map[string]string{
	"id":            "the skill name is the directory name and the name field",
	"allowed_tools": "use the space-separated allowed-tools field",
	"preload":       "configure SkillPreload on the FromSkills toolset",
	"reload":        "configure SkillReload on the FromSkills toolset",
}

// parseSkillFrontmatter parses the YAML frontmatter of a SKILL.md, renders it
// verbatim as a JSON object, and validates it against the Agent Skills format.
func parseSkillFrontmatter(data []byte) (map[string]any, Metadata, error) {
	front, ok := splitFrontmatter(data)
	if !ok {
		return nil, Metadata{}, errors.New("SKILL.md must begin with YAML frontmatter delimited by --- lines")
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(front, &doc); err != nil {
		return nil, Metadata{}, fmt.Errorf("parse frontmatter: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, Metadata{}, errors.New("frontmatter must be a YAML mapping")
	}
	budget := maxFrontmatterNodes
	value, err := jsonValue(doc.Content[0], &budget)
	if err != nil {
		return nil, Metadata{}, err
	}
	frontmatter, ok := value.(map[string]any)
	if !ok {
		return nil, Metadata{}, errors.New("frontmatter must be a YAML mapping")
	}
	metadata, err := validateFrontmatter(frontmatter)
	if err != nil {
		return nil, Metadata{}, err
	}
	return frontmatter, metadata, nil
}

// splitFrontmatter returns the YAML between an opening --- line at the start
// of data and the next --- line.
func splitFrontmatter(data []byte) ([]byte, bool) {
	rest, ok := cutDelimiterLine(data)
	if !ok {
		return nil, false
	}
	offset := 0
	for {
		line := rest[offset:]
		if isDelimiterLine(line) {
			return rest[:offset], true
		}
		next := bytes.IndexByte(line, '\n')
		if next < 0 {
			return nil, false
		}
		offset += next + 1
	}
}

// cutDelimiterLine reports whether data starts with a --- line and returns
// the bytes after it.
func cutDelimiterLine(data []byte) ([]byte, bool) {
	for _, delimiter := range []string{"---\n", "---\r\n"} {
		if rest, ok := bytes.CutPrefix(data, []byte(delimiter)); ok {
			return rest, true
		}
	}
	return nil, false
}

// isDelimiterLine reports whether data starts with a --- line, including a
// final --- without a line ending.
func isDelimiterLine(data []byte) bool {
	if _, ok := cutDelimiterLine(data); ok {
		return true
	}
	return string(data) == "---"
}

// validateFrontmatter checks the Agent Skills field constraints and returns
// the fields Loom interprets.
func validateFrontmatter(frontmatter map[string]any) (Metadata, error) {
	for field, guidance := range retiredFields {
		if _, ok := frontmatter[field]; ok {
			return Metadata{}, fmt.Errorf("field %q is not part of the Agent Skills format; %s", field, guidance)
		}
	}
	name, err := requiredString(frontmatter, "name")
	if err != nil {
		return Metadata{}, err
	}
	if err := validateName(name); err != nil {
		return Metadata{}, err
	}
	description, err := requiredString(frontmatter, "description")
	if err != nil {
		return Metadata{}, err
	}
	if strings.TrimSpace(description) == "" || utf8.RuneCountInString(description) > maxDescriptionLength {
		return Metadata{}, fmt.Errorf("description must be 1-%d characters", maxDescriptionLength)
	}
	if err := validateOptionalFields(frontmatter); err != nil {
		return Metadata{}, err
	}
	metadata := Metadata{Name: name, Description: description}
	if value, ok := frontmatter["allowed-tools"]; ok {
		tools, isString := value.(string)
		if !isString {
			return Metadata{}, errors.New("allowed-tools must be a space-separated string")
		}
		metadata.AllowedTools = strings.Fields(tools)
	}
	return metadata, nil
}

// validateOptionalFields checks the optional license, compatibility, and
// metadata fields.
func validateOptionalFields(frontmatter map[string]any) error {
	if value, ok := frontmatter["compatibility"]; ok {
		compatibility, isString := value.(string)
		if !isString || compatibility == "" || utf8.RuneCountInString(compatibility) > maxCompatibilityLength {
			return fmt.Errorf("compatibility must be a string of 1-%d characters", maxCompatibilityLength)
		}
	}
	if value, ok := frontmatter["license"]; ok {
		if _, isString := value.(string); !isString {
			return errors.New("license must be a string")
		}
	}
	value, ok := frontmatter["metadata"]
	if !ok {
		return nil
	}
	object, isObject := value.(map[string]any)
	if !isObject {
		return errors.New("metadata must be a mapping from string keys to string values")
	}
	for key, item := range object {
		if _, isString := item.(string); !isString {
			return fmt.Errorf("metadata %q must be a string value", key)
		}
	}
	return nil
}

// requiredString returns the string field named field.
func requiredString(frontmatter map[string]any, field string) (string, error) {
	value, ok := frontmatter[field]
	if !ok {
		return "", fmt.Errorf("%s is required", field)
	}
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string", field)
	}
	return text, nil
}

// validateName enforces the Agent Skills name rules: 1-64 lowercase ASCII
// letters, digits, and hyphens, with no leading, trailing, or doubled hyphen.
func validateName(name string) error {
	if name == "" || len(name) > maxNameLength {
		return fmt.Errorf("name %q must be 1-%d characters", name, maxNameLength)
	}
	if strings.HasPrefix(name, "-") || strings.HasSuffix(name, "-") || strings.Contains(name, "--") {
		return fmt.Errorf("name %q must not start or end with a hyphen or contain consecutive hyphens", name)
	}
	for _, c := range name {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' {
			continue
		}
		return fmt.Errorf("name %q may contain only lowercase letters, digits, and hyphens", name)
	}
	return nil
}

// jsonValue renders a YAML node as the JSON value a YAML-to-JSON conversion
// yields. Timestamps, binary, and custom-tagged scalars keep their source text.
// budget bounds the number of nodes visited, including alias expansions.
func jsonValue(node *yaml.Node, budget *int) (any, error) {
	*budget--
	if *budget < 0 {
		return nil, fmt.Errorf("frontmatter expands to more than %d YAML nodes", maxFrontmatterNodes)
	}
	switch node.Kind {
	case yaml.AliasNode:
		return jsonValue(node.Alias, budget)
	case yaml.SequenceNode:
		items := make([]any, 0, len(node.Content))
		for _, child := range node.Content {
			item, err := jsonValue(child, budget)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		return items, nil
	case yaml.MappingNode:
		return jsonObject(node, budget)
	case yaml.ScalarNode:
		return jsonScalar(node)
	case yaml.DocumentNode:
		return nil, fmt.Errorf("line %d: nested YAML documents are not supported", node.Line)
	default:
		return nil, fmt.Errorf("line %d: unsupported YAML node", node.Line)
	}
}

// jsonObject renders a YAML mapping with scalar keys as a JSON object.
func jsonObject(node *yaml.Node, budget *int) (map[string]any, error) {
	object := make(map[string]any, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i]
		if key.Kind != yaml.ScalarNode || key.ShortTag() == "!!merge" {
			return nil, fmt.Errorf("line %d: frontmatter keys must be plain scalars", key.Line)
		}
		if _, duplicate := object[key.Value]; duplicate {
			return nil, fmt.Errorf("line %d: duplicate frontmatter key %q", key.Line, key.Value)
		}
		value, err := jsonValue(node.Content[i+1], budget)
		if err != nil {
			return nil, err
		}
		object[key.Value] = value
	}
	return object, nil
}

// jsonScalar renders one YAML scalar.
func jsonScalar(node *yaml.Node) (any, error) {
	switch node.ShortTag() {
	case "!!null":
		return nil, nil
	case "!!bool":
		var value bool
		if err := node.Decode(&value); err != nil {
			return nil, fmt.Errorf("line %d: %w", node.Line, err)
		}
		return value, nil
	case "!!int":
		var value int64
		if err := node.Decode(&value); err == nil {
			return value, nil
		}
		// Integers outside the int64 range stay JSON numbers.
		var wide float64
		if err := node.Decode(&wide); err != nil {
			return nil, fmt.Errorf("line %d: %w", node.Line, err)
		}
		return wide, nil
	case "!!float":
		var value float64
		if err := node.Decode(&value); err != nil {
			return nil, fmt.Errorf("line %d: %w", node.Line, err)
		}
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, fmt.Errorf("line %d: %q has no JSON representation", node.Line, node.Value)
		}
		return value, nil
	default:
		return node.Value, nil
	}
}

// cloneJSONObject deep-copies a JSON object built by jsonValue.
func cloneJSONObject(object map[string]any) map[string]any {
	out := make(map[string]any, len(object))
	for key, value := range object {
		out[key] = cloneJSONValue(value)
	}
	return out
}

// cloneJSONValue deep-copies one JSON value built by jsonValue.
func cloneJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneJSONObject(typed)
	case []any:
		items := make([]any, len(typed))
		for i, item := range typed {
			items[i] = cloneJSONValue(item)
		}
		return items
	default:
		return value
	}
}
