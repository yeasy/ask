package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/service"
	"github.com/yeasy/ask/internal/ui"
)

const (
	// serviceShutdownTimeout is the maximum time to wait for the service to
	// exit gracefully after SIGTERM (the server's internal shutdown deadline
	// is 5 s, so 6 s gives it a comfortable margin).
	serviceShutdownTimeout = 6 * time.Second

	// serviceStartTimeout bounds how long `service start` waits for the
	// background server to answer its health check.
	serviceStartTimeout = 10 * time.Second

	servicePollInterval = 150 * time.Millisecond
)

var servicePort int

var serviceCmd = &cobra.Command{
	Use:   "service",
	Short: "Manage the ASK background service (start, stop, status)",
	Long: `Manage the ASK background service, which runs the web UI server (ask serve)
in the background.

"ask service start" and "ask service status" print the service's private
sign-in link; it is kept in ~/.ask/ask.url (mode 0600), never in the log.`,
}

var startCmd = &cobra.Command{
	Use:          "start",
	Short:        "Start the ASK service in background",
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runServiceStart,
}

var stopCmd = &cobra.Command{
	Use:          "stop",
	Short:        "Stop the ASK service",
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runServiceStop,
}

var statusCmd = &cobra.Command{
	Use:          "status",
	Short:        "Check the status of the ASK service",
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runServiceStatus,
}

var restartCmd = &cobra.Command{
	Use:          "restart",
	Short:        "Restart the ASK service",
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runServiceRestart,
}

func init() {
	rootCmd.AddCommand(serviceCmd)
	serviceCmd.AddCommand(startCmd)
	serviceCmd.AddCommand(stopCmd)
	serviceCmd.AddCommand(statusCmd)
	serviceCmd.AddCommand(restartCmd)

	for _, c := range []*cobra.Command{startCmd, restartCmd} {
		c.Flags().IntVarP(&servicePort, "port", "p", 8125, "Port for the web UI server")
	}
}

func getServiceManager() (*service.Manager, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}
	configDir := filepath.Join(home, ".ask")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create config directory: %w", err)
	}
	return service.NewManager(configDir), nil
}

func runServiceStart(_ *cobra.Command, _ []string) error {
	if servicePort < 1 || servicePort > 65535 {
		return fmt.Errorf("invalid port %d: must be between 1 and 65535", servicePort)
	}
	mgr, err := getServiceManager()
	if err != nil {
		return err
	}

	pid, running, err := mgr.GetStatus()
	if err != nil {
		return fmt.Errorf("failed to check service status: %w", err)
	}
	if running {
		fmt.Println("The ASK service is already running.")
		printServiceSummary(mgr, pid)
		return nil
	}

	fmt.Println("Starting the ASK service...")
	// A leftover file from a service that was killed must not be mistaken
	// for the new one's.
	if err := mgr.ClearLoginURL(); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove stale login URL file: %w", err)
	}

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to find executable: %w", err)
	}
	launchArgs := append(append([]string{}, service.ServeArgs...),
		"--port", strconv.Itoa(servicePort),
		"--login-url-file", mgr.GetURLFilePath())
	bgCmd := exec.Command(exe, launchArgs...)

	logPath := mgr.GetLogFilePath()
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return fmt.Errorf("failed to open log file: %w", err)
	}
	logOffset, _ := logFile.Seek(0, io.SeekEnd)

	devNull, err := os.Open(os.DevNull)
	if err != nil {
		_ = logFile.Close()
		return fmt.Errorf("failed to open %s: %w", os.DevNull, err)
	}
	bgCmd.Stdin = devNull
	bgCmd.Stdout = logFile
	bgCmd.Stderr = logFile
	// New process group so the service survives the parent's exit (Unix).
	bgCmd.SysProcAttr = sysProcAttr()

	startErr := bgCmd.Start()
	// The child has inherited the handles; the parent no longer needs them.
	_ = devNull.Close()
	_ = logFile.Close()
	if startErr != nil {
		return fmt.Errorf("failed to start service: %w", startErr)
	}

	exited := make(chan error, 1)
	go func() { exited <- bgCmd.Wait() }()

	if err := waitForService(servicePort, bgCmd.Process.Pid, exited); err != nil {
		_ = bgCmd.Process.Kill() // no-op if it already exited
		if tail := readLogTail(logPath, logOffset); tail != "" {
			return fmt.Errorf("%w\n%s", err, tail)
		}
		return err
	}

	if err := mgr.WritePID(bgCmd.Process.Pid); err != nil {
		_ = bgCmd.Process.Kill()
		return fmt.Errorf("failed to write PID file: %w", err)
	}

	fmt.Println("The ASK service is running.")
	printServiceSummary(mgr, bgCmd.Process.Pid)
	return nil
}

// printServiceSummary prints the running service's PID, private sign-in
// link and log file, aligned like the `ask serve` banner.
func printServiceSummary(mgr *service.Manager, pid int) {
	fmt.Println()
	printField("PID", strconv.Itoa(pid))
	u, err := mgr.ReadLoginURL()
	if err != nil {
		ui.Debug("Login URL unavailable", "error", err)
		printField("Sign in", "unavailable; run `ask service restart` for a new link")
	} else {
		printField("Sign in", u)
	}
	printField("Logs", mgr.GetLogFilePath())
	fmt.Println()
	if err == nil {
		fmt.Println("  The sign-in link is private and works until the service stops; don't share it.")
	}
	fmt.Println("  Stop the service with `ask service stop`.")
}

// waitForService polls the server's health endpoint until the process with
// the given pid answers it, the process exits, or serviceStartTimeout elapses.
// Matching the pid matters: another ASK server may already own the port.
func waitForService(port, pid int, exited <-chan error) error {
	url := fmt.Sprintf("http://127.0.0.1:%d/healthz", port)
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(serviceStartTimeout)
	for time.Now().Before(deadline) {
		select {
		case err := <-exited:
			if err == nil {
				err = errors.New("exited")
			}
			return fmt.Errorf("service failed to start (%v); is port %d already in use?", err, port)
		default:
		}
		if healthy(client, url, pid) {
			return nil
		}
		time.Sleep(servicePollInterval)
	}
	return fmt.Errorf("service did not become ready on port %d within %s", port, serviceStartTimeout)
}

func healthy(client *http.Client, url string, pid int) bool {
	resp, err := client.Get(url)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var body struct {
		Service string `json:"service"`
		PID     int    `json:"pid"`
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body) == nil &&
		body.Service == "ask" && body.PID == pid
}

// readLogTail returns the last lines the service wrote to its log since
// offset, for inclusion in a startup error.
func readLogTail(path string, offset int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) > 8 {
		lines = lines[len(lines)-8:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func runServiceStop(_ *cobra.Command, _ []string) error {
	mgr, err := getServiceManager()
	if err != nil {
		return err
	}
	// GetStatus verifies the PID still belongs to `ask serve`, so an
	// unrelated process that reused the PID is never signaled.
	pid, running, err := mgr.GetStatus()
	if err != nil {
		return fmt.Errorf("failed to check service status: %w", err)
	}
	if !running {
		fmt.Println("The ASK service is not running.")
		return nil
	}

	fmt.Printf("Stopping the ASK service (PID %d)...\n", pid)
	if err := signalTerm(pid); err != nil && mgr.IsRunning(pid) {
		return fmt.Errorf("failed to stop service: %w", err)
	}

	deadline := time.Now().Add(serviceShutdownTimeout)
	for time.Now().Before(deadline) && mgr.IsRunning(pid) {
		time.Sleep(200 * time.Millisecond)
	}
	if mgr.IsService(pid) {
		ui.Warn("Service did not exit gracefully; killing it")
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
	}

	if err := mgr.ClearPID(); err != nil && !os.IsNotExist(err) {
		ui.Warn("Failed to clear PID file: %s", err)
	}
	if err := mgr.ClearLoginURL(); err != nil && !os.IsNotExist(err) {
		ui.Warn("Failed to remove login URL file: %s", err)
	}
	fmt.Println("The ASK service stopped.")
	return nil
}

func runServiceStatus(_ *cobra.Command, _ []string) error {
	mgr, err := getServiceManager()
	if err != nil {
		return err
	}
	pid, running, err := mgr.GetStatus()
	if err != nil {
		return fmt.Errorf("failed to check service status: %w", err)
	}
	if running {
		fmt.Println("The ASK service is running.")
		printServiceSummary(mgr, pid)
	} else {
		fmt.Println("The ASK service is not running. Start it with `ask service start`.")
	}
	return nil
}

func runServiceRestart(cmd *cobra.Command, args []string) error {
	if err := runServiceStop(cmd, args); err != nil {
		return err
	}
	return runServiceStart(cmd, args)
}
