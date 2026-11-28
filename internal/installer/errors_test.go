package installer

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/repository"
)

func TestErrorCode(t *testing.T) {
	trust := &Error{Code: CodeTrustBlocked, Err: errors.New("refusing"), Trust: &TrustReport{Grade: "F", Score: 12}}
	tests := []struct {
		err  error
		want string
	}{
		{nil, ""},
		{&ConflictError{Msg: "x"}, CodeConflict},
		{fmt.Errorf("wrapped: %w", &ConflictError{Msg: "x", LocalModifications: true}), CodeLocalModifications},
		{codedf(CodePolicyBlocked, "enterprise policy: %s", "no"), CodePolicyBlocked},
		{trust, CodeTrustBlocked},
		{context.Canceled, CodeCanceled},
		{fmt.Errorf("fetch: %w", context.DeadlineExceeded), CodeNetwork},
		{&git.Error{Op: "fetch", Stderr: "fatal: couldn't find remote ref v9"}, CodeNotFound},
		{&git.Error{Op: "fetch", Stderr: "fatal: unable to access"}, CodeNetwork},
		{withCode(CodeInvalidName, errors.New(`invalid skill name "-x"`)), CodeInvalidName},
		{errors.New("disk full"), CodeFailed},
	}
	for _, tt := range tests {
		if got := ErrorCode(tt.err); got != tt.want {
			t.Errorf("ErrorCode(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
	if r := TrustReportOf(fmt.Errorf("x: %w", trust)); r == nil || r.Grade != "F" {
		t.Errorf("TrustReportOf = %+v", r)
	}
	// withCode never overrides a code that is already there.
	if got := ErrorCode(withCode(CodeFailed, trust)); got != CodeTrustBlocked {
		t.Errorf("withCode overrode a code: %q", got)
	}
	// The message is unchanged by the code.
	if msg := codedf(CodeNotFound, "path %q not found", "x").Error(); msg != `path "x" not found` {
		t.Errorf("message = %q", msg)
	}
}

func TestErrorCode_ResolverKinds(t *testing.T) {
	r := &repository.Resolver{}
	_, err := r.Resolve(context.Background(), t.TempDir()) // a folder without SKILL.md
	if got := ErrorCode(err); got != CodeNotASkill {
		t.Errorf("local folder without SKILL.md: %v -> %q", err, got)
	}
}
