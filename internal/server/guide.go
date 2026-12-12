package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/projectguide"
	"github.com/yeasy/ask/internal/ui"
)

type guidePreview struct {
	projectguide.Report
	Project  string `json:"project"`
	Revision string `json:"revision,omitempty"`
}

// Only the server chooses the file and text. Bind the confirmation to the
// displayed project, the unmodified original and the exact generated addition.
func (s *Server) handleGuide(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Revision string `json:"revision"`
	}
	switch r.Method {
	case http.MethodPost:
		limitRequestBody(w, r)
		if !requireJSONContentType(w, r) {
			return
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Revision == "" {
			jsonError(w, "Preview the project first", http.StatusBadRequest)
			return
		}
		// Exclude concurrent applies and project switches until the write completes.
		s.rootMu.Lock()
		defer s.rootMu.Unlock()
	case http.MethodGet:
		s.rootMu.RLock()
		defer s.rootMu.RUnlock()
	default:
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	root := realPath(s.root)
	q := r.URL.Query()
	report, err := projectguide.AnalyzeFile(root, q.Get("lang"), q.Get("target"))
	if err != nil {
		if req.Revision != "" {
			jsonError(w, "Project changed. Review the new suggestions.", http.StatusConflict)
		} else {
			jsonError(w, "Could not inspect this project or guide", http.StatusBadRequest)
		}
		return
	}
	p := guidePreview{Report: report, Project: ui.TildePath(root)}
	if p.Markdown != "" {
		hash := sha256.New()
		_, _ = fmt.Fprintf(hash, "%s\x00%s\x00%t\x00%s\x00%s", root, p.Target, p.Exists, p.Original, p.Markdown)
		p.Revision = fmt.Sprintf("%x", hash.Sum(nil))
	}
	if r.Method == http.MethodGet {
		jsonResponse(w, p)
		return
	}
	if p.Revision != req.Revision {
		jsonError(w, "Project changed. Review the new suggestions.", http.StatusConflict)
		return
	}
	if err := writeGuide(root, report); err != nil {
		jsonError(w, "Could not save the guide. Check the file and its permissions.", http.StatusInternalServerError)
		return
	}
	jsonResponse(w, map[string]string{"target": p.Target})
}

func writeGuide(root string, report projectguide.Report) error {
	path := filepath.Join(root, report.Target)
	if !report.Exists {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = f.WriteString(report.Markdown)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		return closeErr
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0200 == 0 {
		return os.ErrPermission
	}
	nl := "\n"
	if bytes.Contains(report.Original, []byte("\r\n")) {
		nl = "\r\n"
	}
	addition := strings.ReplaceAll(report.Markdown, "\n", nl)
	if len(report.Original) > 0 {
		if !bytes.HasSuffix(report.Original, []byte(nl+nl)) {
			addition = nl + addition
		}
		if !bytes.HasSuffix(report.Original, []byte(nl)) {
			addition = nl + addition
		}
	}
	return filesystem.AtomicWriteFile(path, append(report.Original, addition...), info.Mode().Perm())
}
