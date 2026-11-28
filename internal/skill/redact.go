package skill

import (
	"regexp"
	"strings"
)

// RedactSecret masks a secret value for display, revealing at most the first
// and last four characters (fewer for short values) so findings can be
// correlated without leaking the credential:
//
//	len < 8   -> "…"            (fully hidden)
//	len < 16  -> "ab…yz"        (2 + 2)
//	otherwise -> "ghp_…a1b2"    (4 + 4)
func RedactSecret(secret string) string {
	r := []rune(secret)
	n := len(r)
	switch {
	case n == 0:
		return ""
	case n < 8:
		return "…"
	case n < 16:
		return string(r[:2]) + "…" + string(r[n-2:])
	default:
		return string(r[:4]) + "…" + string(r[n-4:])
	}
}

// genericCredentialPatterns find credentials that are not in a provider
// format: group 1 is kept, group 2 is the secret to mask.
var genericCredentialPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(authorization["']?\s*[:=]\s*["']?(?:bearer|token|basic|bot)\s+)([^\s"'\\]{4,})`),
	regexp.MustCompile(`(?i)((?:x-api-key|api-key|private-token|x-auth-token)["']?\s*[:=]\s*["']?)([^\s"'\\]{4,})`),
	regexp.MustCompile(`(?i)(--?(?:password|passwd|pass|token|api-?key|secret|access-token|auth-token|http-password|ftp-password)[= ]\s*["']?)([^\s"'\\]{4,})`),
	regexp.MustCompile(`(?i)(\b(?:password|passwd|pwd|token|secret|api_?key|access_?key|auth_?token|client_?secret)["']?\s*[:=]\s*["']?)([^\s"'\\&;,]{4,})`),
	regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.\-]*://[^/\s:@"']+:)([^@\s/"']{3,})(@)`),
	regexp.MustCompile(`(\s-u\s*["']?[^:\s"']+:)([^\s"']{3,})`),
}

// RedactText masks every secret found in s: provider-format tokens (all
// SECRET-* rule patterns) and generic credentials such as Authorization
// headers, --password=... flags and user:password@ URLs. It is applied to
// the match text of every finding, whatever rule produced it, so a secret
// cannot leak through a non-secret rule (e.g. a curl command line flagged
// by CMD-PIPE-SHELL that carries a token).
func RedactText(s string) string {
	if s == "" {
		return s
	}
	for i := range defaultRules {
		r := &defaultRules[i]
		if !r.Redact {
			continue
		}
		ms := r.Regex.FindAllStringSubmatchIndex(s, -1)
		if len(ms) == 0 {
			continue
		}
		var b strings.Builder
		last := 0
		for _, m := range ms {
			if r.Validate != nil && !r.Validate(s, m) {
				continue
			}
			lo, hi := m[0], m[1]
			if g := r.SecretGroup; g > 0 && 2*g+1 < len(m) && m[2*g] >= 0 {
				lo, hi = m[2*g], m[2*g+1]
			}
			if lo < last || strings.Contains(s[lo:hi], "…") {
				continue
			}
			b.WriteString(s[last:lo])
			b.WriteString(RedactSecret(s[lo:hi]))
			last = hi
		}
		if last > 0 {
			b.WriteString(s[last:])
			s = b.String()
		}
	}
	for _, re := range genericCredentialPatterns {
		s = re.ReplaceAllStringFunc(s, func(m string) string {
			sub := re.FindStringSubmatch(m)
			if len(sub) < 3 || strings.Contains(sub[2], "…") || isCredentialPlaceholder(sub[2]) {
				return m
			}
			return sub[1] + RedactSecret(sub[2]) + strings.Join(sub[3:], "")
		})
	}
	return s
}

// isCredentialPlaceholder reports whether a credential-looking value is an
// obvious variable reference or placeholder that need not be masked.
func isCredentialPlaceholder(v string) bool {
	return strings.HasPrefix(v, "$") || strings.HasPrefix(v, "%") || strings.HasPrefix(v, "<") ||
		strings.HasPrefix(v, "{") || strings.HasPrefix(v, "os.") || strings.HasPrefix(v, "process.")
}
