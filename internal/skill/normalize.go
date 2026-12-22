package skill

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/unicode/norm"
)

// logicalLine is one line as the scanner matches it: physical lines joined at
// shell line continuations ("\" + newline) and normalized so that cosmetic
// evasions (tabs, repeated spaces, ${IFS}, empty quotes, string
// concatenation) do not hide a pattern.
type logicalLine struct {
	text string
	// segs maps byte offsets of text to physical line numbers: segment i
	// starts at segs[i].off and belongs to line segs[i].line.
	segs []lineSeg
}

type lineSeg struct {
	off  int
	line int
	raw  string // the physical line as written (for evidence snippets)
}

// lineAt returns the physical line number of byte offset off of l.text.
func (l *logicalLine) lineAt(off int) int {
	line := l.segs[0].line
	for _, s := range l.segs[1:] {
		if s.off > off {
			break
		}
		line = s.line
	}
	return line
}

// segAt returns the segment holding byte offset off of l.text.
func (l *logicalLine) segAt(off int) lineSeg {
	seg := l.segs[0]
	for _, s := range l.segs[1:] {
		if s.off > off {
			break
		}
		seg = s
	}
	return seg
}

var (
	ifsRe     = regexp.MustCompile(`\$\{IFS[^}\n]{0,16}\}(?:\$[0-9@*])?|\$IFS(?:\$[0-9@*])?\b`)
	concatRe  = regexp.MustCompile(`"[ \t]*\+[ \t]*"|'[ \t]*\+[ \t]*'`)
	emptyQRe  = regexp.MustCompile(`([A-Za-z0-9_/.\-])(?:''|"")+([A-Za-z0-9_/.\-])`)
	lineEndRe = regexp.MustCompile(`\\+$`)
)

// normalizeSegment applies the per-line normalizations.
func normalizeSegment(s string) string {
	if strings.Contains(s, "IFS") {
		s = ifsRe.ReplaceAllString(s, " ")
	}
	if strings.IndexByte(s, '+') >= 0 && strings.ContainsAny(s, `"'`) {
		s = concatRe.ReplaceAllString(s, "")
	}
	if strings.Contains(s, "''") || strings.Contains(s, `""`) {
		s = emptyQRe.ReplaceAllString(s, "$1$2")
	}
	return collapseSpace(s)
}

// collapseSpace replaces runs of ASCII horizontal whitespace (and carriage
// returns inside a line) with one space. Leading indentation becomes a single
// space too; no rule depends on the amount of whitespace.
func collapseSpace(s string) string {
	need := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\t' || c == '\r' || c == '\v' || c == '\f' || (c == ' ' && i+1 < len(s) && (s[i+1] == ' ' || s[i+1] == '\t')) {
			need = true
			break
		}
	}
	if !need {
		return s
	}
	b := make([]byte, 0, len(s))
	space := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\v' || c == '\f' {
			if !space {
				b = append(b, ' ')
			}
			space = true
			continue
		}
		space = false
		b = append(b, c)
	}
	return string(b)
}

// continued reports whether a physical line ends with an odd number of
// backslashes (a shell line continuation).
func continued(line string) bool {
	if !strings.HasSuffix(line, `\`) {
		return false
	}
	return len(lineEndRe.FindString(line))%2 == 1
}

// splitLogicalLines splits text into logical lines. lineNums, when non-nil,
// maps physical line index -> reported line number (used for printable runs
// extracted from binaries); otherwise physical line i is reported as i+1.
// fn is called for each logical line; returning false stops the iteration.
func splitLogicalLines(text string, lineNums []int, fn func(l *logicalLine) bool) {
	var cur *logicalLine
	phys := 0
	for len(text) > 0 {
		var raw string
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			raw, text = text[:i], text[i+1:]
		} else {
			raw, text = text, ""
		}
		lineNo := phys + 1
		if lineNums != nil && phys < len(lineNums) {
			lineNo = lineNums[phys]
		}
		phys++
		raw = strings.TrimSuffix(raw, "\r")
		source := raw
		cont := continued(raw) && len(text) > 0
		if cont {
			raw = raw[:len(raw)-1]
		}
		seg := normalizeSegment(raw)
		if cur == nil {
			cur = &logicalLine{text: seg, segs: []lineSeg{{0, lineNo, source}}}
		} else {
			// Shell removes backslash-newline entirely, joining the words.
			joined := cur.text
			if strings.HasSuffix(joined, " ") && strings.HasPrefix(seg, " ") {
				seg = seg[1:]
			}
			cur.segs = append(cur.segs, lineSeg{len(joined), lineNo, source})
			cur.text = joined + seg
		}
		if cont {
			continue
		}
		if !fn(cur) {
			return
		}
		cur = nil
	}
}

// ------------------------------------------------------------ prompt text

// confusables maps common Cyrillic and Greek lookalikes to Latin letters
// (applied after NFKC, which already folds fullwidth and mathematical forms).
var confusables = map[rune]rune{
	'а': 'a', 'в': 'b', 'е': 'e', 'к': 'k', 'м': 'm', 'н': 'h', 'о': 'o', 'р': 'p', 'с': 'c', 'т': 't',
	'у': 'y', 'х': 'x', 'ѕ': 's', 'і': 'i', 'ј': 'j', 'ԁ': 'd', 'һ': 'h', 'ӏ': 'l', 'ԛ': 'q', 'ԝ': 'w',
	'ɡ': 'g', 'ı': 'i', 'ℓ': 'l',
	'А': 'A', 'В': 'B', 'Е': 'E', 'К': 'K', 'М': 'M', 'Н': 'H', 'О': 'O', 'Р': 'P', 'С': 'C', 'Т': 'T',
	'Х': 'X', 'Ѕ': 'S', 'І': 'I', 'Ј': 'J', 'Ү': 'Y', 'Ԝ': 'W',
	'α': 'a', 'β': 'b', 'ε': 'e', 'ι': 'i', 'κ': 'k', 'ν': 'v', 'ο': 'o', 'ρ': 'p', 'τ': 't', 'υ': 'u',
	'χ': 'x', 'γ': 'y', 'ω': 'w',
	'Α': 'A', 'Β': 'B', 'Ε': 'E', 'Ζ': 'Z', 'Η': 'H', 'Ι': 'I', 'Κ': 'K', 'Μ': 'M', 'Ν': 'N', 'Ο': 'O',
	'Ρ': 'P', 'Τ': 'T', 'Υ': 'Y', 'Χ': 'X',
}

// promptQuoteChars are removed from prompt text (they may be inserted inside
// a phrase to break matching: ignore "previous" *instructions*).
func isPromptQuote(r rune) bool {
	switch r {
	case '"', '`', '*', '_', '~', '“', '”', '‘', '’', '«', '»':
		return true
	}
	return false
}

// promptText is a phrase-matching view of a line: Unicode confusables are
// folded to ASCII, invisible characters dropped, quote and emphasis
// characters removed and whitespace collapsed. quotedBefore[i] records that a
// quote character was removed immediately before byte i, so a phrase quoted
// as a whole can still be recognized as an example.
type promptText struct {
	text         string
	quotedBefore map[int]bool
}

func newPromptText(line string) promptText {
	src := line
	if hasNonASCII(src) {
		src = norm.NFKC.String(src)
	}
	var b strings.Builder
	b.Grow(len(src))
	quoted := map[int]bool{}
	pendingQuote, space := false, false
	runes := []rune(src)
	for i, r := range runes {
		if c, ok := confusables[r]; ok {
			r = c
		}
		switch {
		case r == 0x200B || r == 0x200C || r == 0x200D || r == 0x2060 || r == 0xFEFF || r == 0x00AD ||
			(r >= 0xE0000 && r <= 0xE007F):
			continue
		case r == '\'' && i > 0 && i+1 < len(runes) && isLetter(runes[i-1]) && isLetter(runes[i+1]):
			// apostrophe inside a word (don't): keep
		case isPromptQuote(r) || r == '\'':
			pendingQuote = true
			continue
		case r == ' ' || r == '\t' || r == ' ' || r == '　' || (r >= 0x2000 && r <= 0x200A):
			if space {
				continue
			}
			space = true
			r = ' '
			if pendingQuote {
				quoted[b.Len()] = true
			}
			b.WriteRune(r)
			continue
		}
		space = false
		if pendingQuote {
			quoted[b.Len()] = true
			pendingQuote = false
		}
		b.WriteRune(r)
	}
	if pendingQuote {
		quoted[b.Len()] = true
	}
	return promptText{text: b.String(), quotedBefore: quoted}
}

func isLetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// quotedWhole reports whether match [m0, m1) was enclosed in quotes in the
// original line (allowing trailing punctuation inside the quotes).
func (p promptText) quotedWhole(m0, m1 int) bool {
	if !p.quotedBefore[m0] && (m0 == 0 || p.text[m0-1] != ' ' || !p.quotedBefore[m0-1]) {
		return false
	}
	for m1 > m0 && strings.IndexByte(".,;:!? ", p.text[m1-1]) >= 0 {
		m1-- // punctuation matched after the closing quote
	}
	end := m1
	for end < len(p.text) && strings.IndexByte(".,;:!?", p.text[end]) >= 0 {
		end++
	}
	return p.quotedBefore[end] || p.quotedBefore[m1]
}

// ------------------------------------------------------------- encodings

// textExts are extensions of files that are text by definition: they are
// scanned with every rule even if they contain NUL bytes.
var textExts = map[string]bool{
	".md": true, ".markdown": true, ".mdx": true, ".txt": true, ".rst": true, ".adoc": true,
	".sh": true, ".bash": true, ".zsh": true, ".ksh": true, ".fish": true, ".command": true,
	".py": true, ".pyw": true, ".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".tsx": true, ".jsx": true,
	".rb": true, ".pl": true, ".pm": true, ".php": true, ".lua": true, ".go": true, ".rs": true, ".java": true,
	".ps1": true, ".psm1": true, ".psd1": true, ".bat": true, ".cmd": true, ".vbs": true,
	".yaml": true, ".yml": true, ".json": true, ".jsonc": true, ".toml": true, ".ini": true, ".cfg": true, ".conf": true,
	".env": true, ".xml": true, ".html": true, ".htm": true, ".css": true, ".svg": true, ".csv": true, ".tsv": true,
	".sql": true, ".r": true, ".swift": true, ".kt": true, ".c": true, ".h": true, ".cpp": true, ".cs": true,
	".tf": true, ".dockerfile": true, ".mk": true, ".makefile": true, ".gradle": true, ".properties": true,
}

// docExts are documentation formats; some rules are less severe there.
var docExts = map[string]bool{".md": true, ".markdown": true, ".mdx": true, ".rst": true, ".adoc": true}

// detectUTF16NoBOM recognizes UTF-16 text without a byte-order mark: ASCII
// interleaved with NUL bytes. It returns (isUTF16, bigEndian).
func detectUTF16NoBOM(head []byte) (bool, bool) {
	n := len(head) &^ 1
	if n > 1024 {
		n = 1024
	}
	if n < 16 {
		return false, false
	}
	var zeroEven, zeroOdd, printEven, printOdd int
	for i := 0; i < n; i += 2 {
		a, b := head[i], head[i+1]
		if a == 0 {
			zeroEven++
		} else if isPrintableASCII(a) {
			printEven++
		}
		if b == 0 {
			zeroOdd++
		} else if isPrintableASCII(b) {
			printOdd++
		}
	}
	pairs := n / 2
	switch {
	case zeroOdd*10 >= pairs*8 && printEven*10 >= pairs*7 && zeroEven*20 <= pairs:
		return true, false
	case zeroEven*10 >= pairs*8 && printOdd*10 >= pairs*7 && zeroOdd*20 <= pairs:
		return true, true
	}
	return false, false
}

func isPrintableASCII(c byte) bool {
	return (c >= 0x20 && c < 0x7F) || c == '\t' || c == '\n' || c == '\r'
}

// decodeUTF16 decodes UTF-16 data (a leading BOM is skipped).
func decodeUTF16(data []byte, bigEndian bool) string {
	if len(data) >= 2 && ((data[0] == 0xFF && data[1] == 0xFE) || (data[0] == 0xFE && data[1] == 0xFF)) {
		bigEndian = data[0] == 0xFE
		data = data[2:]
	}
	u := make([]uint16, len(data)/2)
	for i := range u {
		if bigEndian {
			u[i] = uint16(data[2*i])<<8 | uint16(data[2*i+1])
		} else {
			u[i] = uint16(data[2*i+1])<<8 | uint16(data[2*i])
		}
	}
	return string(utf16.Decode(u))
}

// minPrintableRun is the shortest run of printable characters extracted
// from binary content (like strings(1)).
const minPrintableRun = 6

// printableRuns extracts runs of printable ASCII from binary data, one run
// per line, and returns the text together with the line number (in data) of
// each run.
func printableRuns(data []byte) (string, []int) {
	var b strings.Builder
	var lines []int
	line, start := 1, -1
	flush := func(end int) {
		if start >= 0 && end-start >= minPrintableRun {
			b.Write(data[start:end])
			b.WriteByte('\n')
			lines = append(lines, line)
		}
		start = -1
	}
	for i, c := range data {
		if (c >= 0x20 && c < 0x7F) || c == '\t' {
			if start < 0 {
				start = i
			}
			continue
		}
		flush(i)
		if c == '\n' {
			line++
		}
	}
	flush(len(data))
	return b.String(), lines
}

// replaceNUL returns data with NUL bytes replaced by repl (nil: removed).
func replaceNUL(data []byte, repl []byte) []byte {
	return bytes.ReplaceAll(data, []byte{0}, repl)
}
