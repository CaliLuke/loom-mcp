package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type (
	// skill is one discovered skill directory.
	skill struct {
		dir         string
		metadata    Metadata
		frontmatter map[string]any
		// files are every regular file of the skill, SKILL.md first, then
		// sorted by URI.
		files []skillFileInfo
	}

	// skillFileInfo is one regular file of a skill before it is hashed.
	skillFileInfo struct {
		rel  string
		size int64
	}
)

// discover returns the skills of every source sorted by SKILL.md URI. A child
// directory without SKILL.md is not a skill. A SKILL.md that does not conform
// to the Agent Skills format, a skill above the extension limits, or a name
// served by two roots fails discovery.
func discover(sources []Source) ([]skill, error) {
	seen := make(map[string]string)
	var skills []skill
	for _, source := range sources {
		root := strings.TrimSpace(source.Root)
		if root == "" {
			continue
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			dir := filepath.Join(root, entry.Name())
			info, err := os.Lstat(filepath.Join(dir, skillFile))
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			discovered, err := loadSkill(entry.Name(), dir)
			if err != nil {
				return nil, err
			}
			if prev, ok := seen[discovered.metadata.Name]; ok {
				return nil, fmt.Errorf("%w: duplicate skill name %q in %s and %s", ErrInvalidMetadata, discovered.metadata.Name, prev, dir)
			}
			seen[discovered.metadata.Name] = dir
			skills = append(skills, discovered)
		}
	}
	sort.Slice(skills, func(i, j int) bool {
		return FileURI(skills[i].metadata.Name, skillFile) < FileURI(skills[j].metadata.Name, skillFile)
	})
	return skills, nil
}

// findSkill returns the skill named name.
func findSkill(sources []Source, name string) (skill, error) {
	skills, err := discover(sources)
	if err != nil {
		return skill{}, err
	}
	for _, candidate := range skills {
		if candidate.metadata.Name == name {
			return candidate, nil
		}
	}
	return skill{}, fmt.Errorf("%w: no skill is served at skill://%s", ErrNotFound, name)
}

// loadSkill parses and validates the SKILL.md of the skill directory dir and
// enumerates its files.
func loadSkill(dirName, dir string) (skill, error) {
	data, err := readSkillFile(dir, skillFile)
	if err != nil {
		return skill{}, err
	}
	frontmatter, metadata, err := parseSkillFrontmatter(data)
	if err != nil {
		return skill{}, fmt.Errorf("%w: %s: %w", ErrInvalidMetadata, filepath.Join(dir, skillFile), err)
	}
	if metadata.Name != dirName {
		return skill{}, fmt.Errorf("%w: %s: name %q must match the skill directory name %q", ErrInvalidMetadata, filepath.Join(dir, skillFile), metadata.Name, dirName)
	}
	files, err := skillFiles(dir, metadata.Name)
	if err != nil {
		return skill{}, err
	}
	return skill{dir: dir, metadata: metadata, frontmatter: frontmatter, files: files}, nil
}

// skillFiles returns every regular file of the skill directory dir, SKILL.md
// first and the rest sorted by URI. Symbolic links are not skill files. It
// enforces the extension's per-skill limits from file sizes, without reading
// file contents.
func skillFiles(dir, name string) ([]skillFileInfo, error) {
	var files []skillFileInfo
	var total int64
	err := filepath.WalkDir(dir, func(filePath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, filePath)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files = append(files, skillFileInfo{rel: filepath.ToSlash(rel), size: info.Size()})
		total += info.Size()
		if len(files) > MaxSkillFiles {
			return fmt.Errorf("%w: skill %q has more than %d files", ErrLimitExceeded, name, MaxSkillFiles)
		}
		if total > MaxSkillBytes {
			return fmt.Errorf("%w: skill %q has more than %d bytes", ErrLimitExceeded, name, MaxSkillBytes)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool {
		if (files[i].rel == skillFile) != (files[j].rel == skillFile) {
			return files[i].rel == skillFile
		}
		return FileURI(name, files[i].rel) < FileURI(name, files[j].rel)
	})
	return files, nil
}

// readDirectory lists the direct children of the directory rel within s,
// sorted by URI.
func readDirectory(s skill, rel string) ([]DirectoryEntry, error) {
	dir := s.dir
	if rel != "" {
		if err := rejectSymlinkPath(s.dir, rel); err != nil {
			return nil, err
		}
		dir = filepath.Join(s.dir, filepath.FromSlash(rel))
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: %s is not a directory resource", ErrNotFound, FileURI(s.metadata.Name, rel))
	}
	children, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	entries := make([]DirectoryEntry, 0, len(children))
	for _, child := range children {
		childRel := child.Name()
		if rel != "" {
			childRel = rel + "/" + child.Name()
		}
		switch {
		case child.IsDir():
			entries = append(entries, DirectoryEntry{URI: FileURI(s.metadata.Name, childRel), Name: child.Name(), MimeType: DirectoryMimeType})
		case child.Type().IsRegular():
			mime, err := fileMimeType(s.dir, childRel)
			if err != nil {
				return nil, err
			}
			entries = append(entries, DirectoryEntry{URI: FileURI(s.metadata.Name, childRel), Name: child.Name(), MimeType: mime})
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].URI < entries[j].URI
	})
	return entries, nil
}

// fileMimeType returns the media type resources/read reports for rel. It
// reads the file only when the extension does not determine the type.
func fileMimeType(root, rel string) (string, error) {
	if mime, ok := mimeTypeByExtension(rel); ok {
		return mime, nil
	}
	data, err := readSkillFile(root, rel)
	if err != nil {
		return "", err
	}
	return mimeType(rel, data), nil
}

// cloneStrings returns a copy of values, or nil when values is empty.
func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	return append([]string(nil), values...)
}

// entry builds the extension entry of s, reading and hashing every file.
func (s skill) entry() (Skill, error) {
	resources := make([]SkillResource, 0, len(s.files))
	for _, file := range s.files {
		data, err := readSkillFile(s.dir, file.rel)
		if err != nil {
			return Skill{}, err
		}
		sum := sha256.Sum256(data)
		resources = append(resources, SkillResource{
			URI:    FileURI(s.metadata.Name, file.rel),
			Digest: "sha256:" + hex.EncodeToString(sum[:]),
			Size:   int64(len(data)),
		})
	}
	return Skill{
		URI:         FileURI(s.metadata.Name, skillFile),
		Frontmatter: cloneJSONObject(s.frontmatter),
		Resources:   resources,
	}, nil
}
