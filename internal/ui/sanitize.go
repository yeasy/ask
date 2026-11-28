package ui

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Sanitize makes untrusted text (file contents, SKILL.md fields, file names)
// safe to print on a single terminal line:
//
//   - ESC and every other C0/C1 control character is shown as a visible
//     escape such as \x1b, so ANSI/OSC sequences cannot move the cursor,
//     recolor, retitle the terminal or hide preceding output;
//   - newlines and carriage returns are escaped (\x0a, \x0d) so a value
//     cannot forge additional output lines; tabs become a space;
//   - invisible Unicode format characters (bidi overrides, zero-width
//     characters, tag characters, BOM) and line/paragraph separators are
//     shown escaped (e.g. \u202e) so they cannot reorder or conceal text;
//   - invalid UTF-8 bytes are shown as \xNN.
func Sanitize(s string) string {
	if isPlain(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case r == '\t':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			fmt.Fprintf(&b, `\x%02x`, r)
		case unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r):
			if r > 0xFFFF {
				fmt.Fprintf(&b, `\U%08x`, r)
			} else {
				fmt.Fprintf(&b, `\u%04x`, r)
			}
		default:
			b.WriteRune(r)
		}
		i += size
	}
	return b.String()
}

// isPlain reports whether s is printable ASCII (fast path).
func isPlain(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c >= 0x7f {
			return false
		}
	}
	return true
}
