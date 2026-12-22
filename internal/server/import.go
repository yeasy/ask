package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/skill"
)

// Import error codes returned in the "code" field of a failed import, so the
// UI can present each outcome appropriately.
const (
	importCodeAlreadyInstalled = "already_installed"
	importCodeConflict         = "conflict"
	importCodeTrustBlocked     = "trust_blocked"
	importCodeNotASkill        = "not_a_skill"
	importCodeInvalidName      = "invalid_name"
	importCodePolicy           = "policy_blocked"
)

// Outcome statuses and codes of `ask skill install --json` (documented in
// docs/commands.md; see internal/installer/errors.go for the codes).
const (
	cliStatusInstalled = "installed"
	cliStatusUpdated   = "updated"
	cliStatusUnchanged = "unchanged"

	cliCodeConflict             = "conflict"
	cliCodeLocalModifications   = "local_modifications"
	cliCodeTrustBlocked         = "trust_blocked"
	cliCodeNotASkill            = "not_a_skill"
	cliCodeInvalidName          = "invalid_name"
	cliCodePolicyBlocked        = "policy_blocked"
	cliCodeConfirmationRequired = "confirmation_required"
)

// cliInstallDoc is the part of the `ask skill install --json` document the
// server uses.
type cliInstallDoc struct {
	Skills []cliInstallOutcome `json:"skills"`
	Error  *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// cliInstallOutcome is one skill's outcome in the install document.
type cliInstallOutcome struct {
	Name     string   `json:"name"`
	Status   string   `json:"status"`
	Code     string   `json:"code"`
	Message  string   `json:"message"`
	Grade    string   `json:"grade"`
	Score    *float64 `json:"score"`
	Blockers []string `json:"blockers"`
	Warnings []string `json:"warnings"`
}

// parseInstallDoc returns the outcome of the single skill a server request
// installs: the first skill entry, or the command-level error when no skill
// was attempted. ok is false when stdout is not an install document.
func parseInstallDoc(stdout []byte) (cliInstallOutcome, bool) {
	var doc cliInstallDoc
	if err := json.Unmarshal(stdout, &doc); err != nil {
		return cliInstallOutcome{}, false
	}
	switch {
	case len(doc.Skills) > 0:
		return doc.Skills[0], true
	case doc.Error != nil:
		return cliInstallOutcome{Status: "failed", Code: doc.Error.Code, Message: doc.Error.Message}, true
	}
	return cliInstallOutcome{}, false
}

// maxImportBlockers bounds how many trust-gate blockers or warnings are returned.
const maxImportBlockers = 3

// isSafeSkillDirName reports whether name can be used as a single directory
// name inside a skills directory.
func isSafeSkillDirName(name string) bool {
	return !strings.HasPrefix(name, ".") && isSlugSegment(name)
}

// importError is the JSON body of a failed import. Error is a short title;
// Detail a concise, sanitized explanation. Grade, Score and Blockers are set
// when the trust gate refused the skill.
type importError struct {
	Error    string   `json:"error"`
	Code     string   `json:"code,omitempty"`
	Name     string   `json:"name,omitempty"`
	Detail   string   `json:"detail,omitempty"`
	Grade    string   `json:"grade,omitempty"`
	Score    *float64 `json:"score,omitempty"`
	Blockers []string `json:"blockers,omitempty"`
	More     int      `json:"more_blockers,omitempty"`
}

func writeImportError(w http.ResponseWriter, status int, body importError) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// handleSkillImport installs a local skill folder (found with Scan) through
// the regular installer, `ask skill install --json -- <dir>` (the outcome is
// read from its JSON report, never from its human output), exactly like a remote
// install: the files are scored by the trust gate, installed atomically into
// the central store, linked into the enabled agent directories, and recorded
// in ask.yaml and in ask.lock (source: local).
func (s *Server) handleSkillImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limitRequestBody(w, r)
	if !requireJSONContentType(w, r) {
		return
	}

	var req struct {
		SrcPath string `json:"src_path"`
		Name    string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if req.SrcPath == "" {
		jsonError(w, "Source path is required", http.StatusBadRequest)
		return
	}
	if req.Name != "" {
		// The skill name comes from the folder / SKILL.md; the installer has
		// no rename option, so refuse rather than silently ignoring it.
		jsonError(w, "Renaming a skill on import is not supported; rename the folder instead", http.StatusBadRequest)
		return
	}
	if strings.HasPrefix(req.SrcPath, "-") {
		jsonError(w, "Invalid source path", http.StatusBadRequest)
		return
	}

	root := s.ProjectRoot()
	src, err := sanitizeAndRestrictPath(req.SrcPath, root)
	if err != nil {
		log.Printf("path validation failed: %v", err)
		jsonError(w, "Invalid source path: it must be inside your home or project directory", http.StatusBadRequest)
		return
	}
	if info, err := os.Stat(src); err != nil || !info.IsDir() {
		jsonError(w, "Source path is not an existing directory", http.StatusBadRequest)
		return
	}

	display := importDisplayName(src)
	if !skill.FindSkillMD(src) {
		writeImportError(w, http.StatusUnprocessableEntity, importError{
			Error:  fmt.Sprintf("%s is not a skill", filepath.Base(src)),
			Code:   importCodeNotASkill,
			Detail: "The folder has no SKILL.md file.",
		})
		return
	}
	cfg, _, err := loadProjectConfig(root)
	if err != nil {
		def := config.DefaultConfig()
		cfg = &def
	}
	if dir := projectSkillsDirContaining(root, cfg, src); dir != "" {
		writeImportError(w, http.StatusConflict, importError{
			Error:  fmt.Sprintf("%s is already part of this project", display),
			Code:   importCodeAlreadyInstalled,
			Name:   display,
			Detail: fmt.Sprintf("The folder is inside the project's skills directory (%s).", dir),
		})
		return
	}

	extendWriteDeadline(w)
	stdout, _, runErr := runCLIJSON(r, root, "skill", "install", "--json", "--", src)
	o, ok := parseInstallDoc(stdout)
	if !ok {
		if runErr == nil {
			runErr = &cliError{Err: errors.New("no install report"), Detail: "The installer did not report an outcome."}
		}
		writeCLIError(w, fmt.Sprintf("Failed to import %s", display), runErr)
		return
	}
	name := display
	if o.Name != "" && isSafeSkillDirName(o.Name) {
		name = o.Name
	}

	switch o.Status {
	case cliStatusUnchanged:
		writeImportError(w, http.StatusConflict, importError{
			Error:  fmt.Sprintf("%s is already installed from this folder", name),
			Code:   importCodeAlreadyInstalled,
			Name:   name,
			Detail: fmt.Sprintf("Nothing was changed. To pick up edits to the folder, uninstall %s, then import it again.", name),
		})
	case cliStatusInstalled, cliStatusUpdated:
		resp := map[string]any{
			"status":  "success",
			"name":    name,
			"message": fmt.Sprintf("Imported %s", name),
		}
		addWarnings(resp, o)
		if isGrade(o.Grade) {
			resp["grade"] = o.Grade
		}
		jsonResponse(w, resp)
	default:
		if runErr == nil {
			runErr = &cliError{Err: errors.New(o.Message)}
		}
		s.writeImportFailure(w, src, display, o, runErr)
	}
}

// isGrade reports whether g is a trust grade letter.
func isGrade(g string) bool {
	return len(g) == 1 && g[0] >= 'A' && g[0] <= 'F'
}

// projectSkillsDirContaining returns the project-relative skills directory
// (central store or a project-local agent directory) that contains src, or "".
// Such folders are already installed; importing them would only conflict.
func projectSkillsDirContaining(root string, cfg *config.Config, src string) string {
	realRoot := realPath(root)
	dirs := []string{config.StoreDir(root)}
	for _, t := range cfg.GetToolTargets() {
		dirs = append(dirs, t.SkillsDir)
	}
	for _, d := range dirs {
		abs := realPath(resolveIn(root, d))
		if !isWithin(abs, realRoot) || abs == realRoot {
			continue
		}
		if isWithin(src, abs) {
			if rel, err := filepath.Rel(realRoot, abs); err == nil {
				return filepath.ToSlash(rel)
			}
			return abs
		}
	}
	return ""
}

// importDisplayName is the skill's name from SKILL.md, or the folder name.
func importDisplayName(src string) string {
	if meta, err := skill.ParseSkillMD(src); err == nil && meta != nil && isSafeSkillDirName(meta.Name) {
		return meta.Name
	}
	return filepath.Base(src)
}

// conciseReason keeps the first clause of an installer message, dropping the
// CLI-specific advice that follows "; " (flags such as --force), and makes it
// a sentence.
func conciseReason(reason string) string {
	if i := strings.Index(reason, "; "); i > 0 {
		reason = reason[:i]
	}
	reason = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(reason), "."))
	if reason == "" {
		return ""
	}
	if len(reason) > errorDetailChars {
		reason = truncateRunes(reason, errorDetailChars) + "…"
	}
	r := []rune(reason)
	return string(unicode.ToUpper(r[0])) + string(r[1:]) + "."
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// writeImportFailure maps a failed `ask skill install --json` outcome to an
// HTTP response by its code: trust gate refusals and invalid folders are 422,
// conflicts with installed skills 409, enterprise policy 403, anything else
// 500.
func (s *Server) writeImportFailure(w http.ResponseWriter, src, display string, o cliInstallOutcome, runErr error) {
	reason := strings.TrimSpace(sanitizeOutput(o.Message))
	if reason == "" {
		writeCLIError(w, fmt.Sprintf("Failed to import %s", display), runErr)
		return
	}
	switch o.Code {
	case cliCodeTrustBlocked:
		body := importError{
			Error:  fmt.Sprintf("%s was blocked by the trust check", display),
			Code:   importCodeTrustBlocked,
			Name:   display,
			Detail: conciseReason(reason),
		}
		addTrustReport(&body, o)
		if body.Grade != "" {
			body.Error = fmt.Sprintf("%s was blocked by the trust check (grade %s)", display, body.Grade)
		}
		writeImportError(w, http.StatusUnprocessableEntity, body)

	case cliCodeNotASkill:
		writeImportError(w, http.StatusUnprocessableEntity, importError{
			Error:  fmt.Sprintf("%s is not a skill", filepath.Base(src)),
			Code:   importCodeNotASkill,
			Detail: conciseReason(reason),
		})

	case cliCodeInvalidName:
		writeImportError(w, http.StatusUnprocessableEntity, importError{
			Error:  fmt.Sprintf("%s has an invalid skill name", filepath.Base(src)),
			Code:   importCodeInvalidName,
			Detail: conciseReason(reason) + " Rename the folder or the name in SKILL.md.",
		})

	case cliCodePolicyBlocked:
		writeImportError(w, http.StatusForbidden, importError{
			Error:  fmt.Sprintf("Importing %s is not allowed by policy", display),
			Code:   importCodePolicy,
			Detail: conciseReason(reason),
		})

	case cliCodeConflict, cliCodeLocalModifications:
		writeImportError(w, http.StatusConflict, importError{
			Error:  fmt.Sprintf("%s conflicts with an installed skill", display),
			Code:   importCodeConflict,
			Name:   display,
			Detail: conciseReason(reason),
		})

	default:
		writeImportError(w, http.StatusInternalServerError, importError{
			Error:  fmt.Sprintf("Failed to import %s", display),
			Detail: conciseReason(reason),
		})
	}
}

// addWarnings adds the top security warnings of an installed skill to a
// success response.
func addWarnings(resp map[string]any, o cliInstallOutcome) {
	shown := make([]string, 0, maxImportBlockers)
	for _, w := range o.Warnings[:min(len(o.Warnings), maxImportBlockers)] {
		shown = append(shown, truncateRunes(sanitizeOutput(w), 200))
	}
	if len(shown) == 0 {
		return
	}
	resp["warnings"] = shown
	if more := len(o.Warnings) - len(shown); more > 0 {
		resp["more_warnings"] = more
	}
}

// addTrustReport fills in the grade, score and top blockers the trust gate
// reported for a refused skill.
func addTrustReport(body *importError, o cliInstallOutcome) {
	if isGrade(o.Grade) {
		body.Grade = o.Grade
	}
	if o.Score != nil {
		score := *o.Score
		body.Score = &score
	}
	for i, b := range o.Blockers {
		if i == maxImportBlockers {
			body.More = len(o.Blockers) - maxImportBlockers
			break
		}
		body.Blockers = append(body.Blockers, truncateRunes(sanitizeOutput(b), 200))
	}
	if len(body.Blockers) > 0 {
		lines := make([]string, 0, len(body.Blockers)+2)
		lines = append(lines, body.Detail)
		for _, b := range body.Blockers {
			lines = append(lines, "• "+b)
		}
		if body.More > 0 {
			lines = append(lines, fmt.Sprintf("• and %d more", body.More))
		}
		body.Detail = strings.Join(lines, "\n")
	}
}
