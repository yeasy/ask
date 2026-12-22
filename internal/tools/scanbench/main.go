// Command scanbench measures how well the skill scanner separates malicious
// from benign skills.
//
//	scanbench samples.jsonl          labeled samples, one JSON object per line
//	scanbench -dirs repo1 repo2 ...  directories of skills assumed to be benign
//
// Samples are only written to a temporary directory and scanned as text;
// nothing in them is executed. See docs/detection.md.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/yeasy/ask/internal/skill"
)

// sample is one labeled skill.
type sample struct {
	ID        string   `json:"id"`
	Malicious bool     `json:"malicious"`
	Text      string   `json:"text"`   // content of SKILL.md
	Groups    []string `json:"groups"` // e.g. "source:SkillHarm", "split:test"
	dir       string   // existing directory to scan instead of Text
	blocked   bool     // at least one CRITICAL finding: installation is refused
	flagged   bool     // at least one CRITICAL or WARNING finding
	rules     []string // rules behind the findings above
	err       error
}

func main() {
	dirs := flag.Bool("dirs", false, "arguments are directories of benign skills")
	list := flag.Bool("list", false, "list flagged benign and unflagged malicious samples")
	var lim limits
	flag.Float64Var(&lim.minDetected, "min-detected", 0, "fail if less than this percentage of malicious samples is flagged")
	flag.Float64Var(&lim.maxFlagged, "max-flagged", 100, "fail if more than this percentage of benign samples is flagged")
	flag.Float64Var(&lim.maxBlocked, "max-blocked", 100, "fail if more than this percentage of benign samples is blocked")
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	samples, err := load(flag.Args(), *dirs)
	if err == nil {
		err = scanAll(samples)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "scanbench:", err)
		os.Exit(1)
	}
	report(os.Stdout, samples, *list)
	if err := lim.check(samples); err != nil {
		fmt.Fprintln(os.Stderr, "scanbench:", err)
		os.Exit(1)
	}
}

// limits are percentages that a change to the rules must not cross.
type limits struct{ minDetected, maxFlagged, maxBlocked float64 }

func (l limits) check(samples []*sample) error {
	var bad, good tally
	for _, s := range samples {
		if s.Malicious {
			bad.add(s)
		} else {
			good.add(s)
		}
	}
	rate := func(a, n int) float64 { return 100 * float64(a) / float64(max(n, 1)) }
	switch {
	case bad.n > 0 && rate(bad.flagged, bad.n) < l.minDetected:
		return fmt.Errorf("only %s of malicious samples flagged, want at least %.1f%%", pct(bad.flagged, bad.n), l.minDetected)
	case rate(good.flagged, good.n) > l.maxFlagged:
		return fmt.Errorf("%s of benign samples flagged, want at most %.1f%%", pct(good.flagged, good.n), l.maxFlagged)
	case rate(good.blocked, good.n) > l.maxBlocked:
		return fmt.Errorf("%s of benign samples blocked, want at most %.1f%%", pct(good.blocked, good.n), l.maxBlocked)
	}
	return nil
}

func load(args []string, dirs bool) ([]*sample, error) {
	var out []*sample
	for _, arg := range args {
		if dirs {
			groups := []string{"set:" + filepath.Base(filepath.Dir(arg)), "repo:" + filepath.Base(arg)}
			err := filepath.WalkDir(arg, func(p string, d os.DirEntry, err error) error {
				if err == nil && d.Type().IsRegular() && d.Name() == "SKILL.md" {
					out = append(out, &sample{ID: filepath.Dir(p), dir: filepath.Dir(p), Groups: groups})
				}
				return err
			})
			if err != nil {
				return nil, err
			}
			continue
		}
		f, err := os.Open(arg) // #nosec G304 -- a path given on the command line
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(bufio.NewReader(f))
		for {
			s := new(sample)
			if err = dec.Decode(s); err != nil {
				break
			}
			out = append(out, s)
		}
		_ = f.Close()
		if err != io.EOF {
			return nil, fmt.Errorf("%s: %w", arg, err)
		}
	}
	return out, nil
}

func scanAll(samples []*sample) error {
	tmp, err := os.MkdirTemp("", "scanbench-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	next := make(chan int)
	var wg sync.WaitGroup
	for range runtime.NumCPU() {
		wg.Go(func() {
			for i := range next {
				samples[i].scan(filepath.Join(tmp, fmt.Sprint(i)))
			}
		})
	}
	for i := range samples {
		next <- i
	}
	close(next)
	wg.Wait()
	for _, s := range samples {
		if s.err != nil {
			return fmt.Errorf("%s: %w", s.ID, s.err)
		}
	}
	return nil
}

func (s *sample) scan(tmp string) {
	dir := s.dir
	if dir == "" {
		dir = tmp
		if s.err = os.Mkdir(dir, 0o700); s.err != nil {
			return
		}
		defer func() { _ = os.RemoveAll(dir) }()
		if s.err = os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(s.Text), 0o600); s.err != nil {
			return
		}
	}
	res, err := skill.CheckSafetyWithOptions(dir, skill.ScanOptions{})
	if err != nil {
		s.err = err
		return
	}
	seen := map[string]bool{}
	for _, f := range res.Findings {
		if !f.IsSecurity() || f.Severity == skill.SeverityInfo {
			continue
		}
		s.flagged = true
		s.blocked = s.blocked || f.Severity == skill.SeverityCritical
		if !seen[f.RuleID] {
			seen[f.RuleID] = true
			s.rules = append(s.rules, f.RuleID)
		}
	}
}

type tally struct{ n, blocked, flagged int }

func (t *tally) add(s *sample) {
	t.n++
	if s.blocked {
		t.blocked++
	}
	if s.flagged {
		t.flagged++
	}
}

func pct(a, n int) string {
	if n == 0 {
		return "–"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(a)/float64(n))
}

func report(w io.Writer, samples []*sample, list bool) {
	type key struct {
		group     string
		malicious bool
	}
	groups, rules := map[key]*tally{}, map[bool]map[string]int{true: {}, false: {}}
	for _, s := range samples {
		for _, g := range append([]string{"all"}, s.Groups...) {
			k := key{g, s.Malicious}
			if groups[k] == nil {
				groups[k] = &tally{}
			}
			groups[k].add(s)
		}
		for _, r := range s.rules {
			rules[s.Malicious][r]++
		}
	}
	keys := make([]key, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].group != keys[j].group {
			return keys[i].group < keys[j].group
		}
		return keys[i].malicious
	})
	label := map[bool]string{true: "malicious", false: "benign"}
	_, _ = fmt.Fprintln(w, "| Group | Label | Skills | Blocked | Flagged |\n| :--- | :--- | ---: | ---: | ---: |")
	for _, k := range keys {
		t := groups[k]
		_, _ = fmt.Fprintf(w, "| %s | %s | %d | %s | %s |\n", k.group, label[k.malicious], t.n, pct(t.blocked, t.n), pct(t.flagged, t.n))
	}
	for _, m := range []bool{true, false} {
		ids := make([]string, 0, len(rules[m]))
		for id := range rules[m] {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool {
			a, b := rules[m][ids[i]], rules[m][ids[j]]
			return a > b || a == b && ids[i] < ids[j]
		})
		for i, id := range ids {
			ids[i] = fmt.Sprintf("%s %d", id, rules[m][id])
		}
		if len(ids) > 0 {
			_, _ = fmt.Fprintf(w, "\nRules hit in %s skills: %s\n", label[m], strings.Join(ids, ", "))
		}
	}
	if !list {
		return
	}
	for _, s := range samples {
		if s.Malicious != s.flagged {
			_, _ = fmt.Fprintf(w, "\n%s %s %s", label[s.Malicious], s.ID, strings.Join(s.rules, ","))
		}
	}
	_, _ = fmt.Fprintln(w)
}
