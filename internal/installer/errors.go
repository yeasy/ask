package installer

import (
	"context"
	"errors"
	"fmt"

	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/repository"
)

// Machine-readable outcome codes, reported by `ask skill install --json`.
// They are part of the CLI's JSON contract: never rename one; add new codes
// instead. Consumers must treat an unknown code like CodeFailed.
const (
	// CodeAlreadyInstalled accompanies StatusUnchanged: the same skill and
	// version was installed already, so nothing changed.
	CodeAlreadyInstalled = "already_installed"

	CodeConflict             = "conflict"              // a different source/version, or unmanaged files, under the name
	CodeLocalModifications   = "local_modifications"   // installed files differ from ask.lock
	CodeTrustBlocked         = "trust_blocked"         // the trust gate refused the skill
	CodeNotASkill            = "not_a_skill"           // no SKILL.md
	CodeInvalidName          = "invalid_name"          // the skill name cannot be used as a directory name
	CodePolicyBlocked        = "policy_blocked"        // enterprise allowed_sources / require_lock
	CodeConfirmationRequired = "confirmation_required" // resolved via a remote registry; needs --yes
	CodeCanceled             = "canceled"              // declined at the prompt, or interrupted
	CodeNotFound             = "not_found"             // repository, version, path or skill name not found
	CodeNetwork              = "network"               // fetching from the remote failed
	CodeOffline              = "offline"               // offline mode is on
	CodeIntegrity            = "integrity_mismatch"    // content differs from the ask.lock pin
	CodeUnsafeSymlink        = "unsafe_symlink"        // the skill path is a symlink in the repository
	CodeInvalidInput         = "invalid_input"         // a malformed source, flag or argument
	CodeFailed               = "failed"                // anything else
)

// Error is an install failure with a machine-readable Code. Its message is
// the human-readable explanation printed by the CLI.
type Error struct {
	Code string
	Err  error
	// Trust is set for CodeTrustBlocked when the skill was scored.
	Trust *TrustReport
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

// TrustReport is the trust-gate result of a refused skill.
type TrustReport struct {
	Grade    string
	Score    float64
	Blockers []string
	Warnings []string
}

// codedf formats an error message (with %w support) under code.
func codedf(code, format string, args ...any) error {
	return &Error{Code: code, Err: fmt.Errorf(format, args...)}
}

// withCode wraps err under code unless it is nil or already carries a code.
func withCode(code string, err error) error {
	if err == nil {
		return nil
	}
	var ie *Error
	var ce *ConflictError
	if errors.As(err, &ie) || errors.As(err, &ce) {
		return err
	}
	return &Error{Code: code, Err: err}
}

// ErrorCode returns the machine-readable code of an install error: the code
// of a typed installer error, else a classification of well-known causes
// (cancellation, git failures, resolver sentinels), else CodeFailed.
func ErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var ce *ConflictError
	if errors.As(err, &ce) {
		if ce.LocalModifications {
			return CodeLocalModifications
		}
		return CodeConflict
	}
	var ie *Error
	if errors.As(err, &ie) && ie.Code != "" {
		return ie.Code
	}
	switch {
	case errors.Is(err, context.Canceled):
		return CodeCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return CodeNetwork
	case errors.Is(err, repository.ErrNotFound):
		return CodeNotFound
	case errors.Is(err, repository.ErrNotASkill):
		return CodeNotASkill
	case errors.Is(err, repository.ErrInvalidName):
		return CodeInvalidName
	case errors.Is(err, repository.ErrUnavailable):
		return CodeNetwork
	case git.IsRefNotFound(err):
		return CodeNotFound
	}
	var ge *git.Error
	if errors.As(err, &ge) {
		return CodeNetwork
	}
	return CodeFailed
}

// TrustReportOf returns the trust-gate report carried by err, or nil.
func TrustReportOf(err error) *TrustReport {
	var ie *Error
	if errors.As(err, &ie) {
		return ie.Trust
	}
	return nil
}
