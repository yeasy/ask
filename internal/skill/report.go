package skill

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yeasy/ask/internal/ui"
)

// ReportSchemaVersion is the version of the JSON report schema. It changes
// only when fields are removed or change meaning; new fields may be added
// without a version bump.
const ReportSchemaVersion = "1"

// ReportOptions controls report rendering.
type ReportOptions struct {
	// ToolVersion is the ASK version recorded in the report.
	ToolVersion string
	// FailOn is the severity at or above which the report status is "fail"
	// (default CRITICAL, matching `ask check` without --ci).
	FailOn Severity
	// MinSeverity documents the severity filter that was applied (default INFO).
	MinSeverity Severity
	// GeneratedAt overrides the timestamp (default now).
	GeneratedAt time.Time
	// PathPrefix is prepended to finding paths in SARIF artifact URIs so they
	// are relative to the repository root (%SRCROOT%), e.g. "skills/pdf".
	PathPrefix string
	// Source identifies the git checkout that was scanned (optional; see
	// DetectGitSource). It is shown in report headers.
	Source GitSource
}

func (o ReportOptions) withDefaults() ReportOptions {
	if o.FailOn == "" {
		o.FailOn = SeverityCritical
	}
	if o.MinSeverity == "" {
		o.MinSeverity = SeverityInfo
	}
	if o.GeneratedAt.IsZero() {
		o.GeneratedAt = time.Now()
	}
	if o.ToolVersion == "" {
		o.ToolVersion = "dev"
	}
	return o
}

// Passed reports whether result has no unsuppressed finding at or above failOn.
func Passed(result *CheckResult, failOn Severity) bool {
	return !result.HasFindingsAtOrAbove(failOn)
}

// SupportedReportFormats lists the formats accepted by RenderReport.
var SupportedReportFormats = []string{"json", "sarif", "html", "markdown"}

// NormalizeReportFormat maps aliases (md, htm) to canonical format names.
// It returns "" for unknown formats.
func NormalizeReportFormat(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "json":
		return "json"
	case "sarif":
		return "sarif"
	case "html", "htm":
		return "html"
	case "md", "markdown":
		return "markdown"
	default:
		return ""
	}
}

// RenderReport renders result as json, sarif, html or markdown.
// Secrets are redacted in every format.
func RenderReport(result *CheckResult, format string, opts ReportOptions) (string, error) {
	if result == nil {
		result = &CheckResult{}
	}
	opts = opts.withDefaults()
	switch NormalizeReportFormat(format) {
	case "json":
		return generateJSON(result, opts)
	case "sarif":
		return generateSARIF(result, opts)
	case "html":
		return generateHTML(result, opts)
	case "markdown":
		return generateMarkdown(result, opts), nil
	default:
		return "", fmt.Errorf("unsupported format: %s (supported: %s)", format, strings.Join(SupportedReportFormats, ", "))
	}
}

// GenerateReport generates a report in the specified format ("md", "html", "json" or "sarif").
func GenerateReport(result *CheckResult, format string) (string, error) {
	return RenderReport(result, format, ReportOptions{})
}

// GenerateSARIFReport generates a SARIF v2.1.0 formatted security report.
func GenerateSARIFReport(result *CheckResult, version string) (string, error) {
	return RenderReport(result, "sarif", ReportOptions{ToolVersion: version})
}

// CountNoun formats a count with its noun: "1 warning", "1,135 files".
func CountNoun(n int, singular, plural string) string {
	if n == 1 {
		return "1 " + singular
	}
	return FormatCount(n) + " " + plural
}

// FormatCount formats a count with thousands separators: 1135 -> "1,135".
func FormatCount(n int) string {
	if n < 0 {
		return "-" + FormatCount(-n)
	}
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// StatusDetail explains a pass/fail status relative to the fail threshold:
// "No critical findings", "3 critical findings", "1 finding at warning or
// above", "No findings".
func StatusDetail(result *CheckResult, failOn Severity) string {
	n := 0
	for _, f := range result.Findings {
		if f.Severity.AtLeast(failOn) {
			n++
		}
	}
	var one, many string
	switch failOn {
	case SeverityCritical:
		one, many = "critical finding", "critical findings"
	case SeverityWarning:
		one, many = "finding at warning or above", "findings at warning or above"
	default:
		one, many = "finding", "findings"
	}
	if n == 0 {
		return "No " + many
	}
	return CountNoun(n, one, many)
}

// scopeLine summarizes what was scanned: "15 skills · 80 files scanned".
func scopeLine(result *CheckResult) string {
	return CountNoun(moduleCount(result), "skill", "skills") + " · " + CountNoun(result.Stats.FilesScanned, "file", "files") + " scanned"
}

// moduleCount is the number of skills scanned (a single-skill scan counts one).
func moduleCount(result *CheckResult) int {
	if n := len(result.ScannedModules); n > 0 || result.SkillName == "" {
		return n
	}
	return 1
}

// safeSnippet returns the finding's source-line snippet for output, with the
// same redaction guarantees as safeMatch.
func safeSnippet(f Finding) string {
	if f.Snippet == "" {
		return ""
	}
	s := RedactText(f.Snippet)
	if (f.Category == CategorySecret || strings.HasPrefix(f.RuleID, "SECRET-")) && f.Match != "" && !strings.Contains(f.Match, "…") {
		s = strings.ReplaceAll(s, f.Match, RedactSecret(f.Match))
	}
	return s
}

// evidence returns the text that shows a finding's context (the source line
// when known, else the match) and the match to highlight within it.
func evidence(f Finding) (text, match string) {
	match = safeMatch(f)
	if s := safeSnippet(f); s != "" {
		return s, match
	}
	return match, ""
}

// SplitEvidence splits the finding's evidence text around the first
// occurrence of its match, for highlighting: before + match + after == the
// evidence text. When the match does not occur verbatim, all text is in before.
func SplitEvidence(f Finding) (before, match, after string) {
	text, m := evidence(f)
	if m == "" {
		return text, "", ""
	}
	i := strings.Index(text, m)
	if i < 0 {
		return text, "", ""
	}
	// Regex matches may stop inside a word ("| sudo t"); highlight whole words.
	start, end := i, i+len(m)
	for start > 0 && isWordByte(text[start-1]) && isWordByte(text[start]) {
		start--
	}
	for end < len(text) && isWordByte(text[end-1]) && isWordByte(text[end]) {
		end++
	}
	return text[:start], text[start:end], text[end:]
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// safeMatch returns the match text for output, guaranteeing that secret
// matches are redacted even if a caller built the finding by hand.
func safeMatch(f Finding) string {
	if (f.Category == CategorySecret || strings.HasPrefix(f.RuleID, "SECRET-")) && !strings.Contains(f.Match, "…") {
		return RedactSecret(f.Match)
	}
	return RedactText(f.Match)
}

func countSeverities(findings []Finding) (int, int, int) {
	c, w, i := 0, 0, 0
	for _, f := range findings {
		switch f.Severity {
		case SeverityCritical:
			c++
		case SeverityWarning:
			w++
		case SeverityInfo:
			i++
		}
	}
	return c, w, i
}

// sortedFindings orders findings by severity (desc), module, file, line, rule.
func sortedFindings(in []Finding) []Finding {
	out := append([]Finding(nil), in...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if SeverityRank(a.Severity) != SeverityRank(b.Severity) {
			return SeverityRank(a.Severity) > SeverityRank(b.Severity)
		}
		if a.Module != b.Module {
			return a.Module < b.Module
		}
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.RuleID < b.RuleID
	})
	return out
}

func location(f Finding) string {
	switch {
	case f.File == "":
		return "-"
	case f.Line > 0:
		return fmt.Sprintf("%s:%d", f.File, f.Line)
	default:
		return f.File
	}
}

// ------------------------------------------------------------------ JSON

// JSON report schema (version "1"):
//
//	{
//	  "version": "1",                    // report schema version
//	  "tool": {"name": "ask", "version": "1.11.0", "information_uri": "..."},
//	  "generated_at": "RFC 3339 timestamp",
//	  "target": "scanned skill or project",
//	  "source": {"repository": "owner/repo", "commit": "full SHA"},  // git checkout, when known
//	  "status": "pass" | "fail",          // vs fail_on
//	  "fail_on": "CRITICAL",
//	  "min_severity": "WARNING",          // findings below this were filtered out
//	  "summary": {"critical": 0, "warning": 0, "info": 0, "total": 0,
//	              "suppressed": 0, "modules": 1, "files_scanned": 0,
//	              "bytes_scanned": 0, "files_not_scanned": 0},
//	  "modules": ["skill-name", ...],
//	  "findings":   [Finding, ...],       // unsuppressed, sorted by severity
//	  "suppressed": [Finding, ...],       // each with "suppression": {kind, source, reason}
//	  "errors": ["skills that could not be scanned", ...],
//	  "incomplete": true                  // only when content could not be scanned (exit 2)
//	}
//
//	Finding: {"rule_id", "severity", "category", "description", "remediation",
//	          "module", "file", "line", "match" (the matched text, secrets
//	          redacted), "snippet" (the trimmed source line around the match,
//	          at most 200 characters, secrets redacted; omitted when equal to
//	          match), "fingerprint", "help_uri", "suppression"}
//
//	Fields may be added within schema version "1" ("source" and "snippet"
//	were); consumers must ignore unknown fields.

type jsonTool struct {
	Name           string `json:"name"`
	Version        string `json:"version"`
	InformationURI string `json:"information_uri"`
}

type jsonSummary struct {
	Critical        int   `json:"critical"`
	Warning         int   `json:"warning"`
	Info            int   `json:"info"`
	Total           int   `json:"total"`
	Suppressed      int   `json:"suppressed"`
	Modules         int   `json:"modules"`
	FilesScanned    int   `json:"files_scanned"`
	BytesScanned    int64 `json:"bytes_scanned"`
	FilesNotScanned int   `json:"files_not_scanned"`
}

type jsonFinding struct {
	Finding
	Fingerprint string `json:"fingerprint"`
	HelpURI     string `json:"help_uri,omitempty"`
}

type jsonReport struct {
	Version     string        `json:"version"`
	Tool        jsonTool      `json:"tool"`
	GeneratedAt string        `json:"generated_at"`
	Target      string        `json:"target"`
	Source      *GitSource    `json:"source,omitempty"`
	Status      string        `json:"status"`
	FailOn      Severity      `json:"fail_on"`
	MinSeverity Severity      `json:"min_severity"`
	Summary     jsonSummary   `json:"summary"`
	Modules     []string      `json:"modules"`
	Findings    []jsonFinding `json:"findings"`
	Suppressed  []jsonFinding `json:"suppressed"`
	Errors      []string      `json:"errors,omitempty"`
	Incomplete  bool          `json:"incomplete,omitempty"`
}

func toJSONFindings(in []Finding) []jsonFinding {
	out := make([]jsonFinding, 0, len(in))
	for _, f := range sortedFindings(in) {
		f.Match, f.Snippet = safeMatch(f), safeSnippet(f)
		jf := jsonFinding{Finding: f, Fingerprint: f.Fingerprint()}
		if _, ok := LookupRule(f.RuleID); ok {
			jf.HelpURI = RuleHelpURI(f.RuleID)
		}
		out = append(out, jf)
	}
	return out
}

func generateJSON(result *CheckResult, opts ReportOptions) (string, error) {
	c, w, i := countSeverities(result.Findings)
	status := "pass"
	if !Passed(result, opts.FailOn) {
		status = "fail"
	}
	modules := result.ScannedModules
	if modules == nil {
		modules = []string{}
	}
	report := jsonReport{
		Version:     ReportSchemaVersion,
		Tool:        jsonTool{Name: "ask", Version: opts.ToolVersion, InformationURI: "https://github.com/yeasy/ask"},
		GeneratedAt: opts.GeneratedAt.UTC().Format(time.RFC3339),
		Target:      result.SkillName,
		Status:      status,
		FailOn:      opts.FailOn,
		MinSeverity: opts.MinSeverity,
		Summary: jsonSummary{
			Critical: c, Warning: w, Info: i, Total: c + w + i,
			Suppressed:      len(result.Suppressed),
			Modules:         len(modules),
			FilesScanned:    result.Stats.FilesScanned,
			BytesScanned:    result.Stats.BytesScanned,
			FilesNotScanned: result.Stats.FilesNotScanned,
		},
		Modules:    modules,
		Findings:   toJSONFindings(result.Findings),
		Suppressed: toJSONFindings(result.Suppressed),
		Errors:     result.Errors,
		Incomplete: result.Incomplete,
	}
	if opts.Source != (GitSource{}) {
		src := opts.Source
		report.Source = &src
	}
	// Evidence is shown verbatim: do not escape <, > and & as \u003c etc.
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// -------------------------------------------------------------- Markdown

// mdText escapes untrusted text for use in Markdown prose or table cells.
func mdText(s string) string {
	s = ui.Sanitize(s)
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\', '`', '*', '_', '[', ']', '<', '>', '#', '|', '!', '{', '}', '~', '&':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// mdURLRe matches http(s) URLs in remediation text.
var mdURLRe = regexp.MustCompile(`https?://[A-Za-z0-9._~:/?#@!$&*+,;=%\-]+`)

// linkSpans splits s into alternating text and http(s) URL spans (URLs at
// odd indexes); trailing sentence punctuation is kept out of URLs.
func linkSpans(s string) []string {
	var spans []string
	last := 0
	for _, m := range mdURLRe.FindAllStringIndex(s, -1) {
		end := m[1]
		for end > m[0] && strings.ContainsRune(".,;:!?", rune(s[end-1])) {
			end--
		}
		if end-m[0] <= len("https://") {
			continue
		}
		spans = append(spans, s[last:m[0]], s[m[0]:end])
		last = end
	}
	return append(spans, s[last:])
}

// mdLinkify escapes s as Markdown text, turning http(s) URLs into autolinks.
func mdLinkify(s string) string {
	var b strings.Builder
	for i, span := range linkSpans(ui.Sanitize(s)) {
		if i%2 == 1 && !strings.ContainsAny(span, "<>") {
			b.WriteString("<" + span + ">")
			continue
		}
		b.WriteString(mdText(span))
	}
	return b.String()
}

// longestBacktickRun returns the length of the longest run of '`' in s.
func longestBacktickRun(s string) int {
	longest, cur := 0, 0
	for i := 0; i < len(s); i++ {
		if s[i] == '`' {
			cur++
			if cur > longest {
				longest = cur
			}
		} else {
			cur = 0
		}
	}
	return longest
}

// mdCode renders s as inline code that cannot be broken out of.
func mdCode(s string) string {
	s = ui.Sanitize(s)
	fence := strings.Repeat("`", longestBacktickRun(s)+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") || s == "" {
		s = " " + s + " "
	}
	return fence + s + fence
}

// mdCellCode is mdCode for GFM table cells, where "|" must be escaped even
// inside code spans.
func mdCellCode(s string) string {
	return strings.ReplaceAll(mdCode(s), "|", `\|`)
}

// mdFence renders s as a fenced code block whose fence is longer than any
// backtick run inside s.
func mdFence(s string) string {
	s = ui.Sanitize(s)
	n := longestBacktickRun(s) + 1
	if n < 3 {
		n = 3
	}
	fence := strings.Repeat("`", n)
	return fence + "text\n" + s + "\n" + fence + "\n"
}

func severityIcon(s Severity) string {
	switch s {
	case SeverityCritical:
		return "🔴"
	case SeverityWarning:
		return "🟡"
	default:
		return "🔵"
	}
}

func generateMarkdown(result *CheckResult, opts ReportOptions) string {
	var sb strings.Builder
	c, w, i := countSeverities(result.Findings)

	fmt.Fprintf(&sb, "# Security Report: %s\n\n", mdText(result.SkillName))
	status := "✅ **Passed**"
	if !Passed(result, opts.FailOn) {
		status = "❌ **Failed**"
	}
	fmt.Fprintf(&sb, "%s · %s\n\n", status, mdText(StatusDetail(result, opts.FailOn)))
	if src := opts.Source.String(); src != "" {
		fmt.Fprintf(&sb, "Source: %s  \n", mdCode(src))
	}
	fmt.Fprintf(&sb, "Generated %s by ASK %s · Showing %s and above\n\n",
		opts.GeneratedAt.Format("2006-01-02 15:04:05 MST"), mdText(opts.ToolVersion), strings.ToLower(string(opts.MinSeverity)))

	scope := scopeLine(result)
	if n := len(result.Suppressed); n > 0 && len(result.Findings) == 0 {
		scope += " · " + FormatCount(n) + " suppressed"
	}
	if result.Stats.FilesNotScanned > 0 {
		scope += " · " + CountNoun(result.Stats.FilesNotScanned, "file", "files") + " not content-scanned"
	}
	sb.WriteString("## Summary\n\n")
	if len(result.Findings) == 0 {
		// One success line instead of a table of zeros.
		sb.WriteString("✅ **No issues found** · " + scope + "\n\n")
	} else {
		sb.WriteString("| Severity | Count |\n")
		sb.WriteString("| :--- | ---: |\n")
		fmt.Fprintf(&sb, "| 🔴 Critical | %s |\n", FormatCount(c))
		fmt.Fprintf(&sb, "| 🟡 Warning | %s |\n", FormatCount(w))
		fmt.Fprintf(&sb, "| 🔵 Info | %s |\n", FormatCount(i))
		fmt.Fprintf(&sb, "| Suppressed | %s |\n\n", FormatCount(len(result.Suppressed)))
		sb.WriteString(scope + "\n\n")
	}

	if len(result.Errors) > 0 {
		sb.WriteString("## Scan errors\n\n")
		for _, e := range result.Errors {
			fmt.Fprintf(&sb, "- %s\n", mdText(e))
		}
		sb.WriteString("\n")
	}

	if len(result.Findings) > 0 {
		sb.WriteString("## Findings\n\n")
		for _, f := range sortedFindings(result.Findings) {
			fmt.Fprintf(&sb, "### %s %s\n\n", severityIcon(f.Severity), mdText(f.Description))
			fmt.Fprintf(&sb, "- **Rule:** %s (%s)\n", mdCode(f.RuleID), f.Severity)
			if f.Module != "" {
				fmt.Fprintf(&sb, "- **Module:** %s\n", mdText(f.Module))
			}
			fmt.Fprintf(&sb, "- **Location:** %s\n", mdCode(location(f)))
			if f.Remediation != "" {
				fmt.Fprintf(&sb, "- **Fix:** %s\n", mdLinkify(f.Remediation))
			}
			text, match := evidence(f)
			if match != "" && text != match {
				fmt.Fprintf(&sb, "- **Match:** %s\n", mdCode(match))
			}
			if text != "" {
				sb.WriteString("\n")
				sb.WriteString(mdFence(text))
			}
			sb.WriteString("\n")
		}
	}

	if len(result.Suppressed) > 0 {
		sb.WriteString("## Suppressed findings\n\n")
		sb.WriteString("| Severity | Rule | Location | Suppressed by | Reason |\n")
		sb.WriteString("| :--- | :--- | :--- | :--- | :--- |\n")
		for _, f := range sortedFindings(result.Suppressed) {
			kind, reason := "", ""
			if f.Suppression != nil {
				kind, reason = f.Suppression.Kind, f.Suppression.Reason
			}
			fmt.Fprintf(&sb, "| %s | %s | %s | %s | %s |\n",
				f.Severity, mdCellCode(f.RuleID), mdCellCode(location(f)), mdText(kind), mdText(reason))
		}
		sb.WriteString("\n")
	}
	return sb.String()
}
