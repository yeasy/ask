package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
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

// maxImportBlockers bounds how many trust-gate blockers are returned.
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
// the regular installer, `ask skill install -- <dir>`, exactly like a remote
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

	before := localLockEntry(root, src)

	extendWriteDeadline(w)
	out, runErr := runCLI(r, root, "skill", "install", "--", src)
	if runErr != nil {
		s.writeImportFailure(w, src, display, out, runErr)
		return
	}

	after := localLockEntry(root, src)
	name := display
	if after != nil {
		name = after.Name
	} else if m := installedNameRe.FindStringSubmatch(sanitizeOutput(out)); m != nil {
		name = m[1]
	}
	if wasAlreadyInstalled(before, after, out) {
		writeImportError(w, http.StatusConflict, importError{
			Error:  fmt.Sprintf("%s is already installed from this folder", name),
			Code:   importCodeAlreadyInstalled,
			Name:   name,
			Detail: fmt.Sprintf("Nothing was changed. To pick up edits to the folder, uninstall %s, then import it again.", name),
		})
		return
	}

	resp := map[string]string{
		"status":  "success",
		"name":    name,
		"message": fmt.Sprintf("Imported %s", name),
	}
	if m := installedGradeRe.FindStringSubmatch(sanitizeOutput(out)); m != nil {
		resp["grade"] = m[1]
	}
	jsonResponse(w, resp)
}

var (
	// "✓ Installed <name> (local, grade A) from <dir>"
	installedNameRe  = regexp.MustCompile(`(?m)^\S*\s*Installed (\S+)`)
	installedGradeRe = regexp.MustCompile(`(?m)^\S*\s*Installed \S+ \([^)]*\bgrade ([A-F])\b`)
	// "• <name> is already installed (local)"
	alreadyInstalledRe = regexp.MustCompile(`(?m)^\S*\s*\S+ is already installed\b`)
	// "trust grade F (40/100)"
	trustGradeRe = regexp.MustCompile(`trust grade ([A-F])\b`)
)

// wasAlreadyInstalled reports whether a successful `ask skill install` was a
// no-op because the folder was installed before: the lock entry for it is
// unchanged, or the CLI said so.
func wasAlreadyInstalled(before, after *config.LockEntry, output string) bool {
	if before != nil && after != nil && before.Name == after.Name &&
		before.Integrity == after.Integrity && before.InstalledAt.Equal(after.InstalledAt) {
		return true
	}
	return alreadyInstalledRe.MatchString(sanitizeOutput(output))
}

// localLockEntry returns a copy of the ask.lock entry installed from the
// local directory dir, or nil.
func localLockEntry(root, dir string) *config.LockEntry {
	lock := loadProjectLock(root)
	if lock == nil {
		return nil
	}
	want := filepath.Clean(dir)
	for _, e := range lock.Skills {
		if e.IsLocal() && filepath.Clean(e.URL) == want {
			entry := e
			return &entry
		}
	}
	return nil
}

// projectSkillsDirContaining returns the project-relative skills directory
// (central store or a project-local agent directory) that contains src, or "".
// Such folders are already installed; importing them would only conflict.
func projectSkillsDirContaining(root string, cfg *config.Config, src string) string {
	realRoot := realPath(root)
	dirs := []string{config.DefaultSkillsDir}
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

// cliFailureReason extracts the installer's own explanation from the output
// of a failed `ask skill install -- <src>` ("✗ <src>: <reason>" or
// "Error: <reason>"), without the source prefix.
func cliFailureReason(output, src string) string {
	for _, line := range strings.Split(sanitizeOutput(output), "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		switch {
		case strings.HasPrefix(line, "✗ "):
			line = strings.TrimSpace(strings.TrimPrefix(line, "✗ "))
			if rest, ok := strings.CutPrefix(line, src+":"); ok {
				line = strings.TrimSpace(rest)
			}
			return line
		case strings.HasPrefix(line, "Error:"):
			return strings.TrimSpace(strings.TrimPrefix(line, "Error:"))
		}
	}
	return ""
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

// writeImportFailure maps a failed `ask skill install` to an HTTP response:
// trust gate refusals and invalid folders are 422, conflicts with installed
// skills 409, enterprise policy 403, anything else 500.
func (s *Server) writeImportFailure(w http.ResponseWriter, src, display, output string, runErr error) {
	reason := cliFailureReason(output, src)
	lower := strings.ToLower(reason)
	switch {
	case reason == "":
		writeCLIError(w, fmt.Sprintf("Failed to import %s", display), runErr)

	case strings.Contains(lower, "trust grade") || strings.Contains(lower, "trust score"):
		body := importError{
			Error:  fmt.Sprintf("%s was blocked by the trust check", display),
			Code:   importCodeTrustBlocked,
			Name:   display,
			Detail: conciseReason(reason),
		}
		if m := trustGradeRe.FindStringSubmatch(reason); m != nil {
			body.Grade = m[1]
		}
		addTrustReport(&body, src)
		if body.Grade != "" {
			body.Error = fmt.Sprintf("%s was blocked by the trust check (grade %s)", display, body.Grade)
		}
		writeImportError(w, http.StatusUnprocessableEntity, body)

	case strings.Contains(lower, "not a skill") || strings.Contains(lower, "skill.md"):
		writeImportError(w, http.StatusUnprocessableEntity, importError{
			Error:  fmt.Sprintf("%s is not a skill", filepath.Base(src)),
			Code:   importCodeNotASkill,
			Detail: conciseReason(reason),
		})

	case strings.Contains(lower, "invalid skill name"):
		writeImportError(w, http.StatusUnprocessableEntity, importError{
			Error:  fmt.Sprintf("%s has an invalid skill name", filepath.Base(src)),
			Code:   importCodeInvalidName,
			Detail: conciseReason(reason) + " Rename the folder or the name in SKILL.md.",
		})

	case strings.Contains(lower, "enterprise policy"):
		writeImportError(w, http.StatusForbidden, importError{
			Error:  fmt.Sprintf("Importing %s is not allowed by policy", display),
			Code:   importCodePolicy,
			Detail: conciseReason(reason),
		})

	case strings.Contains(lower, "already") || strings.Contains(lower, "refusing to") ||
		strings.Contains(lower, "--force") || strings.Contains(lower, "local modifications"):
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

// addTrustReport fills in the grade, score and top blockers of a skill the
// trust gate refused, by scoring the folder again. Scoring is static analysis
// bounded by skill.GateScanTimeout; no skill content is executed.
func addTrustReport(body *importError, src string) {
	res, err := skill.ScoreSkill(src, nil)
	if err != nil || res == nil {
		return
	}
	if body.Grade == "" {
		body.Grade = string(res.Grade)
	}
	score := res.TotalScore
	body.Score = &score
	for i, b := range res.Blockers {
		if i == maxImportBlockers {
			body.More = len(res.Blockers) - maxImportBlockers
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
