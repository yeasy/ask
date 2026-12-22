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

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/skill"
)

var (
	// errNotInStore means the skill has no copy in the project's central
	// store (.agents/skills), so there is nothing to link.
	errNotInStore = errors.New("skill is not in the project's skill store")
	// errLinkConflict means the destination exists and is not a link to the
	// store copy (for example a folder the user created by hand).
	errLinkConflict = errors.New("destination exists and was not created by ASK")
)

// linkSkillInto links the store copy src at dest, the way the installer
// links skills into agent directories (a relative symlink, or a copy where
// symlinks are unavailable). It reports linked=false when dest already links
// to src, and errLinkConflict when anything else is in the way; existing
// files are never replaced.
func linkSkillInto(src, dest string) (linked bool, err error) {
	if fi, err := os.Lstat(dest); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			if target, err := filepath.EvalSymlinks(dest); err == nil && target == realPath(src) {
				return false, nil
			}
		}
		return false, errLinkConflict
	} else if !os.IsNotExist(err) {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return false, fmt.Errorf("create %s: %w", filepath.Dir(dest), err)
	}
	if err := filesystem.CreateSymlinkOrCopy(src, dest); err != nil {
		return false, err
	}
	return true, nil
}

// linkInstalledSkill makes the already installed skill name available to the
// agent whose skills directory is skillsDir, by linking the project's store
// copy (<root>/.agents/skills/<name>) into it. Nothing is downloaded.
func linkInstalledSkill(root, name, skillsDir string) (dest string, linked bool, err error) {
	central := resolveIn(root, config.StoreDir(root))
	src := filepath.Join(central, name)
	fi, err := os.Lstat(src)
	if err != nil || !fi.IsDir() || !skill.FindSkillMD(src) {
		return "", false, errNotInStore
	}
	dir := resolveIn(root, skillsDir)
	dest = filepath.Join(dir, name)
	if realPath(dir) == realPath(central) {
		return dest, false, nil // the agent reads the store directly
	}
	linked, err = linkSkillInto(src, dest)
	return dest, linked, err
}

// enabledTarget returns the enabled tool target called name.
func enabledTarget(cfg *config.Config, name string) (config.ToolTarget, bool) {
	for _, t := range cfg.GetEnabledToolTargets() {
		if t.Name == name {
			return t, true
		}
	}
	return config.ToolTarget{}, false
}

// handleSkillLink adds an installed skill to one more agent without going to
// the network: POST /api/skills/link {"name": "...", "agent": "..."}.
func (s *Server) handleSkillLink(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limitRequestBody(w, r)
	if !requireJSONContentType(w, r) {
		return
	}

	var req struct {
		Name  string `json:"name"`
		Agent string `json:"agent"`
		// The picker can stay open while another tab changes projects.
		ProjectRoot string `json:"project_root"`
		SkillsDir   string `json:"skills_dir"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if config.ValidateSkillName(req.Name) != nil || !isSafeSkillDirName(req.Name) {
		jsonError(w, "Invalid skill name", http.StatusBadRequest)
		return
	}
	agent := strings.ToLower(strings.TrimSpace(req.Agent))

	root := s.ProjectRoot()
	cfg, _, err := loadProjectConfig(root)
	if err != nil {
		log.Printf("failed to load configuration in %s: %v", root, err)
		jsonError(w, "Failed to load configuration (ask.yaml)", http.StatusInternalServerError)
		return
	}
	target, ok := enabledTarget(cfg, agent)
	if !ok {
		if isKnownAgent(cfg, agent) {
			jsonError(w, fmt.Sprintf("The %s agent is not enabled for this project; enable it on the Agents page first", agent), http.StatusBadRequest)
		} else {
			jsonError(w, "Invalid agent name", http.StatusBadRequest)
		}
		return
	}

	if (req.ProjectRoot != "" && req.ProjectRoot != root) || (req.SkillsDir != "" && req.SkillsDir != target.SkillsDir) {
		jsonError(w, "Project or agent directory changed. Refresh and review the selection again.", http.StatusConflict)
		return
	}

	dest, linked, err := linkInstalledSkill(root, req.Name, linkDir(target, cfg.Store()))
	switch {
	case errors.Is(err, errNotInStore):
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error": fmt.Sprintf("%s is not installed in this project's skill store (%s)", req.Name, config.StoreDir(root)),
			"code":  "not_installed",
		})
		return
	case errors.Is(err, errLinkConflict):
		jsonError(w, fmt.Sprintf("%s already exists and was not created by ASK; remove or rename it first", displayPath(root, dest)), http.StatusConflict)
		return
	case err != nil:
		log.Printf("linking %s for %s failed: %v", req.Name, agent, err)
		jsonErrorDetail(w, fmt.Sprintf("Failed to add %s to %s", req.Name, agent), sanitizeOutput(err.Error()), http.StatusInternalServerError)
		return
	}

	msg := fmt.Sprintf("Added %s to %s", req.Name, agent)
	if !linked {
		msg = fmt.Sprintf("%s is already available to %s", req.Name, agent)
	}
	jsonResponse(w, map[string]any{
		"status":  "success",
		"message": msg,
		"linked":  linked,
	})
}

// displayPath shows p relative to the project root when it is inside it.
func displayPath(root, p string) string {
	if rel, err := filepath.Rel(root, p); err == nil && filepath.IsLocal(rel) {
		return filepath.ToSlash(rel)
	}
	return p
}
