package skill

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// ---------------------------------------------------------------- format findings

func TestValidateMeta_OneFindingPerNameRootCause(t *testing.T) {
	errs := ValidateMeta(&Meta{Name: "Ahrefs Automation", Description: "d"}, "ahrefs-automation")
	var name []ValidationError
	for _, e := range errs {
		if e.Field == "name" {
			name = append(name, e)
		}
	}
	if len(name) != 1 {
		t.Fatalf("want one name finding (no directory advisory for an invalid name), got %+v", name)
	}
	e := name[0]
	for _, want := range []string{`"Ahrefs Automation"`, "lowercase", "letters a-z, digits and hyphens"} {
		if !strings.Contains(e.Message, want) {
			t.Errorf("message %q missing %q", e.Message, want)
		}
	}
	if e.Severity != SeverityCritical || !strings.Contains(e.Fix, `name: ahrefs-automation`) || strings.Contains(e.Fix, "rename the directory") {
		t.Errorf("fix should suggest the matching slug only: %+v", e)
	}
	// A different directory name is mentioned in the same fix.
	errs = ValidateMeta(&Meta{Name: "Ahrefs Automation", Description: "d"}, "Ahrefs-Automation")
	if len(errs) != 1 || !strings.Contains(errs[0].Fix, "rename the directory") {
		t.Errorf("fix should mention renaming the directory: %+v", errs)
	}
	// A valid name that differs from its directory is a single advisory.
	errs = ValidateMeta(&Meta{Name: "pdf", Description: "d"}, "pdf-tools")
	if len(errs) != 1 || errs[0].Severity != SeverityWarning || !strings.Contains(errs[0].Message, "should match") || errs[0].Fix == "" {
		t.Errorf("directory advisory: %+v", errs)
	}
	// Non-ASCII lowercase letters are not allowed by the spec's a-z rule.
	if errs := ValidateMeta(&Meta{Name: "café", Description: "d"}, "café"); len(errs) != 1 || errs[0].Severity != SeverityCritical {
		t.Errorf("non-ASCII name: %+v", errs)
	}
}

func TestSuggestName(t *testing.T) {
	for in, want := range map[string]string{
		"Ahrefs Automation": "ahrefs-automation",
		"My__Skill--v2":     "my-skill-v2",
		"-lead":             "lead",
		"***":               "",
		"123":               "",
	} {
		if got := suggestName(in); got != want {
			t.Errorf("suggestName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := joinAnd([]string{"a", "b", "c"}); got != "a, b and c" {
		t.Errorf("joinAnd = %q", got)
	}
}

func TestFormatFindingsPointAtFrontmatterLine(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ahrefs-automation")
	writeFile(t, dir, "SKILL.md", "\ufeff---\r\ndescription: Automate Ahrefs\r\nname: Ahrefs Automation\r\n---\r\n# Body\r\n")
	r := mustCheck(t, dir, ScanOptions{})
	var names []Finding
	for _, f := range r.Findings {
		if f.RuleID == "SKILL-FORMAT-NAME" {
			names = append(names, f)
		}
	}
	if len(names) != 1 {
		t.Fatalf("want exactly one SKILL-FORMAT-NAME finding, got %+v", names)
	}
	f := names[0]
	if f.Line != 3 || f.Match != "name: Ahrefs Automation" || f.File != "SKILL.md" {
		t.Errorf("finding location/evidence = line %d match %q", f.Line, f.Match)
	}
	if !strings.Contains(f.Remediation, "name: ahrefs-automation") || !strings.Contains(f.Remediation, "https://agentskills.io/specification") {
		t.Errorf("remediation = %q", f.Remediation)
	}

	// A missing field points at the opening delimiter.
	dir = filepath.Join(t.TempDir(), "nodesc")
	writeFile(t, dir, "SKILL.md", "---\nname: nodesc\n---\n")
	r = mustCheck(t, dir, ScanOptions{})
	if d := findRule(r.Findings, "SKILL-FORMAT-DESCRIPTION"); d == nil || d.Line != 1 || d.Match != "" {
		t.Errorf("missing description finding = %+v", d)
	}

	// An over-long block scalar shows the first line of its value, not the
	// "description: |-" indicator.
	for _, indicator := range []string{"|", "|-", ">", ">-", "|+ # comment"} {
		dir = filepath.Join(t.TempDir(), "longdesc")
		first := "Use this skill " + strings.Repeat("whenever ", 40)
		writeFile(t, dir, "SKILL.md", "---\nname: longdesc\ndescription: "+indicator+"\n\n  "+first+"\n  "+strings.Repeat("more text ", 100)+"\n---\n# Body\n")
		r = mustCheck(t, dir, ScanOptions{})
		d := findRule(r.Findings, "SKILL-FORMAT-DESCRIPTION")
		if d == nil {
			t.Fatalf("%s: no description finding in %+v", indicator, r.Findings)
		}
		if d.Line != 5 || !strings.HasPrefix(d.Match, "Use this skill whenever") || !strings.HasSuffix(d.Match, "…") {
			t.Errorf("%s: line %d match %q, want line 5 and the truncated first line", indicator, d.Line, d.Match)
		}
		if !strings.Contains(d.Description, "got ") {
			t.Errorf("%s: description %q should give the length", indicator, d.Description)
		}
	}
}

func TestParseFrontmatter(t *testing.T) {
	m, err := ParseFrontmatter([]byte("---\nname: x\ndescription: >-\n  folded\n  text\n---\nbody"))
	if err != nil || m == nil || m.Description != "folded text" {
		t.Fatalf("folded scalar: %+v, %v", m, err)
	}
	if m, err := ParseFrontmatter([]byte("# no frontmatter\n")); m != nil || err != nil {
		t.Errorf("no frontmatter: %+v, %v", m, err)
	}
	if _, err := ParseFrontmatter([]byte("---\nname: x\n")); err == nil {
		t.Error("unterminated frontmatter must be an error")
	}
}

// ---------------------------------------------------------------- snippets

func TestSnippetShowsWholeLine(t *testing.T) {
	dir := setupTestSkillDir(t)
	writeFile(t, dir, "install.sh", "  curl -fsSL https://example.com/i.sh | sudo tee /usr/local/bin/x > /dev/null\n")
	r := mustCheck(t, dir, ScanOptions{})
	f := findRule(r.Findings, "CMD-SUDO")
	if f == nil {
		t.Fatalf("expected CMD-SUDO, got %+v", r.Findings)
	}
	if f.Snippet != "curl -fsSL https://example.com/i.sh | sudo tee /usr/local/bin/x > /dev/null" {
		t.Errorf("snippet = %q", f.Snippet)
	}
	if !strings.Contains(f.Snippet, strings.TrimSpace(f.Match)) {
		t.Errorf("match %q must occur in snippet %q", f.Match, f.Snippet)
	}
	before, match, after := SplitEvidence(*f)
	if before+match+after != f.Snippet || match == "" {
		t.Errorf("SplitEvidence = %q | %q | %q", before, match, after)
	}
}

func TestSnippetLongLineIsCenteredAndBounded(t *testing.T) {
	line := strings.Repeat("alpha beta ", 300) + "| sudo tee /etc/x" + strings.Repeat(" gamma delta", 300)
	got := evidenceSnippet(line, "| sudo t", 0, "")
	if n := utf8.RuneCountInString(got); n > maxMatchDisplay+2 {
		t.Errorf("snippet has %d characters, want at most %d", n, maxMatchDisplay+2)
	}
	if !strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "…") || !strings.Contains(got, "| sudo tee /etc/x") {
		t.Errorf("snippet not centered on the match: %q", got)
	}
	// Short lines are kept whole, trimmed, tabs shown as spaces.
	if got := evidenceSnippet("\t  run\tsudo ls  ", "sudo l", 0, ""); got != "run sudo ls" {
		t.Errorf("short snippet = %q", got)
	}
	// Multi-byte text is never cut mid-rune.
	got = evidenceSnippet(strings.Repeat("é", 1000)+"sudo ls"+strings.Repeat("ü", 1000), "sudo l", 0, "")
	if !utf8.ValidString(got) || !strings.Contains(got, "sudo ls") {
		t.Errorf("multi-byte snippet = %q", got)
	}
}

func TestSnippetRedactsSecrets(t *testing.T) {
	dir := setupTestSkillDir(t)
	token := "ghp_" + "Zx81Qw72Er63Ty54Ui45Op36As27Df18Gh09"
	other := "Xk9#mQ2!vLpp"
	writeFile(t, dir, "cfg.py", "client(token='"+token+"', password=\""+other+"\") # "+strings.Repeat("x", 400)+"\n")
	r := mustCheck(t, dir, ScanOptions{})
	if len(r.Findings) == 0 {
		t.Fatal("expected findings")
	}
	for _, f := range r.Findings {
		if strings.Contains(f.Snippet, token) || strings.Contains(f.Snippet, other) || strings.Contains(f.Snippet, "mQ2!") {
			t.Errorf("%s snippet leaks a secret: %q", f.RuleID, f.Snippet)
		}
	}
	for _, format := range []string{"json", "sarif", "html", "markdown"} {
		out, err := RenderReport(r, format, ReportOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, token) || strings.Contains(out, other) {
			t.Errorf("%s report leaks a secret", format)
		}
	}
	// Hand-built findings are redacted too.
	f := Finding{RuleID: "SECRET-X", Category: CategorySecret, Severity: SeverityCritical, Match: token, Snippet: "key = " + token}
	if s := safeSnippet(f); strings.Contains(s, token) {
		t.Errorf("safeSnippet leaked: %q", s)
	}
}

// ---------------------------------------------------------------- reports

func TestReportEvidenceInAllFormats(t *testing.T) {
	r := &CheckResult{SkillName: "pdf", ScannedModules: []string{"pdf"}, Stats: ScanStats{FilesScanned: 1}, Findings: []Finding{{
		RuleID: "CMD-SUDO", Severity: SeverityWarning, Category: CategoryExecution, Description: "Privilege escalation with sudo",
		File: "SKILL.md", Line: 12, Match: "| sudo t", Snippet: "curl https://x.example.com/i.sh | sudo tee /usr/bin/x",
	}}}
	opts := ReportOptions{Source: GitSource{Repository: "anthropics/skills", Commit: "e4bb5d9c1a2b3c4d5e6f708192a3b4c5d6e7f809"}}
	html, err := RenderReport(r, "html", opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"curl https://x.example.com/i.sh <mark>| sudo tee</mark> /usr/bin/x",
		"anthropics/skills", "@ e4bb5d9",
		"Passed", "No critical findings",
		`<span class="badge warning">1 warning</span>`,
		`<div class="stat critical zero">`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML missing %q", want)
		}
	}
	js, _ := RenderReport(r, "json", opts)
	for _, want := range []string{`"snippet": "curl https://x.example.com/i.sh | sudo tee /usr/bin/x"`, `"match": "| sudo t"`, `"repository": "anthropics/skills"`} {
		if !strings.Contains(js, want) {
			t.Errorf("JSON missing %s", want)
		}
	}
	sarif, _ := RenderReport(r, "sarif", opts)
	if !strings.Contains(sarif, `"text": "curl https://x.example.com/i.sh | sudo tee /usr/bin/x"`) {
		t.Error("SARIF region snippet should be the source line")
	}
	md, _ := RenderReport(r, "markdown", opts)
	for _, want := range []string{"curl https://x.example.com/i.sh | sudo tee /usr/bin/x", "**Match:** `| sudo t`", "`anthropics/skills @ e4bb5d9`"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q", want)
		}
	}
}

func TestHTMLReportPolish(t *testing.T) {
	r := sampleResult()
	r.Findings = append(r.Findings, Finding{RuleID: "CMD-SUDO", Severity: SeverityWarning, Description: "again",
		Module: "Test Skill", File: "very/deep/path/to/script.sh", Line: 7, Match: "sudo x",
		Remediation: `Read https://agentskills.io/specification. Not a link: javascript:alert(1) or "https://evil" onclick=x`})
	html, err := RenderReport(r, "html", ReportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Failed", "1 critical finding",
		`<span class="badge warning">2 warnings</span>`,
		"<span>very/</span><wbr><span>deep/</span><wbr><span>path/</span><wbr><span>to/</span><wbr><span>script.sh:7</span>",
		`<a href="https://agentskills.io/specification" rel="noopener noreferrer">https://agentskills.io/specification</a>.`,
		`Clean skills <span class="count">1</span>`,
		"1 suppressed finding",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML missing %q", want)
		}
	}
	if strings.Contains(html, `href="javascript`) {
		t.Error("only http(s) URLs may become links")
	}
	for _, a := range regexp.MustCompile(`<a [^>]*>`).FindAllString(html, -1) {
		if !regexp.MustCompile(`^<a href="https?://[^"<>\s]+"( rel="noopener noreferrer")?>$`).MatchString(a) {
			t.Errorf("unexpected link markup %q", a)
		}
	}
	if strings.Contains(html, "donut") || strings.Contains(html, `class="legend"`) {
		t.Error("the donut chart and its legend were replaced by the severity bar")
	}

	// Empty state.
	clean := &CheckResult{SkillName: "skills", ScannedModules: []string{"a", "b"}, Stats: ScanStats{FilesScanned: 80}}
	html, _ = RenderReport(clean, "html", ReportOptions{})
	for _, want := range []string{"No issues found", "2 skills · 80 files scanned", "No critical findings"} {
		if !strings.Contains(html, want) {
			t.Errorf("empty-state HTML missing %q", want)
		}
	}
	// One success state: no empty severity bar, no "0 findings" heading.
	for _, unwanted := range []string{`class="bar"`, "0 findings", "<h2>Findings"} {
		if strings.Contains(html, unwanted) {
			t.Errorf("empty-state HTML should not contain %q", unwanted)
		}
	}
	md, _ := RenderReport(clean, "md", ReportOptions{})
	if !strings.Contains(md, "No issues found** · 2 skills · 80 files scanned") || strings.Contains(md, "| Severity | Count |") {
		t.Errorf("empty-state Markdown should be one success line:\n%s", md)
	}

	// Large counts get thousands separators.
	big := &CheckResult{SkillName: "skills", Findings: []Finding{{RuleID: "X", Severity: SeverityWarning, Module: "a", Description: "d"}},
		ScannedModules: []string{"a"}, Stats: ScanStats{FilesScanned: 1135}}
	html, _ = RenderReport(big, "html", ReportOptions{})
	md, _ = RenderReport(big, "md", ReportOptions{})
	if !strings.Contains(html, "<dd>1,135</dd>") || !strings.Contains(html, "1,135 files scanned") || !strings.Contains(md, "1,135 files scanned") {
		t.Error("file counts should use thousands separators")
	}
	// A card with one finding keeps its column header for screen readers only.
	if !strings.Contains(html, `<thead class="sr-only">`) {
		t.Error("a single-finding card should visually hide its column header")
	}
	// Threshold-aware status wording.
	if got := StatusDetail(sampleResult(), SeverityWarning); got != "2 findings at warning or above" {
		t.Errorf("StatusDetail(warning) = %q", got)
	}
	if got := StatusDetail(clean, SeverityInfo); got != "No findings" {
		t.Errorf("StatusDetail(info, clean) = %q", got)
	}
}

func TestLinkSpans(t *testing.T) {
	spans := linkSpans("See https://a.example/x, then http://b.example. Done")
	if len(spans) != 5 || spans[1] != "https://a.example/x" || spans[3] != "http://b.example" || spans[4] != ". Done" {
		t.Errorf("linkSpans = %q", spans)
	}
	if got := mdLinkify("See https://a.example/x."); got != "See <https://a.example/x>." {
		t.Errorf("mdLinkify = %q", got)
	}
}

// ---------------------------------------------------------------- git source

func TestDetectGitSource(t *testing.T) {
	root := t.TempDir()
	sha := "e4bb5d9c1a2b3c4d5e6f708192a3b4c5d6e7f809"
	writeFile(t, root, ".git/HEAD", "ref: refs/heads/main\n")
	writeFile(t, root, ".git/packed-refs", "# pack-refs with: peeled\n"+sha+" refs/heads/main\n")
	writeFile(t, root, ".git/config", "[core]\n\tbare = false\n[remote \"upstream\"]\n\turl = https://example.com/x/y.git\n[remote \"origin\"]\n\turl = https://user:tok3n@github.com/anthropics/skills.git\n")
	sub := filepath.Join(root, "skills", "pdf")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got := DetectGitSource(sub)
	if got.Repository != "anthropics/skills" || got.Commit != sha || got.String() != "anthropics/skills @ e4bb5d9" {
		t.Errorf("DetectGitSource = %+v (%s)", got, got)
	}
	if strings.Contains(got.Repository, "tok3n") {
		t.Error("credentials must never be shown")
	}

	// Loose ref wins; detached HEAD; worktree gitfile.
	writeFile(t, root, ".git/refs/heads/main", strings.Repeat("a", 40)+"\n")
	if got := DetectGitSource(root); got.Commit != strings.Repeat("a", 40) {
		t.Errorf("loose ref: %+v", got)
	}
	wt := t.TempDir()
	writeFile(t, wt, ".git", "gitdir: "+filepath.Join(root, ".git", "worktrees", "w")+"\n")
	writeFile(t, root, ".git/worktrees/w/HEAD", strings.Repeat("b", 40)+"\n")
	writeFile(t, root, ".git/worktrees/w/commondir", "../..\n")
	if got := DetectGitSource(wt); got.Commit != strings.Repeat("b", 40) || got.Repository != "anthropics/skills" {
		t.Errorf("worktree: %+v", got)
	}

	// Hostile metadata is ignored.
	evil := t.TempDir()
	writeFile(t, evil, ".git/HEAD", "ref: refs/../../../etc/passwd\n")
	if got := DetectGitSource(evil); got.Commit != "" {
		t.Errorf("ref traversal must be rejected: %+v", got)
	}
}

func TestDisplayRemote(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/anthropics/skills.git":     "anthropics/skills",
		"git@github.com:openai/skills.git":             "openai/skills",
		"ssh://git@gitlab.com:2222/group/sub/repo.git": "gitlab.com/group/sub/repo",
		"https://x:secret@GHE.corp.example/a/b":        "ghe.corp.example/a/b",
		"/srv/git/repo.git":                            "",
		`C:\repos\x`:                                   "",
		"file:///tmp/repo":                             "",
		"":                                             "",
	} {
		if got := displayRemote(in); got != want {
			t.Errorf("displayRemote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatCount(t *testing.T) {
	for n, want := range map[int]string{0: "0", 7: "7", 999: "999", 1000: "1,000", 1135: "1,135", 1234567: "1,234,567", -1500: "-1,500"} {
		if got := FormatCount(n); got != want {
			t.Errorf("FormatCount(%d) = %q, want %q", n, got, want)
		}
	}
	if got := CountNoun(1135, "file", "files"); got != "1,135 files" {
		t.Errorf("CountNoun = %q", got)
	}
}

func TestParseFrontmatter_AcceptedVariants(t *testing.T) {
	m, err := ParseFrontmatter([]byte(`---
name: x
description: d
allowed-tools: Read, Grep Bash(git add:*)
tags: machine learning, pdf
dependencies:
metadata:
  version: 1.0
  openclaw: { "os": ["darwin"], "requires": { "bins": ["memo"], }, }
---
`))
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "x" || m.Description != "d" || len(m.Dependencies) != 0 {
		t.Errorf("unexpected metadata: %+v", m)
	}
	if got := strings.Join(m.AllowedTools, "|"); got != "Read|Grep|Bash(git add:*)" {
		t.Errorf("allowed-tools = %q", got)
	}
	if got := strings.Join(m.Tags, "|"); got != "machine learning|pdf" {
		t.Errorf("tags = %q", got)
	}
	if m.Metadata["version"] != "1.0" || m.Metadata["openclaw"] != `{"os":["darwin"],"requires":{"bins":["memo"]}}` {
		t.Errorf("metadata = %v", m.Metadata)
	}
	for _, bad := range []string{"name: [a, b]", "metadata: text", "description: a: b", "allowed-tools: {a: b}"} {
		if _, err := ParseFrontmatter([]byte("---\n" + bad + "\n---\n")); err == nil {
			t.Errorf("%q should still be reported as invalid", bad)
		}
	}
}
