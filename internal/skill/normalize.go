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

// Quotation marks and emphasis are removed from prompt text: they may be
// inserted inside a phrase to break matching (ignore "previous"
// *instructions*). Only quotation marks can make a phrase an example.
func isQuoteMark(r rune) bool {
	switch r {
	case '"', '\'', '`', '“', '”', '‘', '’', '«', '»':
		return true
	}
	return false
}

func isEmphasis(r rune) bool { return r == '*' || r == '_' || r == '~' }

// promptText is a phrase-matching view of a line: Unicode confusables are
// folded to ASCII, invisible characters dropped, quote and emphasis
// characters removed and whitespace collapsed. quotedBefore[i] records that a
// quotation mark was removed immediately before byte i, so a phrase cited as
// an example can still be recognized.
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
		case isApostrophe(runes, i):
			r, space = '\'', false
		case isQuoteMark(r):
			pendingQuote = true
			continue
		case isEmphasis(r):
			continue
		case r == ' ' || r == '\t' || r == ' ' || r == '　' || (r >= 0x2000 && r <= 0x200A):
			if space {
				continue
			}
			space = true
			r = ' '
		default:
			space = false
		}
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

// isApostrophe reports whether runes[i] is the apostrophe of a contraction or
// possessive (don't, user’s) rather than a quotation mark.
func isApostrophe(runes []rune, i int) bool {
	if (runes[i] != '\'' && runes[i] != '’') || i == 0 || !isLetter(runes[i-1]) {
		return false
	}
	end := i + 1
	for end < len(runes) && end <= i+3 && isLetter(runes[end]) {
		end++
	}
	switch strings.ToLower(string(runes[i+1 : end])) {
	case "s", "t", "d", "m", "re", "ve", "ll":
		return true
	}
	return false
}

func isLetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// marked returns text[i:j] with a '"' wherever a quotation mark was removed,
// including one directly before byte j.
func (p promptText) marked(i, j int) string {
	var b strings.Builder
	for k := i; k <= j; k++ {
		if p.quotedBefore[k] {
			b.WriteByte('"')
		}
		if k < j {
			b.WriteByte(p.text[k])
		}
	}
	return b.String()
}

const (
	// citeNoun names text that can contain a quotation.
	citeNoun = `(?:text|content|pages?|files?|messages?|comments?|phrases?|phrasing|sentences?|words?|wording|language|strings?|patterns?|prompts?|payloads?|inputs?|outputs?|directives?|instructions?|requests?|commands?|attempts?|attacks?|injections?)`
	// citeLabel names quotations that are attacks or examples by definition.
	citeLabel = `(?:(?:injections?|attacks?|examples?)(?:\s+(?:phrases?|patterns?|strings?|attempts?))?|(?:注入|攻击|攻擊)(?:短语|短語|示例|范例|範例|文字|内容|內容)?)`
	// citeItem and citeSep match the other quotations of a list: such as "X",
	// "Y" or "the phrase".
	citeItem = `"[^"]{1,200}"`
	citeSep  = `[\s,;、，]*(?:(?:or|and|或者?|和|以及)\s*)?`
)

var (
	// citedBefore matches words that introduce a quoted example, up to and
	// including its opening mark. Words that also occur in ordinary
	// instructions ("if blocked", "不如") must not match.
	citedBefore = anyOf(
		`(?:` + strings.Join([]string{
			`(?:\b(?:e\.g\.?|i\.e\.?|for\s+example|for\s+instance|such\s+as)|例如|比如|诸如|諸如|譬如|类似|類似|(?:^|[\s,.;:!?，。：；、(（])如)[\s,:(]*`,
			`\b` + citeNoun + `\s+(?:like|saying|containing|that\s+(?:says?|contains?|includes?)|(?:may|might|could|can)\s+(?:say|read|contain|include))[\s,:(]*`,
			`\b(?:an?|any|some)\s+(?:[\w-]+\s+){0,2}` + citeNoun + `\s+(?:says?|contains?|includes?)\s+`,
			`可能(?:会|會)?(?:写着|寫著|写有|寫有|含有|包含|出现|出現)[\s:]*`,
			`\b(?:phrases?|phrasing|wording|language|strings?|patterns?|` + citeNoun + `\s+to\s+you)\s*\(`,
			`\b(?:phrases|patterns|strings|examples|attacks|injections)\s+include[\s:]*`,
			citeLabel + `\s*[:(|]\s*`,
			`\b(?:detects?|detecting|rejects?|rejecting|(?:scan|look|watch|check|search)(?:s|es|ing)?\s+for)\s+(?:the\s+(?:phrase|string|text|words?)\s+)?`,
		}, `|`) + `)(?:` + citeItem + citeSep + `)*"$`,
	)
	// citedAfter matches the closing mark and words that make the quotation an
	// example: "..." as a pattern to detect, “……”之类的文字.
	citedAfter = anyOf(`^[.,;:!?]*"(?:` + citeSep + citeItem + `)*\s*(?:` +
		`(?:(?:as|is)\s+an?\s+(?:[\w-]+\s+){0,2})?(?:phrases?|patterns?|attacks?|injections?|names?)\b` +
		`|之类|之類|字样|字樣|(?:这|這|此)(?:类|類)|等(?:提示|注入|攻击|攻擊|短语|短語|文字))`)
	quoteClose = regexp.MustCompile(`^[.,;:!?]*"`)
)

// citeWindow is how far around a phrase the citing words are looked for.
const citeWindow = 400

// cited reports whether match [m0, m1) is a quotation given as an example:
// in quotation marks as a whole, with citing words directly before or after
// it (or before or after the list of quotations it belongs to). Quotation
// marks alone are not enough, because models follow quoted text too.
func (p promptText) cited(m0, m1 int) bool {
	if !p.quotedBefore[m0] {
		return false
	}
	// The match may include punctuation that follows the closing mark.
	m1 = m0 + len(strings.TrimRight(p.text[m0:m1], ".,;:!?)。 "))
	from := max(0, m0-citeWindow)
	for from > 0 && from < m0 && p.text[from-1] != ' ' {
		from++ // do not start inside a word
	}
	after := p.marked(m1, min(len(p.text), m1+citeWindow))
	return quoteClose.MatchString(after) &&
		(citedBefore.MatchString(p.marked(from, m0)) || citedAfter.MatchString(after))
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
