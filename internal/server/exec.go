package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// subprocessTimeout is the maximum time a CLI subprocess may run on behalf
	// of an HTTP request (install, sync, ...).
	subprocessTimeout = 5 * time.Minute

	// subprocessWaitDelay is how long a canceled subprocess gets to exit after
	// the interrupt signal before it is killed.
	subprocessWaitDelay = 10 * time.Second

	// longWriteTimeout is the per-request write deadline for handlers that run
	// subprocesses. It must exceed subprocessTimeout + subprocessWaitDelay so a
	// slow but successful operation can still deliver its response.
	longWriteTimeout = subprocessTimeout + subprocessWaitDelay + 30*time.Second

	// maxSubprocessOutput caps how much subprocess output is buffered.
	maxSubprocessOutput = 256 << 10

	// errorDetailLines / errorDetailChars bound the stderr summary returned to
	// the UI.
	errorDetailLines = 6
	errorDetailChars = 600
)

// askExecutable locates the ask binary used for CLI subprocesses. It is a
// variable so tests can substitute a harmless command.
var askExecutable = os.Executable

// cliError is returned by runCLI when the subprocess fails. Detail is a short,
// sanitized summary of the output suitable for showing to the user.
type cliError struct {
	Err    error
	Detail string
}

func (e *cliError) Error() string { return e.Err.Error() }
func (e *cliError) Unwrap() error { return e.Err }

// cappedBuffer is an io.Writer that keeps at most limit bytes, discarding the
// oldest data (the end of the output is the most useful part for errors).
type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if len(p) >= c.limit {
		c.buf.Reset()
		c.buf.Write(p[len(p)-c.limit:])
		return n, nil
	}
	if over := c.buf.Len() + len(p) - c.limit; over > 0 {
		c.buf.Next(over)
	}
	c.buf.Write(p)
	return n, nil
}

func (c *cappedBuffer) String() string { return c.buf.String() }

// extendWriteDeadline lifts the server-wide WriteTimeout for a request that
// runs a long operation. It is a no-op for writers that do not support
// deadlines (e.g. the Wails asset server or httptest recorders).
func extendWriteDeadline(w http.ResponseWriter) {
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Now().Add(longWriteTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		log.Printf("failed to extend write deadline: %v", err)
	}
}

// runCLI runs the ask executable with args inside the project root.
//
// Mutating operations must not be torn down half-way because the browser tab
// was refreshed or closed, so the subprocess is detached from the request's
// cancellation (context.WithoutCancel) and bounded by subprocessTimeout
// instead. On timeout the process first receives an interrupt (SIGTERM on
// Unix) so it can clean up, and is killed only after subprocessWaitDelay.
func runCLI(r *http.Request, root string, args ...string) (string, error) {
	out := &cappedBuffer{limit: maxSubprocessOutput}
	err := runCLITo(r, root, out, out, args...)
	return out.String(), err
}

// runCLIJSON runs a command that prints a JSON document on stdout (such as
// `ask skill install --json`) and returns the document and the human output
// (stderr) separately; the error detail summarizes the human output only.
func runCLIJSON(r *http.Request, root string, args ...string) (doc []byte, human string, err error) {
	stdout := &headBuffer{limit: maxSubprocessOutput}
	stderr := &cappedBuffer{limit: maxSubprocessOutput}
	err = runCLITo(r, root, stdout, stderr, args...)
	return stdout.buf.Bytes(), stderr.String(), err
}

// runCLITo runs the ask executable (see runCLI), writing its stdout to
// stdout and its stderr to human, which is also what is logged and
// summarized on failure (stdout may be the same writer).
func runCLITo(r *http.Request, root string, stdout io.Writer, human *cappedBuffer, args ...string) error {
	exe, err := askExecutable()
	if err != nil {
		return &cliError{Err: fmt.Errorf("locate executable: %w", err), Detail: "Could not locate the ask executable."}
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), subprocessTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "NO_COLOR=1", "TERM=dumb")
	cmd.Cancel = func() error { return interruptProcess(cmd.Process) }
	cmd.WaitDelay = subprocessWaitDelay
	cmd.Stdout = stdout
	cmd.Stderr = human

	runErr := cmd.Run()
	output := human.String()
	if runErr != nil {
		log.Printf("ask %s failed: %v\n%s", strings.Join(args, " "), runErr, sanitizeOutput(output))
		detail := summarizeOutput(output)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			detail = fmt.Sprintf("Timed out after %s.", subprocessTimeout)
		}
		return &cliError{Err: runErr, Detail: detail}
	}
	log.Printf("ask %s: ok", strings.Join(args, " "))
	return nil
}

// headBuffer keeps the first limit bytes written and discards the rest (a
// JSON document is only useful from its start).
type headBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (h *headBuffer) Write(p []byte) (int, error) {
	if room := h.limit - h.buf.Len(); room > 0 {
		if len(p) > room {
			h.buf.Write(p[:room])
		} else {
			h.buf.Write(p)
		}
	}
	return len(p), nil
}

// registryConfirmationMarker ends the installer's explanation of a name
// resolved through a remote registry; the advice after it is CLI-specific.
const registryConfirmationMarker = "re-run with --yes"

// writeConfirmationRequired answers 409 with code "confirmation_required" and
// the CLI's explanation (which names the resolved source), so the UI can ask
// the user and retry with {"confirm": true}.
func writeConfirmationRequired(w http.ResponseWriter, message string) {
	detail := strings.TrimSpace(sanitizeOutput(message))
	if i := strings.Index(detail, "; "+registryConfirmationMarker); i > 0 {
		detail = detail[:i] + "."
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error":  "This skill was found via a remote registry and needs your confirmation",
		"code":   "confirmation_required",
		"detail": detail,
	})
}

// writeCLIError writes a JSON error for a failed subprocess, including the
// sanitized output summary when available.
func writeCLIError(w http.ResponseWriter, message string, err error) {
	var ce *cliError
	detail := ""
	if errors.As(err, &ce) {
		detail = ce.Detail
	}
	jsonErrorDetail(w, message, detail, http.StatusInternalServerError)
}

var (
	ansiEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07`)
	// Redact anything that looks like a credential before it reaches the UI.
	secretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(gh[pousr]_[A-Za-z0-9]{16,}|github_pat_[A-Za-z0-9_]{20,})`),
		regexp.MustCompile(`(?i)(authorization:\s*)(bearer|token|basic)\s+\S+`),
		regexp.MustCompile(`(?i)\b(bearer|token)\s+[A-Za-z0-9._~+/=-]{16,}`),
		regexp.MustCompile(`(?i)((?:token|password|secret|api[_-]?key)\s*[=:]\s*)\S+`),
	}
	urlUserinfo = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)[^/\s@]+@`)
)

// sanitizeOutput strips terminal escape codes and redacts credentials.
func sanitizeOutput(s string) string {
	s = ansiEscape.ReplaceAllString(s, "")
	s = urlUserinfo.ReplaceAllString(s, "${1}***@")
	for i, re := range secretPatterns {
		switch i {
		case 1:
			s = re.ReplaceAllString(s, "${1}${2} ***")
		case 3:
			s = re.ReplaceAllString(s, "${1}***")
		default:
			s = re.ReplaceAllString(s, "***")
		}
	}
	return s
}

// summarizeOutput returns the last few meaningful lines of subprocess output,
// sanitized and length-limited, for display in the UI.
func summarizeOutput(output string) string {
	clean := sanitizeOutput(output)
	var lines []string
	for _, l := range strings.Split(clean, "\n") {
		l = strings.TrimSpace(strings.TrimRight(l, "\r"))
		if l == "" || strings.HasPrefix(l, "Usage:") {
			continue
		}
		lines = append(lines, l)
	}
	if len(lines) > errorDetailLines {
		lines = lines[len(lines)-errorDetailLines:]
	}
	summary := strings.Join(lines, "\n")
	if len(summary) > errorDetailChars {
		start := len(summary) - errorDetailChars
		for start < len(summary) && !utf8.RuneStart(summary[start]) {
			start++
		}
		summary = "…" + summary[start:]
	}
	return summary
}
