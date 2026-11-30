package skills

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	mimeJSON     = "application/json"
	mimeMarkdown = "text/markdown"
	mimeText     = "text/plain; charset=utf-8"
)

// extensionMimeTypes maps lowercase file extensions to media types.
var extensionMimeTypes = map[string]string{
	".md":       mimeMarkdown,
	".markdown": mimeMarkdown,
	".txt":      mimeText,
	".json":     mimeJSON,
	".yaml":     "application/yaml",
	".yml":      "application/yaml",
	".csv":      "text/csv; charset=utf-8",
	".html":     "text/html; charset=utf-8",
	".htm":      "text/html; charset=utf-8",
	".css":      "text/css; charset=utf-8",
	".js":       "text/javascript; charset=utf-8",
	".mjs":      "text/javascript; charset=utf-8",
	".svg":      "image/svg+xml",
	".png":      "image/png",
	".jpg":      "image/jpeg",
	".jpeg":     "image/jpeg",
	".gif":      "image/gif",
	".webp":     "image/webp",
	".pdf":      "application/pdf",
	".zip":      "application/zip",
	".gz":       "application/gzip",
	".gzip":     "application/gzip",
	".toml":     "application/toml",
}

// parseURI splits a canonical skill:// URI into the skill name and the
// slash-separated path within the skill. The path is empty for the skill
// root directory. Non-canonical spellings (trailing slashes, dot segments,
// queries, fragments, or alternative escapes) are rejected so that every
// resource has exactly one URI.
func parseURI(rawURI string) (string, string, error) {
	u, err := url.Parse(rawURI)
	if err != nil {
		return "", "", fmt.Errorf("%w: %s", ErrInvalidURI, rawURI)
	}
	if u.Scheme != "skill" || u.Host == "" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return "", "", fmt.Errorf("%w: %s", ErrInvalidURI, rawURI)
	}
	escaped := u.EscapedPath()
	if escaped == "" {
		return u.Host, "", nil
	}
	parts := strings.Split(strings.TrimPrefix(escaped, "/"), "/")
	for i, part := range parts {
		unescaped, err := url.PathUnescape(part)
		if err != nil || unescaped == "" || unescaped == "." || unescaped == ".." || strings.ContainsAny(unescaped, "/\\") {
			return "", "", fmt.Errorf("%w: unsafe path in %s", ErrInvalidURI, rawURI)
		}
		parts[i] = unescaped
	}
	rel := strings.Join(parts, "/")
	if FileURI(u.Host, rel) != rawURI {
		return "", "", fmt.Errorf("%w: %s is not a canonical skill URI", ErrInvalidURI, rawURI)
	}
	return u.Host, rel, nil
}

// readSkillFile reads the regular file rel inside root without following
// symbolic links.
func readSkillFile(root, rel string) ([]byte, error) {
	if rel == "" || path.IsAbs(rel) || !fs.ValidPath(rel) {
		return nil, fmt.Errorf("%w: unsafe path", ErrInvalidURI)
	}
	if err := rejectSymlinkPath(root, rel); err != nil {
		return nil, err
	}
	info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s is not a file", ErrNotFound, rel)
	}
	data, err := fs.ReadFile(os.DirFS(root), rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, rel)
		}
		return nil, err
	}
	return data, nil
}

// rejectSymlinkPath fails when any component of rel inside root is missing,
// is a symbolic link, or is a parent component that is not a directory.
func rejectSymlinkPath(root, rel string) error {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	current := rootAbs
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("%w: %s", ErrNotFound, rel)
			}
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: unsafe symlink", ErrInvalidURI)
		}
		if i < len(parts)-1 && !info.IsDir() {
			return fmt.Errorf("%w: %s", ErrNotFound, rel)
		}
	}
	return nil
}

// mimeType returns the media type of a skill file from its extension, falling
// back to text or binary detection.
func mimeType(rel string, data []byte) string {
	if mime, ok := mimeTypeByExtension(rel); ok {
		return mime
	}
	if utf8.Valid(data) {
		return mimeText
	}
	return "application/octet-stream"
}

// mimeTypeByExtension returns the media type implied by the extension of rel.
func mimeTypeByExtension(rel string) (string, bool) {
	mime, ok := extensionMimeTypes[strings.ToLower(filepath.Ext(rel))]
	return mime, ok
}
