package skill

import (
	"fmt"
	"html/template"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/yeasy/ask/internal/ui"
)

// The HTML report is a single self-contained file: no scripts, no external
// fonts/stylesheets/images, and a Content-Security-Policy that forbids any
// network access, so untrusted content in findings cannot execute or phone
// home. The severity chart is inline SVG; sections use <details> so the
// report is interactive without JavaScript and prints fully expanded.

var htmlReportOnce struct {
	once sync.Once
	tmpl *template.Template
	err  error
}

type htmlFinding struct {
	Severity    string
	Class       string
	RuleID      string
	HelpURI     string
	Description string
	Remediation string
	Location    string
	Match       string
	Module      string
	Category    string
	SuppressBy  string
	Reason      string
}

type htmlModule struct {
	Name     string
	Findings []htmlFinding
	Critical int
	Warning  int
	Info     int
	Open     bool
}

type donutSegment struct {
	Class  string
	Label  string
	Count  int
	Dash   string
	Offset string
}

type htmlData struct {
	Target       string
	Generated    string
	ToolVersion  string
	Passed       bool
	FailOn       string
	MinSeverity  string
	Critical     int
	Warning      int
	Info         int
	Total        int
	Suppressed   int
	ModulesCount int
	FilesScanned int
	NotScanned   int
	Donut        []donutSegment
	Modules      []htmlModule
	CleanModules []string
	SuppressedFs []htmlFinding
	Errors       []string
}

func severityClass(s Severity) string {
	switch s {
	case SeverityCritical:
		return "critical"
	case SeverityWarning:
		return "warning"
	default:
		return "info"
	}
}

func toHTMLFinding(f Finding) htmlFinding {
	hf := htmlFinding{
		Severity:    string(f.Severity),
		Class:       severityClass(f.Severity),
		RuleID:      ui.Sanitize(f.RuleID),
		Description: ui.Sanitize(f.Description),
		Remediation: ui.Sanitize(f.Remediation),
		Location:    ui.Sanitize(location(f)),
		Match:       ui.Sanitize(safeMatch(f)),
		Module:      ui.Sanitize(f.Module),
		Category:    f.Category,
	}
	if _, ok := LookupRule(f.RuleID); ok {
		hf.HelpURI = RuleHelpURI(f.RuleID)
	}
	if f.Suppression != nil {
		hf.SuppressBy = ui.Sanitize(f.Suppression.Kind)
		hf.Reason = ui.Sanitize(f.Suppression.Reason)
		if f.Suppression.Source != "" {
			hf.Reason += " — " + ui.Sanitize(f.Suppression.Source)
		}
	}
	return hf
}

// buildDonut computes SVG stroke segments for a ring whose circumference is 100.
func buildDonut(c, w, i int) []donutSegment {
	total := c + w + i
	if total == 0 {
		return nil
	}
	var segs []donutSegment
	acc := 0.0
	for _, s := range []struct {
		class, label string
		n            int
	}{{"critical", "Critical", c}, {"warning", "Warning", w}, {"info", "Info", i}} {
		if s.n == 0 {
			continue
		}
		pct := float64(s.n) * 100 / float64(total)
		segs = append(segs, donutSegment{
			Class:  s.class,
			Label:  s.label,
			Count:  s.n,
			Dash:   fmt.Sprintf("%.3f %.3f", pct, 100-pct),
			Offset: fmt.Sprintf("%.3f", math.Mod(125-acc, 100)), // start at 12 o'clock
		})
		acc += pct
	}
	return segs
}

func generateHTML(result *CheckResult, opts ReportOptions) (string, error) {
	c, w, i := countSeverities(result.Findings)

	modules := map[string]*htmlModule{}
	var order []string
	for _, f := range sortedFindings(result.Findings) {
		name := f.Module
		if name == "" {
			name = result.SkillName
		}
		m, ok := modules[name]
		if !ok {
			m = &htmlModule{Name: ui.Sanitize(name)}
			modules[name] = m
			order = append(order, name)
		}
		m.Findings = append(m.Findings, toHTMLFinding(f))
		switch f.Severity {
		case SeverityCritical:
			m.Critical++
		case SeverityWarning:
			m.Warning++
		default:
			m.Info++
		}
	}
	mods := make([]htmlModule, 0, len(order))
	for _, name := range order {
		m := modules[name]
		m.Open = m.Critical > 0 || m.Warning > 0
		mods = append(mods, *m)
	}
	sort.SliceStable(mods, func(a, b int) bool {
		if mods[a].Critical != mods[b].Critical {
			return mods[a].Critical > mods[b].Critical
		}
		if mods[a].Warning != mods[b].Warning {
			return mods[a].Warning > mods[b].Warning
		}
		return mods[a].Name < mods[b].Name
	})
	var clean []string
	seenClean := map[string]bool{}
	for _, name := range result.ScannedModules {
		if _, has := modules[name]; !has && !seenClean[name] {
			seenClean[name] = true
			clean = append(clean, ui.Sanitize(name))
		}
	}
	sort.Strings(clean)

	var suppressed []htmlFinding
	for _, f := range sortedFindings(result.Suppressed) {
		suppressed = append(suppressed, toHTMLFinding(f))
	}
	var errs []string
	for _, e := range result.Errors {
		errs = append(errs, ui.Sanitize(e))
	}

	data := htmlData{
		Target:       ui.Sanitize(result.SkillName),
		Generated:    opts.GeneratedAt.Format("2006-01-02 15:04:05 MST"),
		ToolVersion:  ui.Sanitize(opts.ToolVersion),
		Passed:       Passed(result, opts.FailOn),
		FailOn:       strings.ToLower(string(opts.FailOn)),
		MinSeverity:  strings.ToLower(string(opts.MinSeverity)),
		Critical:     c,
		Warning:      w,
		Info:         i,
		Total:        c + w + i,
		Suppressed:   len(result.Suppressed),
		ModulesCount: len(result.ScannedModules),
		FilesScanned: result.Stats.FilesScanned,
		NotScanned:   result.Stats.FilesNotScanned,
		Donut:        buildDonut(c, w, i),
		Modules:      mods,
		CleanModules: clean,
		SuppressedFs: suppressed,
		Errors:       errs,
	}

	tmpl, err := htmlReportTemplate()
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	if err := tmpl.Execute(&sb, data); err != nil {
		return "", err
	}
	return sb.String(), nil
}

// htmlReportTemplate returns the parsed HTML report template, parsing it only once.
func htmlReportTemplate() (*template.Template, error) {
	htmlReportOnce.once.Do(func() {
		htmlReportOnce.tmpl, htmlReportOnce.err = template.New("report").Parse(htmlTemplate)
	})
	return htmlReportOnce.tmpl, htmlReportOnce.err
}

const htmlTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'">
<meta name="referrer" content="no-referrer">
<meta name="generator" content="ASK {{.ToolVersion}}">
<title>Security Report: {{.Target}}</title>
<style>
:root{
  --bg:#f6f7f9;--surface:#fff;--text:#1d2433;--muted:#5b6474;--border:#e3e6eb;
  --critical:#b42318;--critical-bg:#fef3f2;--warning:#b54708;--warning-bg:#fffaeb;
  --info:#175cd3;--info-bg:#eff4ff;--ok:#067647;--ok-bg:#ecfdf3;--code-bg:#f2f4f7;
  --radius:10px;--shadow:0 1px 2px rgba(16,24,40,.06),0 1px 3px rgba(16,24,40,.1);
}
@media (prefers-color-scheme:dark){:root{
  --bg:#0f1115;--surface:#171a21;--text:#e6e8ee;--muted:#a0a7b4;--border:#2a2f3a;
  --critical:#ff8a80;--critical-bg:#3a1513;--warning:#ffc266;--warning-bg:#33260d;
  --info:#8ab4ff;--info-bg:#132544;--ok:#6ce9a6;--ok-bg:#0d2b1d;--code-bg:#0b0d11;
}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--text);font:15px/1.55 system-ui,-apple-system,"Segoe UI",Roboto,"Helvetica Neue",Arial,sans-serif}
main{max-width:1120px;margin:0 auto;padding:32px 24px 48px}
a{color:var(--info)}
a:focus-visible,summary:focus-visible{outline:3px solid var(--info);outline-offset:2px}
header.top{display:flex;flex-wrap:wrap;gap:16px;align-items:flex-start;justify-content:space-between;margin-bottom:24px}
h1{font-size:24px;line-height:1.25;margin:0 0 4px}
h2{font-size:18px;margin:32px 0 12px}
.meta{color:var(--muted);font-size:13px;margin:0}
.status{display:inline-flex;align-items:center;gap:8px;font-weight:700;font-size:14px;letter-spacing:.04em;padding:8px 14px;border-radius:999px;border:1px solid currentColor}
.status.pass{color:var(--ok);background:var(--ok-bg)}
.status.fail{color:var(--critical);background:var(--critical-bg)}
.status small{font-weight:500;letter-spacing:0}
.grid{display:grid;grid-template-columns:minmax(240px,320px) 1fr;gap:16px}
@media (max-width:760px){.grid{grid-template-columns:1fr}}
.card{background:var(--surface);border:1px solid var(--border);border-radius:var(--radius);box-shadow:var(--shadow);padding:20px}
.chart{display:flex;align-items:center;gap:20px}
.chart svg{width:132px;height:132px;flex:none}
.ring-bg{fill:none;stroke:var(--border);stroke-width:4}
.seg{fill:none;stroke-width:4}
.seg.critical{stroke:var(--critical)}.seg.warning{stroke:var(--warning)}.seg.info{stroke:var(--info)}
.chart-total{font-size:8px;font-weight:700;fill:var(--text)}
.chart-label{font-size:3.2px;fill:var(--muted);text-transform:uppercase;letter-spacing:.08em}
.legend{list-style:none;margin:0;padding:0;font-size:14px}
.legend li{display:flex;align-items:center;gap:8px;margin:4px 0}
.dot{width:10px;height:10px;border-radius:50%;display:inline-block}
.dot.critical{background:var(--critical)}.dot.warning{background:var(--warning)}.dot.info{background:var(--info)}
.stats{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px;margin:0}
.stat{border:1px solid var(--border);border-radius:8px;padding:12px 14px}
.stat dt{font-size:12px;color:var(--muted);text-transform:uppercase;letter-spacing:.06em}
.stat dd{margin:2px 0 0;font-size:26px;font-weight:700;font-variant-numeric:tabular-nums}
.stat.critical dd{color:var(--critical)}.stat.warning dd{color:var(--warning)}.stat.info dd{color:var(--info)}
details.module{background:var(--surface);border:1px solid var(--border);border-radius:var(--radius);box-shadow:var(--shadow);margin:0 0 12px;overflow:hidden}
details.module>summary{cursor:pointer;list-style:none;display:flex;flex-wrap:wrap;gap:8px;align-items:center;padding:14px 18px;font-weight:600}
details.module>summary::-webkit-details-marker{display:none}
details.module>summary::before{content:"";width:8px;height:8px;border-right:2px solid var(--muted);border-bottom:2px solid var(--muted);transform:rotate(-45deg);transition:transform .15s;margin-right:4px}
details.module[open]>summary::before{transform:rotate(45deg)}
details.module>summary .name{flex:1;min-width:200px;word-break:break-all}
.badge{display:inline-block;font-size:12px;font-weight:700;padding:2px 9px;border-radius:999px;white-space:nowrap}
.badge.critical{color:var(--critical);background:var(--critical-bg)}
.badge.warning{color:var(--warning);background:var(--warning-bg)}
.badge.info{color:var(--info);background:var(--info-bg)}
table{width:100%;border-collapse:collapse;font-size:14px}
th,td{text-align:left;vertical-align:top;padding:10px 18px;border-top:1px solid var(--border)}
th{font-size:12px;color:var(--muted);text-transform:uppercase;letter-spacing:.06em;font-weight:600}
td.sev{width:1%;white-space:nowrap}
.rule{font:12px/1.4 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;color:var(--muted)}
.loc{width:24%;font:13px/1.4 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;overflow-wrap:anywhere}
.desc{font-weight:600}
.fix{color:var(--muted);margin-top:4px}
pre{margin:8px 0 0;padding:8px 10px;background:var(--code-bg);border:1px solid var(--border);border-radius:6px;overflow-x:auto;white-space:pre-wrap;word-break:break-all;font:12px/1.5 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace}
.empty{text-align:center;padding:36px 20px;color:var(--ok);font-weight:600}
.clean{columns:3 220px;font-size:14px;margin:0;padding-left:18px}
.errors{color:var(--critical)}
footer{margin-top:40px;padding-top:16px;border-top:1px solid var(--border);color:var(--muted);font-size:13px}
@media print{
  body{background:#fff;color:#000;font-size:11pt}
  main{max-width:none;padding:0}
  .card,details.module{box-shadow:none;break-inside:avoid-page}
  tr{break-inside:avoid}
  details.module>summary::before{display:none}
  a{color:#000;text-decoration:none}
}
</style>
</head>
<body>
<main>
<header class="top">
  <div>
    <h1>Agent Skill Security Report</h1>
    <p class="meta">Target: <strong>{{.Target}}</strong> · Generated {{.Generated}} by ASK {{.ToolVersion}} · Showing {{.MinSeverity}} and above</p>
  </div>
  {{if .Passed}}<div class="status pass" role="status">PASS <small>no {{.FailOn}}+ findings</small></div>
  {{else}}<div class="status fail" role="status">FAIL <small>{{.FailOn}}+ findings present</small></div>{{end}}
</header>

<section class="grid" aria-label="Summary">
  <div class="card chart">
    <svg viewBox="0 0 42 42" role="img" aria-labelledby="chart-title chart-desc">
      <title id="chart-title">Findings by severity</title>
      <desc id="chart-desc">{{.Critical}} critical, {{.Warning}} warning, {{.Info}} info</desc>
      <circle class="ring-bg" cx="21" cy="21" r="15.9155"/>
      {{range .Donut}}<circle class="seg {{.Class}}" cx="21" cy="21" r="15.9155" stroke-dasharray="{{.Dash}}" stroke-dashoffset="{{.Offset}}"/>{{end}}
      <text class="chart-total" x="21" y="22.5" text-anchor="middle">{{.Total}}</text>
      <text class="chart-label" x="21" y="27.5" text-anchor="middle">findings</text>
    </svg>
    <ul class="legend">
      <li><span class="dot critical" aria-hidden="true"></span>Critical: {{.Critical}}</li>
      <li><span class="dot warning" aria-hidden="true"></span>Warning: {{.Warning}}</li>
      <li><span class="dot info" aria-hidden="true"></span>Info: {{.Info}}</li>
    </ul>
  </div>
  <div class="card">
    <dl class="stats">
      <div class="stat critical"><dt>Critical</dt><dd>{{.Critical}}</dd></div>
      <div class="stat warning"><dt>Warning</dt><dd>{{.Warning}}</dd></div>
      <div class="stat info"><dt>Info</dt><dd>{{.Info}}</dd></div>
      <div class="stat"><dt>Suppressed</dt><dd>{{.Suppressed}}</dd></div>
      <div class="stat"><dt>Modules</dt><dd>{{.ModulesCount}}</dd></div>
      <div class="stat"><dt>Files scanned</dt><dd>{{.FilesScanned}}</dd></div>
    </dl>
    {{if .NotScanned}}<p class="meta">{{.NotScanned}} file(s) were not content-scanned (media, archives, links or over budget); see findings for details.</p>{{end}}
  </div>
</section>

{{if .Errors}}
<h2>Scan errors</h2>
<div class="card errors"><ul>{{range .Errors}}<li>{{.}}</li>{{end}}</ul></div>
{{end}}

<h2>Findings</h2>
{{if not .Modules}}<div class="card empty">No findings at or above {{.MinSeverity}}.</div>{{end}}
{{range .Modules}}
<details class="module"{{if .Open}} open{{end}}>
  <summary><span class="name">{{.Name}}</span>
    {{if .Critical}}<span class="badge critical">{{.Critical}} critical</span>{{end}}
    {{if .Warning}}<span class="badge warning">{{.Warning}} warning</span>{{end}}
    {{if .Info}}<span class="badge info">{{.Info}} info</span>{{end}}
  </summary>
  <table>
    <thead><tr><th scope="col">Severity</th><th scope="col">Issue</th><th scope="col">Location</th></tr></thead>
    <tbody>
    {{range .Findings}}
    <tr>
      <td class="sev"><span class="badge {{.Class}}">{{.Severity}}</span></td>
      <td>
        <div class="desc">{{.Description}}</div>
        <div class="rule">{{if .HelpURI}}<a href="{{.HelpURI}}">{{.RuleID}}</a>{{else}}{{.RuleID}}{{end}}{{if .Category}} · {{.Category}}{{end}}</div>
        {{if .Remediation}}<div class="fix">{{.Remediation}}</div>{{end}}
        {{if .Match}}<pre><code>{{.Match}}</code></pre>{{end}}
      </td>
      <td class="loc">{{.Location}}</td>
    </tr>
    {{end}}
    </tbody>
  </table>
</details>
{{end}}

{{if .CleanModules}}
<h2>Clean modules</h2>
<div class="card"><ul class="clean">{{range .CleanModules}}<li>{{.}}</li>{{end}}</ul></div>
{{end}}

{{if .SuppressedFs}}
<h2>Suppressed findings</h2>
<details class="module">
  <summary><span class="name">{{len .SuppressedFs}} suppressed finding(s)</span></summary>
  <table>
    <thead><tr><th scope="col">Severity</th><th scope="col">Issue</th><th scope="col">Location</th><th scope="col">Suppressed by</th></tr></thead>
    <tbody>
    {{range .SuppressedFs}}
    <tr>
      <td class="sev"><span class="badge {{.Class}}">{{.Severity}}</span></td>
      <td><div class="desc">{{.Description}}</div><div class="rule">{{.RuleID}}</div></td>
      <td class="loc">{{.Location}}</td>
      <td>{{.SuppressBy}}{{if .Reason}}<div class="fix">{{.Reason}}</div>{{end}}</td>
    </tr>
    {{end}}
    </tbody>
  </table>
</details>
{{end}}

<footer>Generated by <a href="https://github.com/yeasy/ask">ASK</a> — the package manager and security scanner for agent skills. Secrets are redacted in this report.</footer>
</main>
</body>
</html>
`
