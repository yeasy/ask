package cmd

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/yeasy/ask/internal/installer"
)

// installJSONSchemaVersion versions the `ask skill install --json` document.
// Fields and codes are only ever added within a version.
const installJSONSchemaVersion = "1"

// Install outcome statuses in the JSON document.
const (
	installStatusInstalled = "installed"
	installStatusUpdated   = "updated"
	installStatusUnchanged = "unchanged"
	installStatusFailed    = "failed"
)

// installJSONDoc is the document `ask skill install --json` prints on stdout.
type installJSONDoc struct {
	SchemaVersion string `json:"schema_version"`
	// OK is true when every skill was installed or already installed (the
	// command exits 0).
	OK      bool                `json:"ok"`
	Skills  []installJSONSkill  `json:"skills"`
	Summary installJSONSummary  `json:"summary"`
	Error   *installJSONProblem `json:"error,omitempty"` // a failure not tied to one skill
}

// installJSONSkill is the outcome of one requested skill.
type installJSONSkill struct {
	Input    string             `json:"input,omitempty"` // the argument as given (or the ask.lock name on restore)
	Name     string             `json:"name,omitempty"`  // installed skill name, when known
	Status   string             `json:"status"`          // installed | updated | unchanged | failed
	Code     string             `json:"code,omitempty"`  // already_installed for unchanged; an error code for failed
	Message  string             `json:"message"`
	Grade    string             `json:"grade,omitempty"`
	Score    *float64           `json:"score,omitempty"`
	Blockers []string           `json:"blockers,omitempty"`
	Warnings []string           `json:"warnings,omitempty"` // security warnings, one per rule
	Source   *installJSONSource `json:"source,omitempty"`
}

type installJSONSource struct {
	Type   string `json:"type"` // git | local
	URL    string `json:"url"`
	Path   string `json:"path,omitempty"`
	Ref    string `json:"ref,omitempty"`
	Commit string `json:"commit,omitempty"`
}

type installJSONSummary struct {
	Installed int `json:"installed"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
	Failed    int `json:"failed"`
}

type installJSONProblem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// installReport collects install outcomes for --json. A nil report (no
// --json) ignores every call, so callers report unconditionally.
//
// While a report is active, os.Stdout is redirected to stderr: the human
// progress and result lines keep appearing (on stderr) and stdout carries
// nothing but the JSON document, written by flush.
type installReport struct {
	stdout *os.File
	doc    installJSONDoc
}

// newInstallReport starts collecting (when enabled) and redirects human
// output to stderr.
func newInstallReport(enabled bool) *installReport {
	if !enabled {
		return nil
	}
	r := &installReport{stdout: os.Stdout, doc: installJSONDoc{SchemaVersion: installJSONSchemaVersion, Skills: []installJSONSkill{}}}
	os.Stdout = os.Stderr
	return r
}

// fail records a skill that failed before reaching the installer.
func (r *installReport) fail(input, name string, err error) {
	if r == nil {
		return
	}
	r.add(installJSONSkill{Input: input, Name: name, Status: installStatusFailed, Code: installer.ErrorCode(err), Message: err.Error()})
}

// failCode records a pre-installer failure with an explicit code.
func (r *installReport) failCode(input, name, code, message string) {
	if r == nil {
		return
	}
	r.add(installJSONSkill{Input: input, Name: name, Status: installStatusFailed, Code: code, Message: message})
}

// problem records a failure of the whole command (no skill was attempted).
func (r *installReport) problem(code, message string) {
	if r == nil || r.doc.Error != nil {
		return
	}
	r.doc.Error = &installJSONProblem{Code: code, Message: message}
}

// outcomes records the installer's results.
func (r *installReport) outcomes(outcomes []installer.Outcome) {
	if r == nil {
		return
	}
	for _, o := range outcomes {
		r.add(outcomeJSON(o))
	}
}

func (r *installReport) add(s installJSONSkill) {
	r.doc.Skills = append(r.doc.Skills, s)
	switch s.Status {
	case installStatusInstalled:
		r.doc.Summary.Installed++
	case installStatusUpdated:
		r.doc.Summary.Updated++
	case installStatusUnchanged:
		r.doc.Summary.Unchanged++
	default:
		r.doc.Summary.Failed++
	}
}

// flush restores stdout and prints the document. exitCode is the code the
// command is about to exit with.
func (r *installReport) flush(exitCode int) {
	if r == nil {
		return
	}
	os.Stdout = r.stdout
	if exitCode != 0 && r.doc.Summary.Failed == 0 && r.doc.Error == nil {
		r.doc.Error = &installJSONProblem{Code: installer.CodeFailed, Message: "the command failed; see stderr for details"}
	}
	r.doc.OK = exitCode == 0
	enc := json.NewEncoder(r.stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r.doc); err != nil {
		fmt.Fprintf(os.Stderr, "Error encoding JSON: %v\n", err)
	}
}

// outcomeJSON converts one installer outcome.
func outcomeJSON(o installer.Outcome) installJSONSkill {
	s := installJSONSkill{Input: o.Request.Input, Name: o.Request.Name}
	if s.Name == "" {
		s.Name = o.Request.Source.Name
	}
	src := o.Request.Source
	commit := o.Request.Commit
	if o.Err != nil {
		s.Status, s.Code, s.Message = installStatusFailed, installer.ErrorCode(o.Err), o.Err.Error()
		if t := installer.TrustReportOf(o.Err); t != nil {
			score := t.Score
			s.Grade, s.Score, s.Blockers, s.Warnings = t.Grade, &score, t.Blockers, t.Warnings
		}
	} else if res := o.Result; res != nil {
		s.Name, src, commit = res.Name, res.Source, res.Commit
		s.Grade, s.Score, s.Warnings = res.Grade, res.Score, res.Warnings
		if s.Grade == "?" { // --allow-untrusted and the score could not be computed
			s.Grade = ""
		}
		switch res.Status {
		case installer.StatusUnchanged:
			s.Status, s.Code = installStatusUnchanged, installer.CodeAlreadyInstalled
			s.Message = fmt.Sprintf("%s is already installed (%s)", res.Name, shortCommit(res.Commit))
		case installer.StatusUpdated:
			s.Status, s.Message = installStatusUpdated, "Updated "+res.Name
		default:
			s.Status, s.Message = installStatusInstalled, "Installed "+res.Name
		}
	}
	if src.URL != "" {
		js := &installJSONSource{Type: "git", URL: src.URL, Path: src.Path, Ref: src.Ref, Commit: commit}
		if src.IsLocal() {
			js.Type, js.Commit = "local", ""
		}
		s.Source = js
	}
	return s
}
