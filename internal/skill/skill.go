package skill

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// Meta represents metadata parsed from SKILL.md. The JSON form (used by the
// web UI's scan results) uses snake_case keys.
type Meta struct {
	Name          string            `yaml:"name" json:"name"`
	Description   string            `yaml:"description" json:"description"`
	Version       string            `yaml:"version" json:"version,omitempty"`
	Author        string            `yaml:"author" json:"author,omitempty"`
	Dependencies  []string          `yaml:"dependencies" json:"dependencies,omitempty"`
	Tags          []string          `yaml:"tags" json:"tags,omitempty"`
	License       string            `yaml:"license" json:"license,omitempty"`
	Compatibility string            `yaml:"compatibility" json:"compatibility,omitempty"`
	Metadata      map[string]string `yaml:"metadata" json:"metadata,omitempty"`
	AllowedTools  []string          `yaml:"allowed-tools" json:"allowed_tools,omitempty"`
}

// UnmarshalYAML accepts the forms agents accept: list fields may be written
// as one string ("allowed-tools: Read Bash(git:*)", as in the Agent Skills
// specification) and nested metadata values are kept as JSON text. A strict
// decode would reject the whole frontmatter, name and description included.
func (m *Meta) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			v := n.Content[i+1]
			switch n.Content[i].Value {
			case "allowed-tools":
				splitScalar(v, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
			case "tags", "dependencies":
				splitScalar(v, func(r rune) bool { return r == ',' })
			case "metadata":
				flattenValues(v)
			}
		}
	}
	type plain Meta // drops this method, so Decode does not recurse
	return n.Decode((*plain)(m))
}

// splitScalar turns a string node into a list, splitting at separators that
// are outside parentheses: "Bash(git add:*)" is one tool.
func splitScalar(n *yaml.Node, isSep func(rune) bool) {
	if n.Kind != yaml.ScalarNode || n.Tag == "!!null" {
		return
	}
	depth := 0
	items := strings.FieldsFunc(n.Value, func(r rune) bool {
		switch r {
		case '(':
			depth++
		case ')':
			depth = max(depth-1, 0)
		}
		return depth == 0 && isSep(r)
	})
	list := yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Line: n.Line, Column: n.Column}
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			list.Content = append(list.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: item, Line: n.Line, Column: n.Column})
		}
	}
	*n = list
}

// flattenValues replaces the nested values of a mapping with JSON strings.
func flattenValues(n *yaml.Node) {
	if n.Kind != yaml.MappingNode {
		return
	}
	for i := 1; i < len(n.Content); i += 2 {
		v := n.Content[i]
		if v.Kind != yaml.MappingNode && v.Kind != yaml.SequenceNode {
			continue
		}
		var value any
		if v.Decode(&value) != nil {
			continue // reported by the caller's decode
		}
		if text, err := json.Marshal(value); err == nil {
			*v = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: string(text), Line: v.Line, Column: v.Column}
		}
	}
}

// ParseSkillMD parses a SKILL.md file and extracts frontmatter metadata.
// Uses Lstat pre-check for symlinks, then open-then-fstat for size validation.
func ParseSkillMD(skillPath string) (*Meta, error) {
	skillMDPath := filepath.Join(skillPath, "SKILL.md")

	// Pre-check for symlinks (Lstat does not follow symlinks)
	linfo, err := os.Lstat(skillMDPath)
	if err != nil {
		return nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing to read non-regular file: %s", skillMDPath)
	}

	file, err := os.Open(skillMDPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	fi, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing to read non-regular file: %s", skillMDPath)
	}
	if fi.Size() > maxSkillFileSize {
		return nil, fmt.Errorf("skill file too large: %d bytes (max %d)", fi.Size(), maxSkillFileSize)
	}

	fm, err := scanFrontmatter(file, int(maxSkillFileSize))
	if err != nil {
		return nil, err
	}
	if err := fm.err(); err != nil {
		return nil, err
	}
	if len(fm.lines) == 0 {
		// No (or empty) frontmatter found, try to extract info from file content
		return parseFromContent(skillMDPath)
	}

	return fm.meta()
}

// maxFrontmatterLines bounds the frontmatter read from SKILL.md, so an
// unclosed "---" cannot make the parser consume the whole file.
const maxFrontmatterLines = 500

// frontmatter is the YAML block at the top of a SKILL.md file.
type frontmatter struct {
	lines    []string // YAML lines, without the BOM and CR line endings
	openLine int      // 1-based line number of the opening "---" (0: none)
	closed   bool     // the closing "---" was found
	tooLong  bool     // more than maxFrontmatterLines lines without a closing "---"
}

// scanFrontmatter reads the frontmatter from the start of r. The opening
// "---" must be on line 1 or 2. A UTF-8 byte-order mark and CRLF line
// endings are accepted. maxLine bounds the length of one line.
func scanFrontmatter(r io.Reader, maxLine int) (frontmatter, error) {
	var fm frontmatter
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), max(maxLine, 64*1024))
	lineCount := 0
	for sc.Scan() {
		line := sc.Text()
		lineCount++
		if lineCount == 1 {
			line = strings.TrimPrefix(line, "\ufeff") // UTF-8 byte-order mark
		}
		line = strings.TrimSuffix(line, "\r") // CRLF line endings

		if strings.TrimSpace(line) == "---" {
			if fm.openLine == 0 && lineCount <= 2 {
				fm.openLine = lineCount
				continue
			} else if fm.openLine > 0 {
				fm.closed = true
				return fm, nil
			}
		}
		if fm.openLine > 0 {
			fm.lines = append(fm.lines, line)
			if len(fm.lines) > maxFrontmatterLines {
				fm.tooLong = true
				return fm, nil
			}
		} else if lineCount >= 2 {
			return fm, nil // no frontmatter
		}
	}
	return fm, sc.Err()
}

// err reports an opened but unterminated frontmatter block.
func (fm frontmatter) err() error {
	switch {
	case fm.openLine == 0 || fm.closed:
		return nil
	case fm.tooLong:
		return fmt.Errorf("frontmatter opened with '---' on line %d exceeds %d lines (missing closing '---'?)", fm.openLine, maxFrontmatterLines)
	default:
		return fmt.Errorf("frontmatter opened with '---' on line %d is not closed (expected a closing '---' line within %d lines)", fm.openLine, maxFrontmatterLines)
	}
}

// meta decodes the frontmatter YAML.
func (fm frontmatter) meta() (*Meta, error) {
	var meta Meta
	if err := yaml.Unmarshal([]byte(strings.Join(fm.lines, "\n")), &meta); err != nil {
		return nil, fmt.Errorf("invalid YAML in frontmatter: %w", err)
	}
	return &meta, nil
}

// fieldLine returns the 1-based line number and text of the top-level
// frontmatter key (e.g. "name"), or 0 and "" when the key is absent. For a
// block scalar ("description: |-" and the like) it returns the first line
// of the value instead, which says more than the indicator.
func (fm frontmatter) fieldLine(key string) (int, string) {
	for i, l := range fm.lines {
		rest, ok := strings.CutPrefix(l, key)
		if !ok {
			continue
		}
		rest = strings.TrimLeft(rest, " \t")
		value, ok := strings.CutPrefix(rest, ":")
		if !ok {
			continue
		}
		if blockScalarRe.MatchString(value) {
			for j := i + 1; j < len(fm.lines); j++ {
				next := fm.lines[j]
				if strings.TrimSpace(next) == "" {
					continue
				}
				if next[0] != ' ' && next[0] != '\t' {
					break // the next key: an empty block
				}
				return fm.openLine + 1 + j, strings.TrimSpace(next)
			}
		}
		return fm.openLine + 1 + i, strings.TrimSpace(l)
	}
	return 0, ""
}

// blockScalarRe matches the header of a YAML literal or folded block
// scalar after the key's colon: "|", ">-", "|+2", optionally commented.
var blockScalarRe = regexp.MustCompile(`^[ \t]*[|>][-+0-9]*[ \t]*(?:#.*)?$`)

// ParseFrontmatter parses the YAML frontmatter at the start of data, a
// prefix of a SKILL.md file, with the same rules as ParseSkillMD (BOM and
// CRLF tolerant; real YAML, so folded and literal block scalars work). It
// returns nil and no error when data does not start with frontmatter, and an
// error when the frontmatter is unterminated within data or is invalid YAML.
func ParseFrontmatter(data []byte) (*Meta, error) {
	fm, err := scanFrontmatter(bytes.NewReader(data), len(data))
	if err != nil {
		return nil, err
	}
	if err := fm.err(); err != nil {
		return nil, err
	}
	if len(fm.lines) == 0 {
		return nil, nil
	}
	return fm.meta()
}

// parseFromContent attempts to extract metadata from SKILL.md content.
// Uses Lstat pre-check, then opens the file and stats via the fd to avoid TOCTOU.
func parseFromContent(skillMDPath string) (*Meta, error) {
	// Pre-check for symlinks before opening (Lstat does not follow symlinks)
	linfo, err := os.Lstat(skillMDPath)
	if err != nil {
		return nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing to read non-regular file: %s", skillMDPath)
	}

	f, err := os.Open(skillMDPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing to read non-regular file: %s", skillMDPath)
	}
	if info.Size() > maxSkillFileSize {
		return nil, fmt.Errorf("skill file too large: %d bytes (max %d)", info.Size(), maxSkillFileSize)
	}
	content, err := io.ReadAll(io.LimitReader(f, maxSkillFileSize))
	if err != nil {
		return nil, err
	}

	lines := strings.Split(string(content), "\n")
	meta := &Meta{}

	for _, line := range lines {
		line = strings.TrimSpace(line)
		// Look for title (first H1)
		if strings.HasPrefix(line, "# ") && meta.Name == "" {
			meta.Name = strings.TrimPrefix(line, "# ")
		}
		// Look for description (first paragraph after title)
		if meta.Name != "" && meta.Description == "" && !strings.HasPrefix(line, "#") && line != "" {
			meta.Description = line
			break
		}
	}

	return meta, nil
}

// FindSkillMD checks if a skill has a SKILL.md file.
// Uses Lstat to avoid following symlinks.
func FindSkillMD(skillPath string) bool {
	skillMDPath := filepath.Join(skillPath, "SKILL.md")
	fi, err := os.Lstat(skillMDPath)
	if err != nil {
		return false
	}
	// Reject symlinks and non-regular files
	return fi.Mode()&os.ModeSymlink == 0 && fi.Mode().IsRegular()
}
