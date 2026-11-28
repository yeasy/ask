// Package skill provides core skill manipulation, validation, and security checking logic.
package skill

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// ValidationError represents a validation issue with a SKILL.md file
type ValidationError struct {
	Field    string
	Message  string
	Severity Severity
	// Fix is a specific, human-readable remedy ("" when none applies).
	Fix string
}

// nameRegex validates the name field per Agent Skills spec
// - 1-64 chars, lowercase a-z and hyphens only
// - no leading/trailing/consecutive hyphens
var nameRegex = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// semverRegex matches semantic versions (https://semver.org), with an optional "v" prefix.
var semverRegex = regexp.MustCompile(`^v?(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

// IsValidSemver reports whether v is a semantic version such as 1.2.3, v1.2.3-rc.1 or 1.0.0+build.5.
func IsValidSemver(v string) bool {
	return semverRegex.MatchString(v)
}

// ValidateMeta validates the Meta struct against the Agent Skills specification
// https://agentskills.io/specification
func ValidateMeta(meta *Meta, dirName string) []ValidationError {
	var validationErrors []ValidationError

	// Validate name (required). All problems with the name share one root
	// cause, so they are reported as a single error; the directory-name
	// advisory only applies to an otherwise valid name.
	switch problems := nameProblems(meta.Name); {
	case meta.Name == "":
		fix := `Add a "name:" field (lowercase letters, digits and hyphens).`
		if s := suggestName(dirName); s != "" {
			fix = fmt.Sprintf("Add %q to the frontmatter.", "name: "+s)
		}
		validationErrors = append(validationErrors, ValidationError{
			Field:    "name",
			Message:  "name is required",
			Severity: SeverityCritical,
			Fix:      fix,
		})
	case len(problems) > 0:
		fix := "Use lowercase letters, digits and single hyphens only."
		if s := suggestName(meta.Name); s != "" {
			fix = fmt.Sprintf("Rename it, e.g. %q", "name: "+s)
			if dirName != "" && dirName != s {
				fix += ", and rename the directory to match."
			} else {
				fix += "."
			}
		}
		validationErrors = append(validationErrors, ValidationError{
			Field:    "name",
			Message:  fmt.Sprintf("name %q %s", meta.Name, joinAnd(problems)),
			Severity: SeverityCritical,
			Fix:      fix,
		})
	case dirName != "" && meta.Name != dirName:
		validationErrors = append(validationErrors, ValidationError{
			Field:    "name",
			Message:  fmt.Sprintf("name %q should match its directory name %q", meta.Name, dirName),
			Severity: SeverityWarning,
			Fix:      fmt.Sprintf("Rename the directory to %q, or set %q.", meta.Name, "name: "+dirName),
		})
	}

	// Validate description (required)
	if meta.Description == "" {
		validationErrors = append(validationErrors, ValidationError{
			Field:    "description",
			Message:  "description is required",
			Severity: SeverityCritical,
			Fix:      `Add a "description:" that says what the skill does and when an agent should use it.`,
		})
	} else if len(meta.Description) > 1024 {
		validationErrors = append(validationErrors, ValidationError{
			Field:    "description",
			Message:  fmt.Sprintf("description must be 1-1024 characters, got %d", len(meta.Description)),
			Severity: SeverityCritical,
			Fix:      "Shorten the description to 1024 characters or fewer; move details into the body of SKILL.md.",
		})
	}

	// Validate compatibility (optional, 1-500 chars if provided)
	if meta.Compatibility != "" && len(meta.Compatibility) > 500 {
		validationErrors = append(validationErrors, ValidationError{
			Field:    "compatibility",
			Message:  fmt.Sprintf("compatibility must be 1-500 characters, got %d", len(meta.Compatibility)),
			Severity: SeverityWarning,
			Fix:      "Shorten compatibility to 500 characters or fewer.",
		})
	}

	return validationErrors
}

// nameProblems lists what is wrong with a non-empty skill name, phrased to
// follow "name <value> " (e.g. "must be lowercase").
func nameProblems(name string) []string {
	if name == "" {
		return nil
	}
	var problems []string
	if len(name) > 64 {
		problems = append(problems, fmt.Sprintf("must be 1-64 characters (got %d)", len(name)))
	}
	upper, other := false, false
	for _, r := range name {
		switch {
		case unicode.IsUpper(r):
			upper = true
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-':
		default:
			other = true
		}
	}
	if upper {
		problems = append(problems, "must be lowercase")
	}
	if other {
		problems = append(problems, "may only contain letters a-z, digits and hyphens")
	}
	if strings.Contains(name, "--") {
		problems = append(problems, "must not contain consecutive hyphens (--)")
	}
	if strings.HasPrefix(name, "-") || strings.HasSuffix(name, "-") {
		problems = append(problems, "must not start or end with a hyphen")
	}
	return problems
}

// suggestName derives a valid skill name from s ("Ahrefs Automation" ->
// "ahrefs-automation"), or "" if nothing usable remains.
func suggestName(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
			if b.Len() >= 64 {
				break
			}
			continue
		}
		dash = true
	}
	out := strings.Trim(b.String(), "-")
	if !nameRegex.MatchString(out) {
		return ""
	}
	return out
}

// joinAnd joins items as "a", "a and b" or "a, b and c".
func joinAnd(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}
