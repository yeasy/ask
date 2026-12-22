package skill

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// docs/security-rules*.md mirror the rule catalog, in the same order.
func TestSecurityRulesDocsMirrorTheCatalog(t *testing.T) {
	count := map[Severity]int{}
	for _, r := range BuiltinRules() {
		count[r.Severity]++
	}
	n := len(BuiltinRules())
	for file, total := range map[string]string{
		"security-rules.md":    fmt.Sprintf("**%d built-in checks** (%d CRITICAL, %d WARNING, %d INFO)", n, count[SeverityCritical], count[SeverityWarning], count[SeverityInfo]),
		"security-rules_zh.md": fmt.Sprintf("**%d 项检查**（%d 项 CRITICAL、%d 项 WARNING、%d 项 INFO）", n, count[SeverityCritical], count[SeverityWarning], count[SeverityInfo]),
	} {
		data, err := os.ReadFile(filepath.Join("..", "..", "docs", file))
		if err != nil {
			t.Fatal(err)
		}
		doc := strings.ReplaceAll(string(data), "\r\n", "\n")
		if !strings.Contains(doc, total) {
			t.Errorf("%s: want %q", file, total)
		}
		var rows, sections []string
		for _, line := range strings.Split(doc, "\n") {
			if id, ok := strings.CutPrefix(line, "### "); ok {
				sections = append(sections, id)
			} else if rest, ok := strings.CutPrefix(line, "| [`"); ok {
				id, _, _ := strings.Cut(rest, "`")
				rows = append(rows, id)
			}
		}
		if strings.Join(rows, " ") != strings.Join(sections, " ") {
			t.Errorf("%s: index and sections differ:\n%v\n%v", file, rows, sections)
		}
		for _, r := range BuiltinRules() {
			row := fmt.Sprintf("| [`%s`](#%s) | %s | `%s` |", r.ID, strings.ToLower(r.ID), r.Severity, r.Category)
			if !strings.Contains(doc, row) || !containsString(sections, r.ID) {
				t.Errorf("%s: %s is missing or outdated", file, r.ID)
			}
			if file == "security-rules.md" && !strings.Contains(doc, row+" "+r.Description+" |") {
				t.Errorf("%s: the description of %s is outdated", file, r.ID)
			}
			if file == "security-rules.md" && !strings.Contains(doc, "- **Remediation:** "+r.Remediation+"\n") {
				t.Errorf("%s: the remediation of %s is outdated", file, r.ID)
			}
		}
		if len(sections) != n {
			t.Errorf("%s documents %d rules, the catalog has %d", file, len(sections), n)
		}
	}
}
