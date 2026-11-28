package skill

import (
	"encoding/json"
	"net/url"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// SARIF 2.1.0 output (https://docs.oasis-open.org/sarif/sarif/v2.1.0/).
// Field names follow the specification; optional members are omitted when empty.

const sarifSchemaURI = "https://docs.oasis-open.org/sarif/sarif/v2.1.0/errata01/os/schemas/sarif-schema-2.1.0.json"

// SARIFReport represents a SARIF v2.1.0 log.
type SARIFReport struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []SARIFRun `json:"runs"`
}

// SARIFRun represents a single run in a SARIF report.
type SARIFRun struct {
	Tool        SARIFTool         `json:"tool"`
	Invocations []SARIFInvocation `json:"invocations,omitempty"`
	Results     []SARIFResult     `json:"results"`
	ColumnKind  string            `json:"columnKind,omitempty"`
}

// SARIFTool represents the tool that produced the SARIF report.
type SARIFTool struct {
	Driver SARIFDriver `json:"driver"`
}

// SARIFDriver represents the driver (scanner) information.
type SARIFDriver struct {
	Name            string      `json:"name"`
	FullName        string      `json:"fullName,omitempty"`
	Version         string      `json:"version"`
	SemanticVersion string      `json:"semanticVersion,omitempty"`
	InformationURI  string      `json:"informationUri,omitempty"`
	Rules           []SARIFRule `json:"rules"`
}

// SARIFRule represents a reportingDescriptor (rule metadata).
type SARIFRule struct {
	ID               string             `json:"id"`
	Name             string             `json:"name,omitempty"`
	ShortDescription SARIFMessage       `json:"shortDescription"`
	FullDescription  *SARIFMessage      `json:"fullDescription,omitempty"`
	Help             *SARIFMultiformat  `json:"help,omitempty"`
	HelpURI          string             `json:"helpUri,omitempty"`
	DefaultConfig    SARIFRuleConfig    `json:"defaultConfiguration"`
	Properties       *SARIFRuleProperty `json:"properties,omitempty"`
}

// SARIFRuleConfig represents the default configuration for a rule.
type SARIFRuleConfig struct {
	Level string `json:"level"`
}

// SARIFRuleProperty carries GitHub code-scanning properties.
type SARIFRuleProperty struct {
	Tags             []string `json:"tags,omitempty"`
	Precision        string   `json:"precision,omitempty"`
	SecuritySeverity string   `json:"security-severity,omitempty"`
}

// SARIFMessage represents a plain-text message.
type SARIFMessage struct {
	Text string `json:"text"`
}

// SARIFMultiformat is a message with text and markdown variants.
type SARIFMultiformat struct {
	Text     string `json:"text"`
	Markdown string `json:"markdown,omitempty"`
}

// SARIFResult represents a single finding result.
type SARIFResult struct {
	RuleID              string             `json:"ruleId"`
	RuleIndex           int                `json:"ruleIndex"`
	Level               string             `json:"level"`
	Message             SARIFMessage       `json:"message"`
	Locations           []SARIFLocation    `json:"locations,omitempty"`
	PartialFingerprints map[string]string  `json:"partialFingerprints,omitempty"`
	Suppressions        []SARIFSuppression `json:"suppressions,omitempty"`
	Properties          map[string]string  `json:"properties,omitempty"`
}

// SARIFSuppression records why a result is suppressed.
type SARIFSuppression struct {
	Kind          string `json:"kind"` // "inSource" or "external"
	Justification string `json:"justification,omitempty"`
}

// SARIFLocation represents the location of a finding.
type SARIFLocation struct {
	PhysicalLocation SARIFPhysicalLocation `json:"physicalLocation"`
}

// SARIFPhysicalLocation represents the physical file location.
type SARIFPhysicalLocation struct {
	ArtifactLocation SARIFArtifactLocation `json:"artifactLocation"`
	Region           *SARIFRegion          `json:"region,omitempty"`
}

// SARIFArtifactLocation represents the artifact (file) URI.
type SARIFArtifactLocation struct {
	URI       string `json:"uri"`
	URIBaseID string `json:"uriBaseId,omitempty"`
}

// SARIFRegion represents a region within a file.
type SARIFRegion struct {
	StartLine int           `json:"startLine"`
	Snippet   *SARIFMessage `json:"snippet,omitempty"`
}

// SARIFInvocation describes the scan run.
type SARIFInvocation struct {
	ExecutionSuccessful        bool                `json:"executionSuccessful"`
	ToolExecutionNotifications []SARIFNotification `json:"toolExecutionNotifications,omitempty"`
}

// SARIFNotification is a tool execution message.
type SARIFNotification struct {
	Level   string       `json:"level"`
	Message SARIFMessage `json:"message"`
}

func sarifLevel(s Severity) string {
	switch s {
	case SeverityCritical:
		return "error"
	case SeverityWarning:
		return "warning"
	default:
		return "note"
	}
}

func sarifSecuritySeverity(s Severity) string {
	switch s {
	case SeverityCritical:
		return "9.0"
	case SeverityWarning:
		return "6.0"
	default:
		return "2.0"
	}
}

// ruleName converts "SECRET-AWS-KEY" to "SecretAwsKey".
func ruleName(id string) string {
	var b strings.Builder
	for _, part := range strings.FieldsFunc(id, func(r rune) bool { return r == '-' || r == '_' }) {
		lower := strings.ToLower(part)
		for i, r := range lower {
			if i == 0 {
				b.WriteRune(unicode.ToUpper(r))
			} else {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// sarifURI converts a relative path into a relative URI reference.
func sarifURI(p string) string {
	u := url.URL{Path: filepath.ToSlash(p)}
	return u.String()
}

func generateSARIF(result *CheckResult, opts ReportOptions) (string, error) {
	all := append(sortedFindings(result.Findings), sortedFindings(result.Suppressed)...)

	// Rule descriptors for every rule referenced by a result.
	ruleIndex := make(map[string]int)
	var ids []string
	firstFinding := make(map[string]Finding)
	for _, f := range all {
		if _, ok := firstFinding[f.RuleID]; !ok {
			firstFinding[f.RuleID] = f
			ids = append(ids, f.RuleID)
		}
	}
	sort.Strings(ids)
	rules := make([]SARIFRule, 0, len(ids))
	for i, id := range ids {
		ruleIndex[id] = i
		f := firstFinding[id]
		info, builtin := LookupRule(id)
		if !builtin {
			info = RuleInfo{ID: id, Severity: f.Severity, Category: f.Category, Description: f.Description, Remediation: f.Remediation}
		}
		tags := []string{"security"}
		if info.Category == CategoryFormat {
			tags = []string{"quality"}
		}
		if info.Category != "" {
			tags = append(tags, info.Category)
		}
		precision := "medium"
		if info.Severity == SeverityCritical {
			precision = "high"
		}
		r := SARIFRule{
			ID:               id,
			Name:             ruleName(id),
			ShortDescription: SARIFMessage{Text: info.Description},
			DefaultConfig:    SARIFRuleConfig{Level: sarifLevel(info.Severity)},
			Properties: &SARIFRuleProperty{
				Tags:             tags,
				Precision:        precision,
				SecuritySeverity: sarifSecuritySeverity(info.Severity),
			},
		}
		if info.Remediation != "" {
			r.FullDescription = &SARIFMessage{Text: info.Description + ". " + info.Remediation}
			r.Help = &SARIFMultiformat{Text: info.Remediation, Markdown: "**" + info.Description + "**\n\n" + info.Remediation}
		}
		if builtin {
			r.HelpURI = RuleHelpURI(id)
		}
		rules = append(rules, r)
	}

	results := make([]SARIFResult, 0, len(all))
	for _, f := range all {
		msg := f.Description
		if f.Remediation != "" {
			msg += ". " + f.Remediation
		}
		sr := SARIFResult{
			RuleID:              f.RuleID,
			RuleIndex:           ruleIndex[f.RuleID],
			Level:               sarifLevel(f.Severity),
			Message:             SARIFMessage{Text: msg},
			PartialFingerprints: map[string]string{"askFindingHash/v1": f.Fingerprint()},
		}
		file := f.File
		if file == "" {
			file = "SKILL.md"
		}
		if opts.PathPrefix != "" {
			file = path.Join(filepath.ToSlash(opts.PathPrefix), filepath.ToSlash(file))
		}
		loc := SARIFLocation{PhysicalLocation: SARIFPhysicalLocation{
			ArtifactLocation: SARIFArtifactLocation{URI: sarifURI(file), URIBaseID: "%SRCROOT%"},
		}}
		if f.Line > 0 {
			loc.PhysicalLocation.Region = &SARIFRegion{StartLine: f.Line}
			if text, _ := evidence(f); text != "" {
				loc.PhysicalLocation.Region.Snippet = &SARIFMessage{Text: text}
			}
		}
		sr.Locations = []SARIFLocation{loc}
		props := map[string]string{}
		if f.Category != "" {
			props["category"] = f.Category
		}
		if f.Module != "" {
			props["module"] = f.Module
		}
		if len(props) > 0 {
			sr.Properties = props
		}
		if f.Suppression != nil {
			kind := "external"
			if f.Suppression.Kind == SuppressedByInline {
				kind = "inSource"
			}
			just := f.Suppression.Reason
			if f.Suppression.Source != "" {
				just += " (" + f.Suppression.Source + ")"
			}
			sr.Suppressions = []SARIFSuppression{{Kind: kind, Justification: just}}
		}
		results = append(results, sr)
	}

	inv := SARIFInvocation{ExecutionSuccessful: len(result.Errors) == 0}
	for _, e := range result.Errors {
		inv.ToolExecutionNotifications = append(inv.ToolExecutionNotifications,
			SARIFNotification{Level: "error", Message: SARIFMessage{Text: e}})
	}

	report := SARIFReport{
		Schema:  sarifSchemaURI,
		Version: "2.1.0",
		Runs: []SARIFRun{{
			Tool: SARIFTool{Driver: SARIFDriver{
				Name:            "ask",
				FullName:        "ASK (Agent Skills Kit) security scanner",
				Version:         opts.ToolVersion,
				SemanticVersion: semanticVersion(opts.ToolVersion),
				InformationURI:  "https://github.com/yeasy/ask",
				Rules:           rules,
			}},
			Invocations: []SARIFInvocation{inv},
			Results:     results,
			ColumnKind:  "unicodeCodePoints",
		}},
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func semanticVersion(v string) string {
	v = strings.TrimPrefix(v, "v")
	if IsValidSemver(v) {
		return v
	}
	return ""
}
