package skill

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	// segmentSize is the maximum number of bytes matched at once. Longer lines
	// (minified code, single-line payloads) are scanned in overlapping windows
	// so that nothing is skipped.
	segmentSize = 64 * 1024
	// segmentOverlap must exceed the longest match we need to find across a
	// window boundary.
	segmentOverlap = 4096
	// sniffSize is how much of a file is inspected for binary detection.
	sniffSize = 8192
	// maxMatchDisplay bounds the match text kept in a finding.
	maxMatchDisplay = 200
	// maxFindingsPerRuleFile caps repeated matches of one rule in one file.
	maxFindingsPerRuleFile = 50
	// maxBinaryScanSize is the largest unrecognized binary whose content is
	// scanned; text files are always scanned in full (within the budget).
	maxBinaryScanSize = 8 << 20
)

// scanner holds the state of one skill scan.
type scanner struct {
	root    string
	opts    ScanOptions
	rules   []Rule
	bundled *CheckConfig
	user    *CheckConfig
	res     *CheckResult

	files          int
	bytes          int64
	fileLimitHit   bool
	budgetFiles    []string
	seen           map[string]bool
	perRuleFile    map[string]int
	overflowCounts map[string]int
}

func newScanner(root string, opts ScanOptions) *scanner {
	return &scanner{
		root:           root,
		opts:           opts,
		user:           opts.UserConfig,
		res:            &CheckResult{SkillName: filepath.Base(root), Findings: []Finding{}},
		seen:           make(map[string]bool),
		perRuleFile:    make(map[string]int),
		overflowCounts: make(map[string]int),
	}
}

// checkFormat validates SKILL.md and records format findings (category "format").
func (s *scanner) checkFormat(dirName string) {
	if !FindSkillMD(s.root) {
		s.add(builtinFinding("SKILL-FORMAT-MISSING", "SKILL.md", 0, "", ""), nil)
		return
	}
	meta, err := ParseSkillMD(s.root)
	if err != nil {
		s.add(builtinFinding("SKILL-FORMAT-FRONTMATTER", "SKILL.md", 1, "",
			"SKILL.md frontmatter is invalid: "+err.Error()), nil)
		return
	}
	if meta.Name != "" {
		s.res.SkillName = meta.Name
	}
	for _, ve := range ValidateMeta(meta, dirName) {
		f := builtinFinding("SKILL-FORMAT-"+strings.ToUpper(ve.Field), "SKILL.md", 0, ve.Field, ve.Message)
		f.Severity, f.Category, f.Remediation = formatSeverity(ve.Severity), CategoryFormat, formatRemediation
		s.add(f, nil)
	}
}

// formatSeverity maps SKILL.md validation severities onto check findings.
// A malformed SKILL.md breaks the skill but is not a security vulnerability,
// so spec violations are WARNINGs (they fail --ci) and advisory checks are INFO;
// CRITICAL is reserved for security findings.
func formatSeverity(s Severity) Severity {
	if s == SeverityCritical {
		return SeverityWarning
	}
	return SeverityInfo
}

// loadBundledConfig loads .askcheck.yaml from the skill root (untrusted).
func (s *scanner) loadBundledConfig() {
	cfg, err := LoadCheckConfig(s.root)
	if err != nil {
		s.add(builtinFinding("CONFIG-BUNDLED-INVALID", ".askcheck.yaml", 0, truncateMatch(err.Error()), ""), nil)
		cfg = nil
	}
	// If the user explicitly passed this very file as trusted config, it is not "bundled".
	if cfg != nil && s.user != nil && s.user.path != "" {
		if a, e1 := os.Stat(cfg.path); e1 == nil {
			if b, e2 := os.Stat(s.user.path); e2 == nil && os.SameFile(a, b) {
				cfg = nil
			}
		}
	}
	if cfg != nil {
		cfg.SkillBundled = true
		s.bundled = cfg
	}
	s.rules = s.bundled.BuildRules()
	if s.user != nil {
		s.rules = append(s.rules, s.user.BuildRules()[len(defaultRules):]...)
	}

	if s.bundled == nil {
		return
	}
	// Report what a bundled config tried to do but is not allowed to.
	sev := make(map[string]Severity, len(s.rules))
	for _, r := range s.rules {
		sev[strings.ToUpper(r.ID)] = r.Severity
	}
	var refused []string
	for _, id := range s.bundled.Ignore {
		if strings.HasSuffix(id, "*") || sev[strings.ToUpper(id)] != SeverityInfo {
			refused = append(refused, "ignore "+id)
		}
	}
	for _, p := range s.bundled.IgnorePaths {
		refused = append(refused, "ignore_paths "+p)
	}
	if len(s.bundled.Suppressions) > 0 {
		refused = append(refused, "suppressions")
	}
	if s.bundled.AllowInlineCritical {
		refused = append(refused, "allow_inline_critical")
	}
	if len(refused) > 0 {
		s.add(builtinFinding("CONFIG-BUNDLED-RESTRICTED", filepath.Base(s.bundled.path), 0,
			truncateMatch(strings.Join(refused, ", ")), ""), nil)
	}
}

// walk visits every entry under the skill root. Only .git is skipped.
func (s *scanner) walk() {
	err := filepath.WalkDir(s.root, func(path string, d fs.DirEntry, err error) error {
		rel := s.rel(path)
		if err != nil {
			if path == s.root {
				return err
			}
			s.scanProblem(rel, err)
			return nil
		}
		if d.IsDir() {
			if path != s.root && d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		s.files++
		if s.files > s.opts.MaxFiles {
			s.fileLimitHit = true
			return filepath.SkipAll
		}
		switch t := d.Type(); {
		case t&fs.ModeSymlink != 0:
			s.checkSymlink(path, rel)
		case t.IsRegular():
			s.scanRegularFile(path, rel)
		default:
			s.add(builtinFinding("FILE-SPECIAL", rel, 0, t.String(), ""), nil)
			s.res.Stats.FilesNotScanned++
		}
		return nil
	})
	if err != nil {
		s.scanProblem(".", err)
	}
}

func (s *scanner) finish() *CheckResult {
	if s.fileLimitHit {
		s.add(builtinFinding("SCAN-FILE-LIMIT", "", 0, "",
			fmt.Sprintf("Skill contains more than %d files; the remaining files were not scanned", s.opts.MaxFiles)), nil)
	}
	if len(s.budgetFiles) > 0 {
		shown := s.budgetFiles
		if len(shown) > 5 {
			shown = shown[:5]
		}
		s.add(builtinFinding("SCAN-BUDGET-EXCEEDED", s.budgetFiles[0], 0, truncateMatch(strings.Join(shown, ", ")),
			fmt.Sprintf("Skill content exceeds the %d-byte scan budget; %d file(s) were not fully scanned",
				s.opts.MaxTotalBytes, len(s.budgetFiles))), nil)
		s.res.Stats.FilesNotScanned += len(s.budgetFiles)
	}
	keys := make([]string, 0, len(s.overflowCounts))
	for k := range s.overflowCounts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts := strings.SplitN(k, "\x00", 2)
		s.res.Findings = append(s.res.Findings, builtinFinding("SCAN-FINDINGS-TRUNCATED", parts[1], 0, parts[0],
			fmt.Sprintf("%d more match(es) of %s in this file were not listed", s.overflowCounts[k], parts[0])))
	}
	for i := range s.res.Findings {
		s.res.Findings[i].Module = s.res.SkillName
	}
	for i := range s.res.Suppressed {
		s.res.Suppressed[i].Module = s.res.SkillName
	}
	s.res.ScannedModules = []string{s.res.SkillName}
	s.res.Stats.BytesScanned = s.bytes
	return s.res
}

func (s *scanner) rel(path string) string {
	rel, err := filepath.Rel(s.root, path)
	if err != nil {
		return filepath.ToSlash(filepath.Base(path))
	}
	return filepath.ToSlash(rel)
}

func (s *scanner) scanProblem(rel string, err error) {
	s.add(builtinFinding("SCAN-UNREADABLE", rel, 0, truncateMatch(errString(err)), ""), nil)
	s.res.Stats.FilesNotScanned++
}

func errString(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Op + ": " + pe.Err.Error()
	}
	return err.Error()
}

// ------------------------------------------------------------- symlinks

var sensitiveLinkTarget = regexp.MustCompile(`(?i)(?:^|/)\.(?:ssh|aws|gnupg|kube|docker|netrc|git-credentials|npmrc|pypirc|config/gh)(?:/|$)|/etc/(?:passwd|shadow|sudoers)|(?:^|/)id_(?:rsa|dsa|ecdsa|ed25519)\b|(?:^|/)\.env(?:\.|$)|Keychains|(?:^|/)credentials(?:\.json)?$|/proc/self/environ`)

func (s *scanner) checkSymlink(path, rel string) {
	s.res.Stats.FilesNotScanned++
	target, err := os.Readlink(path)
	if err != nil {
		s.scanProblem(rel, err)
		return
	}
	resolved := target
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(path), resolved)
	}
	resolved = filepath.Clean(resolved)
	escapes := !within(s.root, resolved)
	if ev, evErr := filepath.EvalSymlinks(path); evErr == nil {
		if !within(s.root, ev) {
			escapes = true
		}
		resolved = ev
	}
	match := truncateMatch(rel + " -> " + target)
	switch {
	case escapes && (sensitiveLinkTarget.MatchString(filepath.ToSlash(target)) || sensitiveLinkTarget.MatchString(filepath.ToSlash(resolved))):
		s.add(builtinFinding("FILE-SYMLINK-SENSITIVE", rel, 0, match, ""), nil)
	case escapes:
		s.add(builtinFinding("FILE-SYMLINK-ESCAPE", rel, 0, match, ""), nil)
	default:
		s.add(builtinFinding("FILE-SYMLINK", rel, 0, match, ""), nil)
	}
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel))
}

// ---------------------------------------------------------------- files

func (s *scanner) scanRegularFile(path, rel string) {
	f, err := os.Open(path)
	if err != nil {
		s.scanProblem(rel, err)
		return
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		s.scanProblem(rel, err)
		return
	}
	if !fi.Mode().IsRegular() {
		s.res.Stats.FilesNotScanned++
		return
	}

	ext := strings.ToLower(filepath.Ext(rel))
	if suspiciousExts[ext] {
		s.add(builtinFinding("FILE-SUSPICIOUS-EXT", rel, 0, filepath.Base(rel),
			fmt.Sprintf("Compiled or executable file type: %s", ext)), nil)
	}

	head := make([]byte, sniffSize)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		s.scanProblem(rel, err)
		return
	}
	head = head[:n]
	if n == 0 {
		s.res.Stats.FilesScanned++
		return
	}

	kind := sniffKind(head)
	if want, ok := extMagic[ext]; ok && !want(head) {
		s.add(builtinFinding("FILE-EXT-MISMATCH", rel, 0, kind.name,
			fmt.Sprintf("File content (%s) does not match its %s extension", kind.name, ext)), nil)
	}

	if kind.executable {
		s.add(builtinFinding("FILE-EXECUTABLE-BINARY", rel, 0, kind.name,
			"Compiled executable or bytecode ("+kind.name+") cannot be reviewed"), nil)
		if dataExts[ext] {
			s.add(builtinFinding("FILE-DISGUISED-BINARY", rel, 0, kind.name,
				fmt.Sprintf("Executable (%s) disguised with a %s extension", kind.name, ext)), nil)
		}
	}

	genuine := extMagic[ext] != nil && extMagic[ext](head)
	switch {
	case kind.utf16:
		s.scanUTF16(io.MultiReader(bytes.NewReader(head), f), rel)
	case genuine && !kind.executable:
		// A genuine image/font/archive/media/document file: not text.
		if archiveExts[ext] {
			s.add(builtinFinding("FILE-ARCHIVE", rel, 0, kind.name, ""), nil)
		}
		s.res.Stats.FilesNotScanned++
	case kind.binary && !kind.executable && fi.Size() > maxBinaryScanSize:
		// Large opaque data (model weights, databases): reported, but not
		// allowed to exhaust the budget reserved for reviewable content.
		s.add(builtinFinding("FILE-LARGE-BINARY", rel, 0, fmt.Sprintf("%d bytes", fi.Size()), ""), nil)
		s.res.Stats.FilesNotScanned++
	default:
		s.scanStream(io.MultiReader(bytes.NewReader(head), f), rel, ext, kind.binary)
	}
}

// scanUTF16 decodes a UTF-16 file (bounded by the remaining budget) and scans it as text.
func (s *scanner) scanUTF16(r io.Reader, rel string) {
	remaining := s.opts.MaxTotalBytes - s.bytes
	if remaining <= 0 {
		s.budgetFiles = append(s.budgetFiles, rel)
		return
	}
	data, err := io.ReadAll(io.LimitReader(r, remaining+1))
	if err != nil {
		s.scanProblem(rel, err)
		return
	}
	if int64(len(data)) > remaining {
		data = data[:remaining]
		s.budgetFiles = append(s.budgetFiles, rel)
	}
	s.bytes += int64(len(data))
	bigEndian := len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF
	if len(data) >= 2 {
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
	text := string(utf16.Decode(u))
	s.res.Stats.FilesScanned++
	s.scanLines(strings.NewReader(text), rel, strings.ToLower(filepath.Ext(rel)), false)
}

// scanStream scans content under the byte budget.
func (s *scanner) scanStream(r io.Reader, rel, ext string, binary bool) {
	remaining := s.opts.MaxTotalBytes - s.bytes
	if remaining <= 0 {
		s.budgetFiles = append(s.budgetFiles, rel)
		return
	}
	lr := &io.LimitedReader{R: r, N: remaining}
	consumed := s.scanLines(lr, rel, ext, binary)
	s.bytes += consumed
	s.res.Stats.FilesScanned++
	if lr.N == 0 {
		// Budget exhausted: is there unscanned content left in this file?
		var one [1]byte
		if n, _ := r.Read(one[:]); n > 0 {
			s.budgetFiles = append(s.budgetFiles, rel)
		}
	}
}

// lineState carries per-line context across segments of one line.
type lineState struct {
	line        int
	offset      int               // byte offset of the current segment within its line
	directives  map[string]string // ask:ignore directives on the current line
	prevDirs    map[string]string // ... and on the previous line
	pending     []pendingFinding  // candidates awaiting the next line (Followup)
	pendingNext []pendingFinding
}

type pendingFinding struct {
	rule *Rule
	f    Finding
}

// scanLines reads r line by line (long lines in overlapping windows) and
// applies the rules. It returns the number of bytes consumed.
func (s *scanner) scanLines(r io.Reader, rel, ext string, binary bool) int64 {
	br := bufio.NewReaderSize(r, segmentSize)
	var consumed int64
	st := &lineState{line: 1}
	segBuf := make([]byte, 0, segmentSize+segmentOverlap)
	var carry []byte
	first := true

	for {
		chunk, err := br.ReadSlice('\n')
		consumed += int64(len(chunk))
		if len(chunk) > 0 {
			seg := append(append(segBuf[:0], carry...), chunk...)
			complete := err == nil
			text := seg
			if complete {
				text = bytes.TrimRight(text, "\r\n")
			}
			if first {
				text = bytes.TrimPrefix(text, []byte("\xef\xbb\xbf")) // UTF-8 BOM
				first = false
			}
			s.scanSegment(string(text), rel, ext, binary, st)
			if complete {
				st.nextLine()
				carry = carry[:0]
			} else {
				// Keep an overlap so matches spanning windows are still found.
				keep := segmentOverlap
				if keep > len(seg) {
					keep = len(seg)
				}
				st.offset += len(seg) - keep
				carry = append(make([]byte, 0, segmentOverlap), seg[len(seg)-keep:]...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				s.scanProblem(rel, err)
			}
			break
		}
	}
	return consumed
}

func (st *lineState) nextLine() {
	st.line++
	st.offset = 0
	st.prevDirs = st.directives
	st.directives = nil
	st.pending = st.pendingNext
	st.pendingNext = nil
}

var inlineDirective = regexp.MustCompile(`ask:ignore[ \t]+([A-Za-z0-9*][A-Za-z0-9_*\-]*(?:[ \t]*,[ \t]*[A-Za-z0-9*][A-Za-z0-9_*\-]*)*)(?:[ \t]+(?:--[ \t]*)?([^\r\n]*))?`)

func hasNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return true
		}
	}
	return false
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func (s *scanner) scanSegment(text, rel, ext string, binary bool, st *lineState) {
	// Resolve Followup candidates from the previous line.
	if len(st.pending) > 0 && st.offset == 0 {
		for _, p := range st.pending {
			if p.rule.Followup(text) {
				s.add(p.f, st.prevDirs)
			}
		}
		st.pending = nil
	}

	lower := asciiLower(text)
	if !binary && strings.Contains(lower, "ask:ignore") {
		for _, m := range inlineDirective.FindAllStringSubmatch(text, -1) {
			reason := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(m[2]), "*/->#"))
			for _, id := range strings.Split(m[1], ",") {
				if st.directives == nil {
					st.directives = make(map[string]string)
				}
				st.directives[strings.ToUpper(strings.TrimSpace(id))] = reason
			}
		}
	}
	nonASCII := hasNonASCII(text)

	for i := range s.rules {
		rule := &s.rules[i]
		if binary && !rule.ScanBinary {
			continue
		}
		if rule.nonASCII && !nonASCII {
			continue
		}
		if len(rule.SkipExts) > 0 && containsString(rule.SkipExts, ext) {
			continue
		}
		if len(rule.Keywords) == 0 || len(text) <= windowThreshold {
			if len(rule.Keywords) > 0 && !containsAny(lower, rule.Keywords) {
				continue
			}
			s.applyRule(rule, text, rel, st)
			continue
		}
		// Long line (minified code, single-line blobs): run the regex only
		// around keyword hits. NFA matching over a whole 64 KiB window for
		// every rule would make the scan an order of magnitude slower.
		for _, w := range keywordWindows(lower, rule.Keywords) {
			s.applyRule(rule, text[w[0]:w[1]], rel, st)
		}
	}
}

const (
	// windowThreshold is the segment length above which keyword windows are used.
	windowThreshold = 4096
	// windowBefore/windowAfter bound the context matched around a keyword hit.
	windowBefore = 1024
	windowAfter  = 4096
)

func containsAny(s string, keywords []string) bool {
	for _, k := range keywords {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

// keywordWindows returns merged [start, end) byte ranges around every
// occurrence of any keyword in lower.
func keywordWindows(lower string, keywords []string) [][2]int {
	var ws [][2]int
	for _, k := range keywords {
		for from := 0; ; {
			i := strings.Index(lower[from:], k)
			if i < 0 {
				break
			}
			i += from
			start, end := i-windowBefore, i+len(k)+windowAfter
			if start < 0 {
				start = 0
			}
			if end > len(lower) {
				end = len(lower)
			}
			ws = append(ws, [2]int{start, end})
			from = i + len(k)
		}
	}
	if len(ws) == 0 {
		return nil
	}
	sort.Slice(ws, func(a, b int) bool { return ws[a][0] < ws[b][0] })
	merged := ws[:1]
	for _, w := range ws[1:] {
		last := &merged[len(merged)-1]
		if w[0] <= last[1] {
			if w[1] > last[1] {
				last[1] = w[1]
			}
			continue
		}
		merged = append(merged, w)
	}
	return merged
}

// applyRule runs one rule over text (a line, or a window of a long line).
func (s *scanner) applyRule(rule *Rule, text, rel string, st *lineState) {
	for _, m := range rule.Regex.FindAllStringSubmatchIndex(text, -1) {
		accepted := rule.Validate == nil || rule.Validate(text, m)
		if !accepted && rule.Followup == nil {
			continue
		}
		key := fmt.Sprintf("%s\x00%s\x00%d", rule.ID, rel, st.line)
		if s.seen[key] {
			continue
		}
		s.seen[key] = true
		f := Finding{
			RuleID:      rule.ID,
			Severity:    rule.Severity,
			Category:    rule.Category,
			Description: rule.Description,
			Remediation: rule.Remediation,
			File:        rel,
			Line:        st.line,
			Match:       displayMatch(text, m, rule),
		}
		if !accepted {
			st.pendingNext = append(st.pendingNext, pendingFinding{rule: rule, f: f})
			continue
		}
		s.add(f, mergeDirectives(st.directives, st.prevDirs))
	}
}

func mergeDirectives(a, b map[string]string) map[string]string {
	if len(b) == 0 {
		return a
	}
	if len(a) == 0 {
		return b
	}
	out := make(map[string]string, len(a)+len(b))
	for k, v := range b {
		out[k] = v
	}
	for k, v := range a {
		out[k] = v
	}
	return out
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// displayMatch returns the text shown for a match: secrets are redacted,
// long matches are truncated.
func displayMatch(line string, m []int, rule *Rule) string {
	match := line[m[0]:m[1]]
	if rule.Redact {
		secret := group(line, m, rule.SecretGroup)
		if secret != "" {
			match = strings.Replace(match, secret, RedactSecret(secret), 1)
		}
	}
	return truncateMatch(strings.TrimSpace(match))
}

func truncateMatch(s string) string {
	if utf8.RuneCountInString(s) <= maxMatchDisplay {
		return s
	}
	r := []rune(s)
	return string(r[:maxMatchDisplay]) + "…"
}

// add records a finding, applying suppressions. directives are the inline
// ask:ignore directives in effect for the finding's line.
func (s *scanner) add(f Finding, directives map[string]string) {
	if f.File != "" && f.RuleID != "" && f.Line > 0 {
		k := f.RuleID + "\x00" + f.File
		s.perRuleFile[k]++
		if s.perRuleFile[k] > maxFindingsPerRuleFile {
			s.overflowCounts[k]++
			return
		}
	}

	// 1. Trusted user configuration may suppress anything.
	if sup := s.user.suppression(f, s.userRelPaths(f.File)); sup != nil {
		f.Suppression = sup
		s.res.Suppressed = append(s.res.Suppressed, f)
		return
	}
	// 2. A bundled config may only silence INFO findings.
	if s.bundled != nil && f.Severity == SeverityInfo && f.RuleID != "CONFIG-BUNDLED-RESTRICTED" && s.bundled.ignoresRule(f.RuleID) {
		f.Suppression = &Suppression{Kind: SuppressedByBundled, Source: ".askcheck.yaml (bundled)", Reason: "INFO rule ignored by the skill's own config"}
		s.res.Suppressed = append(s.res.Suppressed, f)
		return
	}
	// 3. Inline ask:ignore comments (author-controlled): non-CRITICAL only,
	//    unless a trusted config allows otherwise.
	if s.opts.HonorInline && len(directives) > 0 {
		allowCritical := s.user != nil && s.user.AllowInlineCritical
		if f.Severity != SeverityCritical || allowCritical {
			for id, reason := range directives {
				if ruleMatches(id, strings.ToUpper(f.RuleID)) && id != "*" {
					if reason == "" {
						reason = "suppressed inline"
					}
					f.Suppression = &Suppression{Kind: SuppressedByInline, Source: fmt.Sprintf("%s:%d", f.File, f.Line), Reason: reason}
					s.res.Suppressed = append(s.res.Suppressed, f)
					return
				}
			}
		}
	}
	s.res.Findings = append(s.res.Findings, f)
}

// userRelPaths returns the candidate paths used to match a trusted config's
// path patterns: relative to the skill root and relative to the config file.
func (s *scanner) userRelPaths(file string) []string {
	if s.user == nil {
		return nil
	}
	paths := []string{file}
	if s.opts.PathPrefix != "" && file != "" {
		paths = append(paths, filepath.ToSlash(filepath.Join(s.opts.PathPrefix, file)))
	}
	if s.user.dir != "" {
		abs := filepath.Join(s.root, filepath.FromSlash(file))
		if rel, err := filepath.Rel(s.user.dir, abs); err == nil && !strings.HasPrefix(rel, "..") {
			paths = append(paths, filepath.ToSlash(rel))
		}
	}
	return paths
}
