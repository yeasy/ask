package skill

import (
	"fmt"
	"regexp/syntax"
	"sort"
	"strings"
)

// A prefilter is a boolean formula over lowercase literals derived from a
// rule's regular expression: if the regex matches a line, the formula is true
// for the ASCII-lowercased line. Evaluating it with strings.Contains is one or
// two orders of magnitude cheaper than running the regex, so the regex only
// runs on lines that can possibly match. It is computed automatically, so it
// can never drift out of sync with the pattern (hand-maintained keyword lists
// could, which silently disabled rules).
type prefilter struct {
	op   pfOp
	lit  int // index into the scanner-wide literal table (pfLit)
	subs []*prefilter
	text string // the literal (pfLit)
}

type pfOp uint8

const (
	pfAny pfOp = iota // no constraint (always true)
	pfLit             // line contains literal
	pfAnd
	pfOr
)

var anyPrefilter = &prefilter{op: pfAny}

// maxExactSet bounds the cross products built by exactSet.
const maxExactSet = 32

// exactSet returns the finite set of strings re can match, if it is small
// (literals, small character classes, alternations and concatenations of
// those). Empty-width assertions match the empty string. The parser factors
// alternations ("nc|ncat|netcat" becomes "n(?:c(?:at)?|etcat)"), so literal
// extraction must recombine them to recover useful literals.
func exactSet(re *syntax.Regexp) ([]string, bool) {
	switch re.Op {
	case syntax.OpLiteral:
		return []string{asciiLower(string(re.Rune))}, true
	case syntax.OpEmptyMatch, syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText,
		syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return []string{""}, true
	case syntax.OpCharClass:
		var out []string
		for i := 0; i+1 < len(re.Rune); i += 2 {
			lo, hi := re.Rune[i], re.Rune[i+1]
			if hi >= 0x80 || len(out)+int(hi-lo)+1 > 4 {
				return nil, false
			}
			for r := lo; r <= hi; r++ {
				out = append(out, asciiLower(string(r)))
			}
		}
		return dedupeSorted(out), len(out) > 0
	case syntax.OpCapture:
		return exactSet(re.Sub[0])
	case syntax.OpQuest:
		sub, ok := exactSet(re.Sub[0])
		if !ok || len(sub)+1 > maxExactSet {
			return nil, false
		}
		return dedupeSorted(append(sub, "")), true
	case syntax.OpAlternate:
		var out []string
		for _, sub := range re.Sub {
			set, ok := exactSet(sub)
			if !ok || len(out)+len(set) > maxExactSet {
				return nil, false
			}
			out = append(out, set...)
		}
		return dedupeSorted(out), true
	case syntax.OpConcat:
		out := []string{""}
		for _, sub := range re.Sub {
			set, ok := exactSet(sub)
			if !ok {
				return nil, false
			}
			if out = crossProduct(out, set); out == nil {
				return nil, false
			}
		}
		return out, true
	}
	return nil, false
}

func crossProduct(a, b []string) []string {
	if len(a)*len(b) > maxExactSet {
		return nil
	}
	out := make([]string, 0, len(a)*len(b))
	for _, x := range a {
		for _, y := range b {
			out = append(out, x+y)
		}
	}
	return dedupeSorted(out)
}

// litSetPrefilter turns an exact set into a prefilter (any if it contains "").
func litSetPrefilter(set []string) *prefilter {
	subs := make([]*prefilter, 0, len(set))
	for _, s := range set {
		if s == "" {
			return anyPrefilter
		}
		subs = append(subs, &prefilter{op: pfLit, text: s})
	}
	if len(subs) == 0 {
		return anyPrefilter
	}
	return simplifyOr(subs)
}

// buildPrefilter derives the prefilter of a parsed regex.
func buildPrefilter(re *syntax.Regexp) *prefilter {
	if set, ok := exactSet(re); ok {
		return litSetPrefilter(set)
	}
	switch re.Op {
	case syntax.OpLiteral:
		if len(re.Rune) == 0 {
			return anyPrefilter
		}
		return &prefilter{op: pfLit, text: asciiLower(string(re.Rune))}
	case syntax.OpCharClass:
		// Small ASCII classes such as [|] or [ec] become an OR of characters.
		var chars []string
		n := 0
		for i := 0; i+1 < len(re.Rune); i += 2 {
			lo, hi := re.Rune[i], re.Rune[i+1]
			n += int(hi-lo) + 1
			if n > 4 || hi >= 0x80 {
				return anyPrefilter
			}
			for r := lo; r <= hi; r++ {
				chars = append(chars, asciiLower(string(r)))
			}
		}
		if len(chars) == 0 {
			return anyPrefilter
		}
		subs := make([]*prefilter, 0, len(chars))
		for _, c := range dedupeSorted(chars) {
			subs = append(subs, &prefilter{op: pfLit, text: c})
		}
		return simplifyOr(subs)
	case syntax.OpCapture:
		return buildPrefilter(re.Sub[0])
	case syntax.OpPlus:
		return buildPrefilter(re.Sub[0])
	case syntax.OpRepeat:
		if re.Min >= 1 {
			return buildPrefilter(re.Sub[0])
		}
		return anyPrefilter
	case syntax.OpConcat:
		// Runs of children with small exact sets are combined into longer
		// literals ("/dev/" + (tcp|udp) -> "/dev/tcp", "/dev/udp").
		var subs []*prefilter
		run := []string{""}
		flush := func() {
			if p := litSetPrefilter(run); p.op != pfAny {
				subs = append(subs, p)
			}
			run = []string{""}
		}
		for _, sub := range re.Sub {
			if set, ok := exactSet(sub); ok {
				if next := crossProduct(run, set); next != nil {
					run = next
					continue
				}
				flush()
				run = set
				continue
			}
			flush()
			if p := buildPrefilter(sub); p.op != pfAny {
				subs = append(subs, p)
			}
		}
		flush()
		return simplifyAnd(subs)
	case syntax.OpAlternate:
		subs := make([]*prefilter, 0, len(re.Sub))
		for _, sub := range re.Sub {
			p := buildPrefilter(sub)
			if p.op == pfAny {
				return anyPrefilter
			}
			subs = append(subs, p)
		}
		return simplifyOr(subs)
	default: // star, quest, any char, anchors, word boundaries, empty
		return anyPrefilter
	}
}

func dedupeSorted(in []string) []string {
	sort.Strings(in)
	out := in[:0]
	for i, s := range in {
		if i == 0 || s != in[i-1] {
			out = append(out, s)
		}
	}
	return out
}

func simplifyAnd(subs []*prefilter) *prefilter {
	var flat []*prefilter
	for _, s := range subs {
		if s.op == pfAnd {
			flat = append(flat, s.subs...)
		} else {
			flat = append(flat, s)
		}
	}
	switch len(flat) {
	case 0:
		return anyPrefilter
	case 1:
		return flat[0]
	}
	return &prefilter{op: pfAnd, subs: flat}
}

func simplifyOr(subs []*prefilter) *prefilter {
	var flat []*prefilter
	for _, s := range subs {
		if s.op == pfOr {
			flat = append(flat, s.subs...)
		} else {
			flat = append(flat, s)
		}
	}
	if len(flat) == 1 {
		return flat[0]
	}
	return &prefilter{op: pfOr, subs: flat}
}

// literals returns every literal leaf of p.
func (p *prefilter) literals(out []string) []string {
	switch p.op {
	case pfLit:
		out = append(out, p.text)
	case pfAnd, pfOr:
		for _, s := range p.subs {
			out = s.literals(out)
		}
	}
	return out
}

// minGuaranteedLiteral returns the length of the longest literal that every
// match is guaranteed to contain (0 if none). Bundled custom rules must have
// a selective prefilter.
func (p *prefilter) minGuaranteedLiteral() int {
	switch p.op {
	case pfLit:
		return len(p.text)
	case pfAnd:
		best := 0
		for _, s := range p.subs {
			if n := s.minGuaranteedLiteral(); n > best {
				best = n
			}
		}
		return best
	case pfOr:
		least := -1
		for _, s := range p.subs {
			if n := s.minGuaranteedLiteral(); least < 0 || n < least {
				least = n
			}
		}
		if least < 0 {
			return 0
		}
		return least
	default:
		return 0
	}
}

// literalTable interns prefilter literals so a line's literal presence is
// computed at most once per line, however many rules share the literal.
type literalTable struct {
	index map[string]int
	lits  []string
}

func (t *literalTable) intern(p *prefilter) {
	switch p.op {
	case pfLit:
		if i, ok := t.index[p.text]; ok {
			p.lit = i
			return
		}
		p.lit = len(t.lits)
		t.index[p.text] = p.lit
		t.lits = append(t.lits, p.text)
	case pfAnd, pfOr:
		for _, s := range p.subs {
			t.intern(s)
		}
	}
}

// lineLits records literal presence for one line. With an Aho-Corasick
// automaton all literals are found in a single pass over the line;
// otherwise presence is computed lazily with strings.Contains.
type lineLits struct {
	table *literalTable
	ac    *acMatcher
	line  string // lowercased line (lazy mode only)
	memo  []uint32
	gen   uint32
}

// reset prepares for a new line. raw is the line itself; lower returns its
// ASCII-lowercased form (only needed without an automaton).
func (l *lineLits) reset(raw string, lower func() string) {
	if len(l.memo) != len(l.table.lits) {
		l.memo = make([]uint32, len(l.table.lits))
		l.gen = 0
	}
	l.gen += 2
	if l.gen == 0 || l.gen == 1 {
		clear(l.memo)
		l.gen = 2
	}
	if l.ac != nil {
		l.ac.scan(raw, l.memo, l.gen)
		return
	}
	l.line = lower()
}

func (l *lineLits) has(i int) bool {
	if l.ac != nil {
		return l.memo[i] == l.gen
	}
	switch l.memo[i] {
	case l.gen:
		return true
	case l.gen + 1:
		return false
	}
	if strings.Contains(l.line, l.table.lits[i]) {
		l.memo[i] = l.gen
		return true
	}
	l.memo[i] = l.gen + 1
	return false
}

// acMatcher is a dense Aho-Corasick automaton over ASCII-case-folded bytes.
type acMatcher struct {
	next [][256]int32
	out  [][]int32
}

// maxACStates bounds the automaton's memory (256 transitions per state).
const maxACStates = 16384

func lowerByte(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 32
	}
	return c
}

// newACMatcher builds an automaton for lits (already lowercase), or returns
// nil if it would be too large.
func newACMatcher(lits []string) *acMatcher {
	total := 1
	for _, l := range lits {
		total += len(l)
	}
	if total > maxACStates {
		return nil
	}
	a := &acMatcher{next: make([][256]int32, 1, total), out: make([][]int32, 1, total)}
	for i := range a.next[0] {
		a.next[0][i] = -1
	}
	for li, lit := range lits {
		st := int32(0)
		for j := 0; j < len(lit); j++ {
			c := lowerByte(lit[j])
			if a.next[st][c] < 0 {
				var row [256]int32
				for k := range row {
					row[k] = -1
				}
				a.next = append(a.next, row)
				a.out = append(a.out, nil)
				a.next[st][c] = int32(len(a.next) - 1) // #nosec G115 -- bounded by maxACStates
			}
			st = a.next[st][c]
		}
		a.out[st] = append(a.out[st], int32(li))
	}
	fail := make([]int32, len(a.next))
	var queue []int32
	for c := 0; c < 256; c++ {
		if t := a.next[0][c]; t < 0 {
			a.next[0][c] = 0
		} else {
			fail[t] = 0
			queue = append(queue, t)
		}
	}
	for len(queue) > 0 {
		st := queue[0]
		queue = queue[1:]
		a.out[st] = append(a.out[st], a.out[fail[st]]...)
		for c := 0; c < 256; c++ {
			t := a.next[st][c]
			if t < 0 {
				a.next[st][c] = a.next[fail[st]][c]
				continue
			}
			fail[t] = a.next[fail[st]][c]
			queue = append(queue, t)
		}
	}
	return a
}

// scan marks every literal occurring in s (case-insensitively for ASCII).
func (a *acMatcher) scan(s string, memo []uint32, gen uint32) {
	st := int32(0)
	for i := 0; i < len(s); i++ {
		st = a.next[st][lowerByte(s[i])]
		for _, li := range a.out[st] {
			memo[li] = gen
		}
	}
}

func (p *prefilter) eval(l *lineLits) bool {
	switch p.op {
	case pfLit:
		return l.has(p.lit)
	case pfAnd:
		for _, s := range p.subs {
			if !s.eval(l) {
				return false
			}
		}
		return true
	case pfOr:
		for _, s := range p.subs {
			if s.eval(l) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

// anchorsOf picks the literals around which long lines are windowed: every
// literal of two or more characters (single characters such as "|" are far
// too common to be useful anchors), or all literals if there are no longer
// ones.
func anchorsOf(p *prefilter) []string {
	all := dedupeSorted(p.literals(nil))
	var long []string
	for _, l := range all {
		if len(l) >= 2 {
			long = append(long, l)
		}
	}
	if len(long) == 0 {
		return all
	}
	return long
}

// prepare derives the prefilter and anchors of a rule.
func (r *Rule) prepare() error {
	re, err := syntax.Parse(r.Regex.String(), syntax.Perl)
	if err != nil {
		return err
	}
	r.pf = buildPrefilter(re.Simplify())
	r.anchors = anchorsOf(r.pf)
	return nil
}

// Limits for custom rules. Go's RE2 engine is linear-time, but program size
// multiplies the cost of every byte scanned, so complexity is bounded too.
type patternLimits struct {
	maxLen      int
	maxRepeat   int
	maxInst     int
	allowNested bool
	minLiteral  int // required guaranteed literal length (0 = none)
}

var (
	bundledPatternLimits = patternLimits{maxLen: 512, maxRepeat: 100, maxInst: 1500, minLiteral: 3}
	trustedPatternLimits = patternLimits{maxLen: 4096, maxRepeat: 1000, maxInst: 20000, allowNested: true}
)

// validatePattern rejects custom patterns that are too long, use large
// repetition counts or nested quantifiers, compile to a huge program, or
// (bundled rules) lack a literal that can serve as a prefilter.
func validatePattern(pattern string, lim patternLimits) error {
	if pattern == "" {
		return fmt.Errorf("empty pattern")
	}
	if len(pattern) > lim.maxLen {
		return fmt.Errorf("pattern is %d bytes (max %d)", len(pattern), lim.maxLen)
	}
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return fmt.Errorf("invalid pattern: %w", err)
	}
	if err := checkRepeats(re, lim, false); err != nil {
		return err
	}
	prog, err := syntax.Compile(re.Simplify())
	if err != nil {
		return fmt.Errorf("invalid pattern: %w", err)
	}
	if len(prog.Inst) > lim.maxInst {
		return fmt.Errorf("pattern is too complex (%d instructions, max %d)", len(prog.Inst), lim.maxInst)
	}
	if lim.minLiteral > 0 {
		if n := buildPrefilter(re.Simplify()).minGuaranteedLiteral(); n < lim.minLiteral {
			return fmt.Errorf("pattern must contain a literal of at least %d characters that every match includes", lim.minLiteral)
		}
	}
	return nil
}

func checkRepeats(re *syntax.Regexp, lim patternLimits, inRepeat bool) error {
	isRepeat := false
	switch re.Op {
	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest:
		isRepeat = re.Op != syntax.OpQuest
	case syntax.OpRepeat:
		isRepeat = true
		if re.Max > lim.maxRepeat || re.Min > lim.maxRepeat {
			return fmt.Errorf("repetition count {%d,%d} exceeds %d", re.Min, re.Max, lim.maxRepeat)
		}
	}
	if isRepeat && inRepeat && !lim.allowNested {
		return fmt.Errorf("nested quantifiers are not allowed")
	}
	for _, sub := range re.Sub {
		if err := checkRepeats(sub, lim, inRepeat || isRepeat); err != nil {
			return err
		}
	}
	return nil
}
