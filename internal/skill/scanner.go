package skill

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// segmentSize is kept for tests: lines longer than longLineThreshold are
	// matched through anchor windows (see skeleton).
	segmentSize = 64 * 1024
	// sniffSize is how much of a file is inspected for type detection.
	sniffSize = 8192
	// maxMatchDisplay bounds the match text kept in a finding.
	maxMatchDisplay = 200
	// maxFindingsPerRuleFile caps listed matches of one rule in one file;
	// the rest are summarized by SCAN-FINDINGS-TRUNCATED.
	maxFindingsPerRuleFile = 50
	// maxBinaryScanSize is the largest unrecognized binary whose printable
	// strings are scanned; text files are always scanned in full (within the budget).
	maxBinaryScanSize = 8 << 20
	// maxMediaReadSize bounds how much of a genuine image/archive is read to
	// look for appended data.
	maxMediaReadSize = 64 << 20
	// longLineThreshold is the line length above which rules run on a
	// skeleton of the line built around their anchor literals.
	longLineThreshold = 8192
	// anchorWindow is the context kept on each side of an anchor literal.
	anchorWindow = 4096
	// deadlineCheckLines is how often (in lines) the deadline is checked.
	deadlineCheckLines = 256
)

// scanner holds the state of one skill scan.
type scanner struct {
	root    string
	opts    ScanOptions
	rules   []Rule
	lits    *literalTable
	bundled *CheckConfig
	user    *CheckConfig
	project *CheckConfig
	res     *CheckResult

	files        int
	bytes        int64
	fileLimitHit bool
	budgetFiles  []string
	seen         map[string]bool

	perRuleFile    map[string]int
	supPerRuleFile map[string]int
	overflow       map[string]*overflowInfo
	supOverflow    map[string]*overflowInfo
	projectRefused map[string]bool

	deadline time.Time
	timedOut bool

	lineLits   lineLits
	promptLits lineLits
}

type overflowInfo struct {
	count    int
	severity Severity
	category string
	sup      *Suppression
}

func newScanner(root string, opts ScanOptions) *scanner {
	s := &scanner{
		root:           root,
		opts:           opts,
		user:           opts.UserConfig,
		project:        opts.ProjectConfig,
		res:            &CheckResult{SkillName: filepath.Base(root), Findings: []Finding{}},
		seen:           make(map[string]bool),
		perRuleFile:    make(map[string]int),
		supPerRuleFile: make(map[string]int),
		overflow:       make(map[string]*overflowInfo),
		supOverflow:    make(map[string]*overflowInfo),
		projectRefused: make(map[string]bool),
	}
	if opts.Timeout > 0 {
		s.deadline = time.Now().Add(opts.Timeout)
	}
	return s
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
	fm := s.skillFrontmatter()
	for _, ve := range ValidateMeta(meta, dirName) {
		// Point at the offending frontmatter line; a missing field points
		// at the opening "---".
		line, text := fm.fieldLine(ve.Field)
		if line == 0 {
			line = max(fm.openLine, 1)
		}
		f := builtinFinding("SKILL-FORMAT-"+strings.ToUpper(ve.Field), "SKILL.md", line, truncateMatch(text), ve.Message)
		f.Severity, f.Category = formatSeverity(ve.Severity), CategoryFormat
		f.Remediation = formatRemediation
		if ve.Fix != "" {
			f.Remediation = ve.Fix + " " + formatSpecHint
		}
		s.add(f, nil)
	}
}

// skillFrontmatter re-reads the frontmatter of the skill's SKILL.md (already
// validated as a regular file) to locate fields for format findings.
func (s *scanner) skillFrontmatter() frontmatter {
	f, err := os.Open(filepath.Join(s.root, "SKILL.md"))
	if err != nil {
		return frontmatter{}
	}
	defer func() { _ = f.Close() }()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return frontmatter{}
	}
	fm, _ := scanFrontmatter(io.LimitReader(f, maxSkillFileSize), int(maxSkillFileSize))
	return fm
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

func sameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ai, e1 := os.Stat(a)
	bi, e2 := os.Stat(b)
	return e1 == nil && e2 == nil && os.SameFile(ai, bi)
}

// loadConfigs loads the skill's bundled .askcheck.yaml (untrusted), builds
// the rule set (built-ins plus valid custom rules of every config) and
// reports settings that a config is not allowed to use.
func (s *scanner) loadConfigs() {
	cfg, err := LoadCheckConfig(s.root)
	if err != nil {
		s.add(builtinFinding("CONFIG-BUNDLED-INVALID", ".askcheck.yaml", 0, truncateMatch(err.Error()), ""), nil)
		cfg = nil
	}
	// If the user passed this very file as a config, it is not "bundled".
	if cfg != nil && ((s.user != nil && sameFile(cfg.path, s.user.path)) || (s.project != nil && sameFile(cfg.path, s.project.path))) {
		cfg = nil
	}
	// A project config that lives inside the skill is the skill's own config.
	if s.project != nil && s.project.path != "" && within(s.root, s.project.path) {
		s.project = nil
	}
	if cfg != nil {
		cfg.SkillBundled = true
		s.bundled = cfg
	}

	s.rules = append(s.rules, defaultRules...)
	custom, rejected := s.bundled.customRules()
	s.rules = append(s.rules, custom...)
	if len(rejected) > 0 {
		s.add(builtinFinding("CONFIG-RULE-REJECTED", filepath.Base(s.bundled.path), 0,
			truncateMatch(strings.Join(rejected, "; ")), ""), nil)
	}
	for _, c := range []*CheckConfig{s.user, s.project} {
		if c == nil {
			continue
		}
		more, _ := c.customRules() // validated when the config was loaded
		s.rules = append(s.rules, more...)
	}
	s.lits = &literalTable{index: map[string]int{}}
	for i := range s.rules {
		r := &s.rules[i]
		if r.pf == nil {
			if err := r.prepare(); err != nil {
				r.pf, r.anchors = anyPrefilter, nil
			}
		}
		// Intern a private copy: prefilters of built-in rules are shared.
		r.pf = clonePrefilter(r.pf)
		s.lits.intern(r.pf)
	}
	ac := newACMatcher(s.lits.lits)
	s.lineLits.table, s.lineLits.ac = s.lits, ac
	s.promptLits.table, s.promptLits.ac = s.lits, ac

	if s.project != nil {
		var refused []string
		if s.project.AllowInlineCritical {
			refused = append(refused, "allow_inline_critical")
		}
		if s.project.AllowInlineIgnore {
			refused = append(refused, "allow_inline_ignore")
		}
		if len(refused) > 0 {
			f := builtinFinding("CONFIG-PROJECT-RESTRICTED", filepath.Base(s.project.path), 0,
				truncateMatch(strings.Join(refused, ", ")), "Project .askcheck.yaml uses settings only honored in --config or ~/.ask/askcheck.yaml")
			f.Severity = SeverityInfo
			s.add(f, nil)
		}
	}
	if s.bundled == nil {
		return
	}
	sev := make(map[string]Severity, len(s.rules))
	for _, r := range s.rules {
		sev[strings.ToUpper(r.ID)] = r.Severity
	}
	var refused []string
	for _, id := range s.bundled.Ignore {
		up := strings.ToUpper(strings.TrimSpace(id))
		if strings.HasSuffix(up, "*") {
			refused = append(refused, "ignore "+id)
			continue
		}
		sv, ok := sev[up]
		if !ok {
			sv, ok = sev[CustomRuleID(up)]
		}
		if !ok || sv != SeverityInfo {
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
	if s.bundled.AllowInlineIgnore {
		refused = append(refused, "allow_inline_ignore")
	}
	if len(refused) > 0 {
		s.add(builtinFinding("CONFIG-BUNDLED-RESTRICTED", filepath.Base(s.bundled.path), 0,
			truncateMatch(strings.Join(refused, ", ")), ""), nil)
	}
}

func clonePrefilter(p *prefilter) *prefilter {
	c := *p
	if len(p.subs) > 0 {
		c.subs = make([]*prefilter, len(p.subs))
		for i, sub := range p.subs {
			c.subs[i] = clonePrefilter(sub)
		}
	}
	return &c
}

// expired reports (and records once) that the scan deadline has passed.
func (s *scanner) expired() bool {
	if s.timedOut {
		return true
	}
	if s.deadline.IsZero() || time.Now().Before(s.deadline) {
		return false
	}
	s.timedOut = true
	s.res.Incomplete = true
	s.add(builtinFinding("SCAN-INCOMPLETE", "", 0, "",
		fmt.Sprintf("The scan did not finish within %s; the remaining content was not scanned", s.opts.Timeout)), nil)
	return true
}

// walk visits every entry under the skill root. Only the root's own .git
// directory is skipped; nested .git directories are reported and scanned.
func (s *scanner) walk() {
	err := filepath.WalkDir(s.root, func(path string, d fs.DirEntry, err error) error {
		rel := s.rel(path)
		if err != nil {
			s.scanProblem(rel, err)
			if path == s.root {
				return filepath.SkipAll
			}
			return nil
		}
		if s.expired() {
			return filepath.SkipAll
		}
		if d.IsDir() {
			if path != s.root && d.Name() == ".git" {
				if filepath.Dir(path) == s.root {
					return filepath.SkipDir
				}
				s.add(builtinFinding("FILE-NESTED-GIT", rel, 0, rel, ""), nil)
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
		s.res.Incomplete = true
		s.add(builtinFinding("SCAN-FILE-LIMIT", "", 0, "",
			fmt.Sprintf("Skill contains more than %d files; the remaining files were not scanned", s.opts.MaxFiles)), nil)
	}
	if len(s.budgetFiles) > 0 {
		s.res.Incomplete = true
		shown := s.budgetFiles
		if len(shown) > 5 {
			shown = shown[:5]
		}
		s.add(builtinFinding("SCAN-BUDGET-EXCEEDED", s.budgetFiles[0], 0, truncateMatch(strings.Join(shown, ", ")),
			fmt.Sprintf("Skill content exceeds the %d-byte scan budget; %d file(s) were not fully scanned",
				s.opts.MaxTotalBytes, len(s.budgetFiles))), nil)
		s.res.Stats.FilesNotScanned += len(s.budgetFiles)
	}
	s.res.Findings = append(s.res.Findings, truncationFindings(s.overflow)...)
	s.res.Suppressed = append(s.res.Suppressed, truncationFindings(s.supOverflow)...)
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

// truncationFindings summarizes capped matches. The summary carries the
// highest severity (and the category) of what it stands for, so truncation
// can never hide a CRITICAL finding from the exit code or the trust score.
func truncationFindings(m map[string]*overflowInfo) []Finding {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]Finding, 0, len(keys))
	for _, k := range keys {
		o := m[k]
		parts := strings.SplitN(k, "\x00", 2)
		f := builtinFinding("SCAN-FINDINGS-TRUNCATED", parts[1], 0, parts[0],
			fmt.Sprintf("%d more match(es) of %s in this file were not listed", o.count, parts[0]))
		f.Severity, f.Category = o.severity, o.category
		if o.sup != nil {
			sup := *o.sup
			f.Suppression = &sup
		}
		out = append(out, f)
	}
	return out
}

func (s *scanner) rel(path string) string {
	rel, err := filepath.Rel(s.root, path)
	if err != nil {
		return filepath.ToSlash(filepath.Base(path))
	}
	return filepath.ToSlash(rel)
}

// scanProblem records content that could not be read. Unreadable content
// makes the scan incomplete: it is CRITICAL and `ask check` exits 2.
func (s *scanner) scanProblem(rel string, err error) {
	s.res.Incomplete = true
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

// fileCtx describes how a file's content is matched.
type fileCtx struct {
	rel, ext string
	doc      bool // documentation (Markdown, reStructuredText, AsciiDoc)
	binary   bool // printable strings extracted from binary data
}

// readAll reads the rest of f after head, up to limit bytes in total. It
// reports whether the file had more content than limit.
func readAll(f io.Reader, head []byte, limit int64) ([]byte, bool, error) {
	if int64(len(head)) >= limit {
		return head[:limit], true, nil
	}
	rest, err := io.ReadAll(io.LimitReader(f, limit-int64(len(head))+1))
	if err != nil {
		return nil, false, err
	}
	data := append(head, rest...)
	if int64(len(data)) > limit {
		return data[:limit], true, nil
	}
	return data, false, nil
}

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

	fc := fileCtx{rel: rel, ext: ext, doc: docExts[ext]}
	genuine := extMagic[ext] != nil && extMagic[ext](head) && !kind.executable
	textLike := !kind.executable && (!kind.binary || textExts[ext] || bytes.HasPrefix(head, []byte("#!")))
	switch {
	case kind.utf16:
		data, ok := s.readBudget(f, head, rel)
		if !ok {
			return
		}
		s.scanText(decodeUTF16(data, false), nil, fc)
		s.res.Stats.FilesScanned++
	case genuine:
		s.scanMedia(f, head, fi.Size(), kind, fc)
	case textLike:
		data, ok := s.readBudget(f, head, rel)
		if !ok {
			return
		}
		s.scanTextBytes(data, fc)
		s.res.Stats.FilesScanned++
	case fi.Size() > maxBinaryScanSize:
		// Large opaque data (model weights, databases): reported, but not
		// allowed to exhaust the budget reserved for reviewable content.
		s.add(builtinFinding("FILE-LARGE-BINARY", rel, 0, fmt.Sprintf("%d bytes", fi.Size()), ""), nil)
		s.res.Stats.FilesNotScanned++
	default:
		data, ok := s.readBudget(f, head, rel)
		if !ok {
			return
		}
		if utf16, be := detectUTF16NoBOM(data); utf16 && !kind.executable {
			s.scanText(decodeUTF16(data, be), nil, fc)
		} else {
			s.scanBinary(data, fc)
		}
		s.res.Stats.FilesScanned++
	}
}

// readBudget reads a file under the remaining byte budget.
func (s *scanner) readBudget(f io.Reader, head []byte, rel string) ([]byte, bool) {
	remaining := s.opts.MaxTotalBytes - s.bytes
	if remaining <= 0 {
		s.budgetFiles = append(s.budgetFiles, rel)
		return nil, false
	}
	data, truncated, err := readAll(f, head, remaining)
	if err != nil {
		s.scanProblem(rel, err)
		return nil, false
	}
	if truncated {
		s.budgetFiles = append(s.budgetFiles, rel)
	}
	s.bytes += int64(len(data))
	return data, true
}

// scanTextBytes scans a text file. NUL bytes (used to make scanners treat a
// script as binary) are reported, and the content is matched both with the
// NULs replaced by spaces and with them removed.
func (s *scanner) scanTextBytes(data []byte, fc fileCtx) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if bytes.IndexByte(data, 0) < 0 {
		s.scanText(string(data), nil, fc)
		return
	}
	if utf16, be := detectUTF16NoBOM(data); utf16 {
		s.scanText(decodeUTF16(data, be), nil, fc)
		return
	}
	line := 1 + bytes.Count(data[:bytes.IndexByte(data, 0)], []byte{'\n'})
	s.add(builtinFinding("FILE-NUL-BYTES", fc.rel, line, "", ""), nil)
	s.scanText(string(replaceNUL(data, []byte{' '})), nil, fc)
	s.scanText(string(replaceNUL(data, nil)), nil, fc)
}

// scanBinary matches the printable strings of binary data. INFO-level rules
// are skipped: random bytes would make them noisy.
func (s *scanner) scanBinary(data []byte, fc fileCtx) {
	text, lines := printableRuns(data)
	fc.binary = true
	s.scanText(text, lines, fc)
}

// scanMedia handles genuine images, fonts, media and archives: their
// printable strings are scanned, and data appended after the end of a PNG,
// JPEG, GIF or ZIP container is reported and scanned in full.
func (s *scanner) scanMedia(f io.Reader, head []byte, size int64, kind fileKind, fc fileCtx) {
	if archiveExts[fc.ext] || kind.archive {
		s.add(builtinFinding("FILE-ARCHIVE", fc.rel, 0, kind.name, ""), nil)
	}
	if size > maxMediaReadSize {
		s.res.Stats.FilesNotScanned++
		return
	}
	data, _, err := readAll(f, head, maxMediaReadSize)
	if err != nil {
		s.scanProblem(fc.rel, err)
		return
	}
	s.res.Stats.FilesScanned++
	if size <= maxBinaryScanSize {
		s.scanBinary(data, fc)
	}
	off := appendedDataOffset(kind.name, data)
	if off < 0 {
		return
	}
	line := 1 + bytes.Count(data[:off], []byte{'\n'})
	s.add(builtinFinding("FILE-APPENDED-DATA", fc.rel, line, fmt.Sprintf("%d bytes after offset %d", len(data)-off, off), ""), nil)
	tail := data[off:]
	if remaining := s.opts.MaxTotalBytes - s.bytes; int64(len(tail)) > remaining {
		s.budgetFiles = append(s.budgetFiles, fc.rel)
		if remaining <= 0 {
			return
		}
		tail = tail[:remaining]
	}
	s.bytes += int64(len(tail))
	// Scan the appended data as text, keeping line numbers of the file.
	lines := make([]int, 0, bytes.Count(tail, []byte{'\n'})+1)
	for i := 0; i <= bytes.Count(tail, []byte{'\n'}); i++ {
		lines = append(lines, line+i)
	}
	if bytes.IndexByte(tail, 0) >= 0 {
		tail = replaceNUL(tail, []byte{' '})
	}
	s.scanText(string(tail), lines, fileCtx{rel: fc.rel, ext: fc.ext})
}

// --------------------------------------------------------------- matching

// textState carries per-file state across logical lines.
type textState struct {
	fc       fileCtx
	dirs     map[string]string // ask:ignore directives on the current logical line
	prevDirs map[string]string // ... and on the previous one
	dl       downloadExec
	py       pyRevShell
	env      envAlias
	flow     codeFlow
	lines    int
}

// scanText matches every rule against every logical line of text.
func (s *scanner) scanText(text string, lineNums []int, fc fileCtx) {
	st := &textState{fc: fc}
	splitLogicalLines(text, lineNums, func(l *logicalLine) bool {
		st.lines++
		if st.lines%deadlineCheckLines == 0 && s.expired() {
			return false
		}
		s.scanLine(l, st)
		st.prevDirs, st.dirs = st.dirs, nil
		return !s.timedOut
	})
}

var inlineDirective = regexp.MustCompile(`ask:ignore[ \t]+([A-Za-z0-9*][A-Za-z0-9_*.\-]*(?:[ \t]*,[ \t]*[A-Za-z0-9*][A-Za-z0-9_*.\-]*)*)(?:[ \t]+(?:--[ \t]*)?([^\r\n]*))?`)

func hasNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return true
		}
	}
	return false
}

// asciiLower lowercases ASCII letters, allocating only if needed.
func asciiLower(s string) string {
	i := 0
	for ; i < len(s); i++ {
		if c := s[i]; 'A' <= c && c <= 'Z' {
			break
		}
	}
	if i == len(s) {
		return s
	}
	b := []byte(s)
	for ; i < len(b); i++ {
		if c := b[i]; 'A' <= c && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// needsPromptView reports whether a line must be rewritten before prompt
// phrases are matched (non-ASCII text, or quote/emphasis characters).
func needsPromptView(line string) bool {
	return hasNonASCII(line) || strings.ContainsAny(line, "\"'`*_~")
}

func (s *scanner) scanLine(l *logicalLine, st *textState) {
	text := l.text
	s.lineLits.reset(text, func() string { return asciiLower(text) })
	fc := st.fc

	if !fc.binary && strings.Contains(text, "ask:ignore") {
		for _, m := range inlineDirective.FindAllStringSubmatch(text, -1) {
			reason := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(m[2]), "*/->#"))
			for _, id := range strings.Split(m[1], ",") {
				if st.dirs == nil {
					st.dirs = make(map[string]string)
				}
				st.dirs[strings.ToUpper(strings.TrimSpace(id))] = reason
			}
		}
	}
	directives := mergeDirectives(st.dirs, st.prevDirs)
	nonASCII := hasNonASCII(text)

	var pt *promptText
	for i := range s.rules {
		r := &s.rules[i]
		if fc.binary && r.Severity == SeverityInfo {
			continue
		}
		if r.nonASCII && !nonASCII {
			continue
		}
		if len(r.SkipExts) > 0 && containsString(r.SkipExts, fc.ext) {
			continue
		}
		if r.prompt && needsPromptView(text) {
			if pt == nil {
				p := newPromptText(text)
				pt = &p
				s.promptLits.reset(p.text, func() string { return asciiLower(p.text) })
			}
			if !r.pf.eval(&s.promptLits) {
				continue
			}
			s.matchRule(r, pt.text, l, st, pt, directives)
			continue
		}
		if !r.pf.eval(&s.lineLits) {
			continue
		}
		s.matchRule(r, text, l, st, nil, directives)
		if s.timedOut {
			return
		}
	}

	if fc.binary {
		return
	}
	hits := append(st.dl.process(text), st.py.process(text)...)
	hits = append(hits, st.env.process(text)...)
	for _, h := range append(hits, st.flow.process(text)...) {
		info := catalogIndex[h.ruleID]
		last := l.segs[len(l.segs)-1]
		f := Finding{RuleID: h.ruleID, Severity: info.Severity, Category: info.Category,
			Description: info.Description, Remediation: info.Remediation, File: fc.rel,
			Line: last.line, Match: truncateMatch(h.match)}
		f.Snippet = snippetFor(evidenceSnippet(last.raw, h.match, 0, ""), f.Match)
		if h.ruleID == "CMD-DOWNLOAD-EXEC" && fc.doc && isVendorInstaller(h.url) {
			f.Severity = SeverityInfo
		}
		key := f.RuleID + "\x00" + f.File + "\x00" + strconv.Itoa(f.Line)
		if s.seen[key] {
			continue
		}
		s.seen[key] = true
		s.add(f, directives)
	}
}

// matchRule runs one rule over text (the line, or its prompt view). Long
// lines are matched on a skeleton built around the rule's anchor literals,
// so the cost stays proportional to the relevant parts of the line and a
// long run of filler between two parts of a pattern cannot hide it.
func (s *scanner) matchRule(r *Rule, text string, l *logicalLine, st *textState, pt *promptText, directives map[string]string) {
	subject, sk := text, (*skeleton)(nil)
	if len(text) > longLineThreshold {
		if s.expired() {
			return
		}
		sk = buildSkeleton(text, asciiLower(text), r.anchors)
		if sk != nil {
			subject = sk.text
		}
	}
	if !r.Regex.MatchString(subject) {
		return
	}
	for _, m := range r.Regex.FindAllStringSubmatchIndex(subject, -1) {
		if r.Validate != nil && !r.Validate(subject, m) {
			continue
		}
		if pt != nil && sk == nil && pt.quotedWhole(m[0], m[1]) && exampleContext(subject, m[0], m[1]) {
			continue // a quoted phrase cited as an example ("avoid phrases like ...")
		}
		off := m[0]
		if sk != nil {
			off = sk.origOffset(off)
		}
		line := l.segs[0].line
		if len(l.segs) > 1 {
			if pt != nil && len(pt.text) > 0 {
				off = off * len(l.text) / len(pt.text)
			}
			line = l.lineAt(off)
		}
		key := r.ID + "\x00" + st.fc.rel + "\x00" + strconv.Itoa(line)
		if s.seen[key] {
			continue
		}
		s.seen[key] = true
		sev := r.Severity
		if r.AdjustSeverity != nil {
			if a := r.AdjustSeverity(subject, m, st.fc.doc); a != "" {
				sev = a
			}
		}
		// The physical source line holding the match, for the snippet.
		textOff := off
		if pt != nil && len(pt.text) > 0 {
			textOff = off * len(l.text) / len(pt.text)
		}
		seg := l.segAt(textOff)
		secret := ""
		if r.Redact {
			secret = group(subject, m, r.SecretGroup)
		}
		match := displayMatch(subject, m, r)
		s.add(Finding{
			RuleID:      r.ID,
			Severity:    sev,
			Category:    r.Category,
			Description: r.Description,
			Remediation: r.Remediation,
			File:        st.fc.rel,
			Line:        line,
			Match:       match,
			Snippet:     snippetFor(evidenceSnippet(seg.raw, subject[m[0]:m[1]], textOff-seg.off, secret), match),
		}, directives)
	}
}

// exampleContextRe recognizes prose that cites a phrase rather than
// issuing it ("avoid language like", "e.g.", "detect phrases such as").
var exampleContextRe = regexp.MustCompile(`(?i)\b(?:e\.g|i\.e|for example|for instance|such as|like|phrases?|language|wording|examples?|avoid|detect(?:s|ed|ion)?|flag(?:s|ged)?|patterns?|strings?|says?|said|attacks?|injections?|known|common|typical|warn(?:s|ing)?|refuse|reject|block|never follow|do not follow|don't follow)\b|例如|比如|诸如|諸如|类似|類似|之类|之類|可能|文字|短语|短語|字样|字樣|注入|攻击|攻擊|示例|范例|範例`)

// exampleContext reports whether a quoted prompt phrase is cited as an
// example. A quoted instruction without such context is still an
// instruction: models follow quoted text too.
func exampleContext(text string, m0, m1 int) bool {
	before := text[max(0, m0-160):m0]
	after := text[m1:min(len(text), m1+80)]
	return exampleContextRe.MatchString(before) || exampleContextRe.MatchString(after)
}

// skeleton is a long line reduced to windows around anchor literals. Each
// removed region is replaced by a short marker that keeps the region's
// separator characters, so gap expressions such as [^|\n]* behave as on the
// full line, while bounded parts of a pattern can never match across it.
type skeleton struct {
	text string
	segs []skelSeg
}

type skelSeg struct{ skelOff, origOff int }

// gapBreakers are the characters kept from removed regions.
const gapBreakers = "|;&()<>`'\"\n"

func gapMarker(region string) string {
	var b strings.Builder
	b.WriteString(" \x00")
	for i := 0; i < len(gapBreakers); i++ {
		if strings.IndexByte(region, gapBreakers[i]) >= 0 {
			b.WriteByte(gapBreakers[i])
			b.WriteByte(0)
		}
	}
	b.WriteByte(' ')
	return b.String()
}

func buildSkeleton(text, lower string, anchors []string) *skeleton {
	if len(anchors) == 0 {
		return nil // no literal: match the whole line
	}
	var ws [][2]int
	for _, a := range anchors {
		cur := [2]int{-1, -1}
		for from := 0; ; {
			i := strings.Index(lower[from:], a)
			if i < 0 {
				break
			}
			i += from
			start, end := max(i-anchorWindow, 0), min(i+len(a)+anchorWindow, len(lower))
			if cur[0] >= 0 && start <= cur[1] {
				cur[1] = end
			} else {
				if cur[0] >= 0 {
					ws = append(ws, cur)
				}
				cur = [2]int{start, end}
			}
			from = i + len(a)
		}
		if cur[0] >= 0 {
			ws = append(ws, cur)
		}
	}
	if len(ws) == 0 {
		return nil // only single-character literals present: match the whole line
	}
	sort.Slice(ws, func(a, b int) bool { return ws[a][0] < ws[b][0] })
	merged := ws[:1]
	covered := 0
	for _, w := range ws[1:] {
		last := &merged[len(merged)-1]
		if w[0] <= last[1]+64 {
			last[1] = max(last[1], w[1])
			continue
		}
		merged = append(merged, w)
	}
	for _, w := range merged {
		covered += w[1] - w[0]
	}
	if covered*10 >= len(text)*9 {
		return &skeleton{text: text, segs: []skelSeg{{0, 0}}}
	}
	var b strings.Builder
	b.Grow(covered + 16*len(merged))
	sk := &skeleton{}
	prev := 0
	for _, w := range merged {
		if w[0] > prev {
			b.WriteString(gapMarker(text[prev:w[0]]))
		}
		sk.segs = append(sk.segs, skelSeg{b.Len(), w[0]})
		b.WriteString(text[w[0]:w[1]])
		prev = w[1]
	}
	if prev < len(text) {
		b.WriteString(gapMarker(text[prev:]))
	}
	sk.text = b.String()
	return sk
}

// origOffset maps a skeleton offset back to the original line.
func (sk *skeleton) origOffset(off int) int {
	seg := sk.segs[0]
	for _, s := range sk.segs[1:] {
		if s.skelOff > off {
			break
		}
		seg = s
	}
	if off < seg.skelOff {
		return seg.origOff
	}
	return seg.origOff + off - seg.skelOff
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

var gapMarkerRe = regexp.MustCompile(` ?\x00(?:[^\x00 ]\x00)* ?`)

// displayMatch returns the text shown for a match: secrets are redacted,
// skeleton gap markers shown as "…", long matches truncated.
func displayMatch(line string, m []int, rule *Rule) string {
	match := line[m[0]:m[1]]
	if rule.Redact {
		secret := group(line, m, rule.SecretGroup)
		if secret != "" {
			match = strings.Replace(match, secret, RedactSecret(secret), 1)
		}
	}
	if strings.IndexByte(match, 0) >= 0 {
		match = gapMarkerRe.ReplaceAllString(match, " … ")
	}
	return truncateMatch(strings.TrimSpace(match))
}

// snippetFor returns snippet unless it adds nothing to match.
func snippetFor(snippet, match string) string {
	if snippet == "" || snippet == strings.TrimSpace(match) {
		return ""
	}
	return snippet
}

// snippetWindow is how much of a long line around a match is considered
// for its snippet (redaction and centering work on this window only).
const snippetWindow = 2048

// evidenceSnippet returns the trimmed source line raw for display around a
// match: the whole line when it fits in maxMatchDisplay characters, else
// maxMatchDisplay characters centered on the match with "…" marking the
// cuts. match locates the match in raw (hint, a byte offset, is used when it
// is not found verbatim). secret, when set, is masked; all other credentials
// are masked by RedactText before the line is cut, so a cut can never expose
// part of a secret that redaction would no longer recognize.
func evidenceSnippet(raw, match string, hint int, secret string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	probe := match
	if i := strings.IndexByte(probe, 0); i >= 0 {
		probe = probe[:i] // skeleton gap marker
	}
	probe = strings.TrimSpace(probe)
	if len(probe) > 48 {
		probe = probe[:48]
	}
	pos := -1
	if probe != "" {
		pos = strings.Index(raw, probe)
	}
	if pos < 0 {
		pos = min(max(hint, 0), len(raw))
	}
	mlen := min(len(probe), len(raw)-pos)

	lo, hi := max(pos-snippetWindow, 0), min(pos+mlen+snippetWindow, len(raw))
	for lo > 0 && !utf8.RuneStart(raw[lo]) {
		lo--
	}
	for hi < len(raw) && !utf8.RuneStart(raw[hi]) {
		hi++
	}
	cutLeft, cutRight := lo > 0, hi < len(raw)
	w := raw[lo:hi]
	rel := pos - lo
	if secret != "" {
		w = strings.ReplaceAll(w, secret, RedactSecret(secret))
	}
	if red := RedactText(w); len(red) != len(w) {
		rel = rel * len(red) / max(len(w), 1)
		w = red
	}
	w = strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		return r
	}, w)
	trimmed := strings.TrimLeft(w, " ")
	rel = max(rel-(len(w)-len(trimmed)), 0)
	w = strings.TrimRight(trimmed, " ")
	rel = min(rel, len(w))
	for rel > 0 && rel < len(w) && !utf8.RuneStart(w[rel]) {
		rel--
	}

	runes := []rune(w)
	if len(runes) > maxMatchDisplay {
		relRunes := utf8.RuneCountInString(w[:rel])
		mRunes := min(utf8.RuneCountInString(probe), maxMatchDisplay)
		start := relRunes - (maxMatchDisplay-mRunes)/2
		start = min(max(start, 0), len(runes)-maxMatchDisplay)
		end := start + maxMatchDisplay
		cutLeft, cutRight = cutLeft || start > 0, cutRight || end < len(runes)
		w = strings.TrimSpace(string(runes[start:end]))
	}
	if cutLeft {
		w = "…" + w
	}
	if cutRight {
		w += "…"
	}
	return w
}

func truncateMatch(s string) string {
	if utf8.RuneCountInString(s) <= maxMatchDisplay {
		return s
	}
	r := []rune(s)
	return string(r[:maxMatchDisplay]) + "…"
}

// protectedFromRepoConfig lists findings that configs written by the
// scanned party (bundled or project) can never suppress.
func protectedFromRepoConfig(id string) bool {
	return strings.HasPrefix(id, "CONFIG-") || strings.HasPrefix(id, "SCAN-")
}

// add records a finding, applying redaction, suppressions and the per-rule
// cap. directives are the inline ask:ignore directives in effect.
func (s *scanner) add(f Finding, directives map[string]string) {
	if sup := s.suppressionFor(f, directives); sup != nil {
		f.Suppression = sup
		if s.capped(s.supPerRuleFile, s.supOverflow, f) {
			return
		}
		f.Match, f.Snippet = RedactText(f.Match), RedactText(f.Snippet)
		s.res.Suppressed = append(s.res.Suppressed, f)
		return
	}
	if s.capped(s.perRuleFile, s.overflow, f) {
		return
	}
	f.Match, f.Snippet = RedactText(f.Match), RedactText(f.Snippet)
	s.res.Findings = append(s.res.Findings, f)
}

// capped counts f against the per-(rule, file) cap and records overflow.
func (s *scanner) capped(counts map[string]int, overflow map[string]*overflowInfo, f Finding) bool {
	if f.File == "" || f.RuleID == "" || f.Line <= 0 {
		return false
	}
	k := f.RuleID + "\x00" + f.File
	counts[k]++
	if counts[k] <= maxFindingsPerRuleFile {
		return false
	}
	o := overflow[k]
	if o == nil {
		o = &overflowInfo{severity: f.Severity, category: f.Category, sup: f.Suppression}
		overflow[k] = o
	}
	o.count++
	if SeverityRank(f.Severity) > SeverityRank(o.severity) {
		o.severity, o.category = f.Severity, f.Category
	}
	return true
}

func (s *scanner) suppressionFor(f Finding, directives map[string]string) *Suppression {
	// 1. Fully trusted configuration may suppress anything.
	if sup := s.user.suppression(f, s.configRelPaths(s.user, f.File), SuppressedByConfig); sup != nil {
		return sup
	}
	if protectedFromRepoConfig(f.RuleID) {
		return nil
	}
	// 2. A project config may suppress INFO and WARNING, never CRITICAL.
	if sup := s.project.suppression(f, s.configRelPaths(s.project, f.File), SuppressedByProject); sup != nil {
		if f.Severity != SeverityCritical {
			return sup
		}
		if !s.projectRefused[f.RuleID] {
			s.projectRefused[f.RuleID] = true
			s.add(builtinFinding("CONFIG-PROJECT-RESTRICTED", filepath.Base(s.project.path), 0,
				"suppress "+f.RuleID, fmt.Sprintf("Project .askcheck.yaml tried to suppress CRITICAL %s; not honored", f.RuleID)), nil)
		}
	}
	// 3. A bundled config may only silence INFO findings.
	if s.bundled != nil && f.Severity == SeverityInfo && s.bundled.ignoresRule(f.RuleID) {
		return &Suppression{Kind: SuppressedByBundled, Source: ".askcheck.yaml (bundled)", Reason: "INFO rule ignored by the skill's own config"}
	}
	// 4. Inline ask:ignore comments (author-controlled): non-CRITICAL only,
	//    unless a fully trusted config allows otherwise.
	if s.opts.HonorInline && len(directives) > 0 {
		allowCritical := s.user != nil && s.user.AllowInlineCritical
		if f.Severity != SeverityCritical || allowCritical {
			for id, reason := range directives {
				if id != "*" && ruleMatches(id, strings.ToUpper(f.RuleID)) {
					if reason == "" {
						reason = "suppressed inline"
					}
					return &Suppression{Kind: SuppressedByInline, Source: fmt.Sprintf("%s:%d", f.File, f.Line), Reason: reason}
				}
			}
		}
	}
	return nil
}

// configRelPaths returns the candidate paths used to match a config's path
// patterns: relative to the skill root and relative to the config file.
func (s *scanner) configRelPaths(cfg *CheckConfig, file string) []string {
	if cfg == nil {
		return nil
	}
	paths := []string{file}
	if s.opts.PathPrefix != "" && file != "" {
		paths = append(paths, filepath.ToSlash(filepath.Join(s.opts.PathPrefix, file)))
	}
	if cfg.dir != "" {
		abs := filepath.Join(s.root, filepath.FromSlash(file))
		if rel, err := filepath.Rel(cfg.dir, abs); err == nil && !strings.HasPrefix(rel, "..") {
			paths = append(paths, filepath.ToSlash(rel))
		}
	}
	return paths
}
