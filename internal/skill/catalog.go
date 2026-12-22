package skill

import (
	"sort"
	"strings"
)

// RuleInfo is the metadata of a built-in check (regex rule or structural check).
type RuleInfo struct {
	ID          string   `json:"id"`
	Severity    Severity `json:"severity"`
	Category    string   `json:"category"`
	Description string   `json:"description"`
	Remediation string   `json:"remediation"`
}

const formatRemediation = "Fix SKILL.md per the Agent Skills specification (https://agentskills.io/specification)."

// formatSpecHint follows a specific SKILL.md fix.
const formatSpecHint = "See https://agentskills.io/specification."

// structuralChecks are built-in checks that are not line regexes.
var structuralChecks = []RuleInfo{
	{"SKILL-FORMAT-MISSING", SeverityWarning, CategoryFormat, "SKILL.md not found (or is not a regular file)", formatRemediation},
	{"SKILL-FORMAT-FRONTMATTER", SeverityWarning, CategoryFormat, "SKILL.md frontmatter is invalid", formatRemediation},
	{"SKILL-FORMAT-NAME", SeverityWarning, CategoryFormat, "SKILL.md name is missing or invalid", formatRemediation},
	{"SKILL-FORMAT-DESCRIPTION", SeverityWarning, CategoryFormat, "SKILL.md description is missing or too long", formatRemediation},
	{"SKILL-FORMAT-COMPATIBILITY", SeverityInfo, CategoryFormat, "SKILL.md compatibility field is too long", formatRemediation},

	{"FILE-SUSPICIOUS-EXT", SeverityWarning, CategoryFile, "Compiled or executable file type", "Ship source code instead of binaries so the skill can be reviewed."},
	{"FILE-EXT-MISMATCH", SeverityWarning, CategoryFile, "File content does not match its extension", "Rename the file to reflect its real type; disguised files are a common way to hide payloads."},
	{"FILE-EXECUTABLE-BINARY", SeverityWarning, CategoryFile, "Compiled executable or bytecode cannot be reviewed", "Ship source code and build instructions instead of prebuilt binaries."},
	{"FILE-DISGUISED-BINARY", SeverityCritical, CategoryFile, "Executable disguised with a data-file extension", "Remove the file. Executables hidden behind data extensions are a strong malware indicator."},
	{"FILE-ARCHIVE", SeverityInfo, CategoryFile, "Archive inside the skill; its contents are not scanned", "Prefer shipping extracted, reviewable files instead of archives."},
	{"FILE-SYMLINK", SeverityInfo, CategoryFile, "Symlink inside the skill (its target is scanned separately)", "No action needed if the link is intentional."},
	{"FILE-SYMLINK-ESCAPE", SeverityWarning, CategoryFile, "Symlink points outside the skill directory (target not scanned)", "Replace the link with the file content, or keep links inside the skill."},
	{"FILE-SYMLINK-SENSITIVE", SeverityCritical, CategoryFile, "Symlink points to a credential or system file outside the skill", "Remove the link. An agent reading this file would read the user's secrets."},
	{"FILE-LARGE-BINARY", SeverityWarning, CategoryFile, "Large binary file was not scanned", "Avoid shipping large opaque blobs in a skill; download them from a verified source at runtime instead."},
	{"FILE-SPECIAL", SeverityWarning, CategoryFile, "Special file (FIFO, socket or device) inside the skill", "Skills should only contain regular files and directories."},
	{"FILE-NUL-BYTES", SeverityWarning, CategoryObfuscation, "Text file contains NUL bytes (scanned with the NULs removed)", "Remove the NUL bytes; they are used to make scanners treat a script or document as binary."},
	{"FILE-APPENDED-DATA", SeverityWarning, CategoryObfuscation, "Data appended after the end of an image or archive (scanned)", "Remove the trailing data; payloads hidden after an image or archive are a common smuggling technique."},
	{"FILE-NESTED-GIT", SeverityWarning, CategoryFile, "Nested .git directory inside the skill (its content is scanned)", "Remove the nested repository metadata; .git directories can hide hooks and payloads from casual review."},

	{"CMD-DOWNLOAD-EXEC", SeverityWarning, CategoryExecution, "A downloaded file is executed without checksum or signature verification", "Pin the download to a version, verify its checksum or signature (e.g. sha256sum -c) before running it, or vendor the script into the skill."},

	{"CMD-REMOTE-CODE", SeverityCritical, CategoryExecution, "A script executes code it downloads", "Whoever controls the address controls the user's machine, and the code can change after review. Ship the code with the skill."},

	{"SCAN-UNREADABLE", SeverityCritical, CategoryScan, "File or directory could not be read and was not scanned", "Make the file readable or remove it; unreadable content cannot be reviewed."},
	{"SCAN-INCOMPLETE", SeverityCritical, CategoryScan, "The scan did not finish within its time limit; remaining content was not scanned", "Remove large or generated content from the skill, or raise the limit with --timeout."},
	{"SCAN-BUDGET-EXCEEDED", SeverityCritical, CategoryScan, "Skill content exceeds the scan budget; some files were not fully scanned", "Remove large or generated files from the skill so its full content can be reviewed."},
	{"SCAN-FILE-LIMIT", SeverityCritical, CategoryScan, "Skill contains too many files; the remaining files were not scanned", "Remove unnecessary files (e.g. vendored dependencies) so the whole skill can be reviewed."},
	{"SCAN-FINDINGS-TRUNCATED", SeverityInfo, CategoryScan, "Additional matches of a rule in a file were not listed (the finding carries the highest severity of the omitted matches)", "Fix the listed occurrences; the remaining ones follow the same pattern."},
	{"CONFIG-BUNDLED-INVALID", SeverityWarning, CategoryScan, "Bundled .askcheck.yaml could not be parsed and was ignored", "Fix or remove the .askcheck.yaml shipped with the skill."},
	{"CONFIG-BUNDLED-RESTRICTED", SeverityInfo, CategoryScan, "Bundled .askcheck.yaml may only add rules and silence INFO rules; some settings were not honored", "Put suppressions in a trusted config outside the skill (--config or ~/.ask/askcheck.yaml)."},
	{"CONFIG-PROJECT-RESTRICTED", SeverityWarning, CategoryScan, "Project .askcheck.yaml tried to suppress a CRITICAL finding or enable a trusted-only setting; it was not honored", "Project configs may only suppress INFO and WARNING findings. Suppress CRITICAL findings in a config passed with --config or in ~/.ask/askcheck.yaml."},
	{"CONFIG-RULE-REJECTED", SeverityWarning, CategoryScan, "A custom rule in a bundled .askcheck.yaml was rejected (ID collides with a built-in rule, or the pattern is too complex)", "Give custom rules a CUSTOM- ID that does not shadow a built-in rule and keep patterns simple, with a literal of at least 3 characters."},
}

var catalogIndex = func() map[string]RuleInfo {
	m := make(map[string]RuleInfo, len(defaultRules)+len(structuralChecks))
	for _, r := range defaultRules {
		m[r.ID] = RuleInfo{ID: r.ID, Severity: r.Severity, Category: r.Category, Description: r.Description, Remediation: r.Remediation}
	}
	for _, r := range structuralChecks {
		m[r.ID] = r
	}
	return m
}()

// BuiltinRules returns metadata for every built-in check, sorted by ID.
func BuiltinRules() []RuleInfo {
	out := make([]RuleInfo, 0, len(catalogIndex))
	for _, r := range catalogIndex {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// LookupRule returns metadata for a built-in rule ID.
func LookupRule(id string) (RuleInfo, bool) {
	r, ok := catalogIndex[strings.ToUpper(id)]
	return r, ok
}

// builtinFinding creates a finding for a structural check from the catalog.
// desc overrides the catalog description when non-empty.
func builtinFinding(id, file string, line int, match, desc string) Finding {
	info := catalogIndex[id]
	if desc == "" {
		desc = info.Description
	}
	return Finding{
		RuleID:      id,
		Severity:    info.Severity,
		Category:    info.Category,
		Description: desc,
		Remediation: info.Remediation,
		File:        file,
		Line:        line,
		Match:       match,
	}
}
