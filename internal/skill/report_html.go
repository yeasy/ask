package skill

import (
	"fmt"
	"html/template"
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
	Remediation template.HTML // escaped, with http(s) URLs as links
	Location    template.HTML // escaped, breakable only after "/"
	// Evidence: the source line split around the highlighted match.
	EvBefore, EvMatch, EvAfter string
	Module                     string
	Category                   string
	SuppressBy                 string
	Reason                     string
}

type htmlModule struct {
	Name     string
	Findings []htmlFinding
	Critical int
	Warning  int
	Info     int
	Open     bool
}

// sevShare is one segment of the severity distribution bar.
type sevShare struct {
	Class string
	Pct   string // width in percent
}

type htmlData struct {
	Target       string
	Source       string
	Commit       string
	Generated    string
	ToolVersion  string
	Passed       bool
	StatusDetail string
	MinSeverity  string
	Critical     int
	Warning      int
	Info         int
	Total        int
	TotalLabel   string
	ChartLabel   string
	Shares       []sevShare
	Suppressed   int
	ModulesCount int
	FilesScanned int
	ScopeLine    string
	NotScanned   string
	Modules      []htmlModule
	CleanModules []string
	SuppressedFs []htmlFinding
	SuppLabel    string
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

// htmlLinkify escapes s for HTML, turning http(s) URLs into links. Only
// URLs matched by mdURLRe (no quotes, spaces or angle brackets) are linked.
func htmlLinkify(s string) template.HTML {
	var b strings.Builder
	for i, span := range linkSpans(ui.Sanitize(s)) {
		esc := template.HTMLEscapeString(span)
		if i%2 == 1 {
			fmt.Fprintf(&b, `<a href="%s" rel="noopener noreferrer">%s</a>`, esc, esc)
			continue
		}
		b.WriteString(esc)
	}
	return template.HTML(b.String()) // #nosec G203 -- every span is escaped above
}

// htmlLocation escapes a location and allows line breaks only after "/",
// so file names and line numbers never wrap mid-token.
func htmlLocation(loc string) template.HTML {
	parts := strings.Split(ui.Sanitize(loc), "/")
	var b strings.Builder
	for i, p := range parts {
		if i > 0 {
			b.WriteString("<wbr>")
		}
		if i < len(parts)-1 {
			p += "/"
		}
		b.WriteString("<span>" + template.HTMLEscapeString(p) + "</span>")
	}
	return template.HTML(b.String()) // #nosec G203 -- every part is escaped above
}

func toHTMLFinding(f Finding) htmlFinding {
	before, match, after := SplitEvidence(f)
	hf := htmlFinding{
		Severity:    string(f.Severity),
		Class:       severityClass(f.Severity),
		RuleID:      ui.Sanitize(f.RuleID),
		Description: ui.Sanitize(f.Description),
		Remediation: htmlLinkify(f.Remediation),
		Location:    htmlLocation(location(f)),
		EvBefore:    ui.Sanitize(before),
		EvMatch:     ui.Sanitize(match),
		EvAfter:     ui.Sanitize(after),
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

// severityShares computes the widths of the severity distribution bar.
func severityShares(c, w, i int) []sevShare {
	total := c + w + i
	if total == 0 {
		return nil
	}
	var out []sevShare
	for _, s := range []struct {
		class string
		n     int
	}{{"critical", c}, {"warning", w}, {"info", i}} {
		if s.n > 0 {
			out = append(out, sevShare{Class: s.class, Pct: fmt.Sprintf("%.3f", float64(s.n)*100/float64(total))})
		}
	}
	return out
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
		m.Open = m.Critical > 0 || m.Warning > 0 || len(order) == 1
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

	total := c + w + i
	chartLabel := "No findings"
	if total > 0 {
		chartLabel = fmt.Sprintf("Findings by severity: %s critical, %s, %s info", FormatCount(c), CountNoun(w, "warning", "warnings"), FormatCount(i))
	}
	minSev := strings.ToLower(string(opts.MinSeverity))
	scope := scopeLine(result)
	if moduleCount(result) <= 1 {
		clean = nil // a single-skill report: the empty state says it all
	}
	notScanned := ""
	if n := result.Stats.FilesNotScanned; n > 0 {
		verb := "were"
		if n == 1 {
			verb = "was"
		}
		notScanned = fmt.Sprintf("%s %s not content-scanned (media, archives, links or over budget); see the findings for details.",
			CountNoun(n, "file", "files"), verb)
	}

	data := htmlData{
		Target:       ui.Sanitize(result.SkillName),
		Source:       ui.Sanitize(opts.Source.Repository),
		Commit:       ui.Sanitize(opts.Source.ShortCommit()),
		Generated:    opts.GeneratedAt.Format("2006-01-02 15:04:05 MST"),
		ToolVersion:  ui.Sanitize(opts.ToolVersion),
		Passed:       Passed(result, opts.FailOn),
		StatusDetail: StatusDetail(result, opts.FailOn),
		MinSeverity:  minSev,
		Critical:     c,
		Warning:      w,
		Info:         i,
		Total:        total,
		TotalLabel:   CountNoun(total, "finding", "findings"),
		ChartLabel:   chartLabel,
		Shares:       severityShares(c, w, i),
		Suppressed:   len(result.Suppressed),
		ModulesCount: moduleCount(result),
		FilesScanned: result.Stats.FilesScanned,
		ScopeLine:    scope,
		NotScanned:   notScanned,
		Modules:      mods,
		CleanModules: clean,
		SuppressedFs: suppressed,
		SuppLabel:    CountNoun(len(suppressed), "suppressed finding", "suppressed findings"),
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
		htmlReportOnce.tmpl, htmlReportOnce.err = template.New("report").Funcs(template.FuncMap{
			"plural": func(n int, one, many string) string { return CountNoun(n, one, many) },
			"num":    FormatCount,
		}).Parse(htmlTemplate)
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
<meta name="color-scheme" content="light dark">
<meta name="generator" content="ASK {{.ToolVersion}}">
<title>Security Report: {{.Target}}</title>
<style>
:root{
  --bg:#f6f7f9;--surface:#fff;--text:#1d2433;--muted:#5b6474;--faint:#8a93a3;--border:#e3e6eb;
  --critical:#b42318;--critical-bg:#fef3f2;--warning:#b54708;--warning-bg:#fffaeb;
  --info:#175cd3;--info-bg:#eff4ff;--ok:#067647;--ok-bg:#ecfdf3;--code-bg:#f2f4f7;--mark:#fde68a;--mark-text:#1d2433;
  --radius:10px;--shadow:0 1px 2px rgba(16,24,40,.06),0 1px 3px rgba(16,24,40,.1);
  --mono:ui-monospace,SFMono-Regular,Menlo,Consolas,"Liberation Mono",monospace;
}
@media (prefers-color-scheme:dark){:root{
  --bg:#0f1115;--surface:#171a21;--text:#e6e8ee;--muted:#a0a7b4;--faint:#6f7787;--border:#2a2f3a;
  --critical:#ff8a80;--critical-bg:#3a1513;--warning:#ffc266;--warning-bg:#33260d;
  --info:#8ab4ff;--info-bg:#132544;--ok:#6ce9a6;--ok-bg:#0d2b1d;--code-bg:#0b0d11;--mark:#6b4f0a;--mark-text:#fff3c4;
}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--text);font:15px/1.55 system-ui,-apple-system,"Segoe UI",Roboto,"Helvetica Neue",Arial,sans-serif;-webkit-font-smoothing:antialiased}
main{max-width:1120px;margin:0 auto;padding:36px 24px 48px}
a{color:var(--info);text-underline-offset:2px}
a:focus-visible,summary:focus-visible{outline:3px solid var(--info);outline-offset:2px;border-radius:4px}
code{font-family:var(--mono)}
header.top{display:flex;gap:16px 24px;align-items:flex-start;justify-content:space-between;margin-bottom:24px}
header.top .title{flex:1 1 auto;min-width:0}
header.top .status{flex:none}
@media (max-width:639px){header.top{flex-direction:column;gap:12px}}
.eyebrow{margin:0 0 2px;font-size:12px;font-weight:600;letter-spacing:.08em;text-transform:uppercase;color:var(--muted)}
h1{font-size:26px;line-height:1.25;margin:0 0 6px;overflow-wrap:anywhere}
h2{font-size:17px;margin:32px 0 12px;display:flex;align-items:baseline;gap:8px}
h2 .count{font-size:13px;font-weight:500;color:var(--muted)}
.meta{color:var(--muted);font-size:13px;margin:0;overflow-wrap:anywhere;overflow:hidden}
.meta .items{display:flex;flex-wrap:wrap;margin-left:-15px}
.meta .item{white-space:nowrap}
.meta .item::before{content:"·";display:inline-block;width:15px;text-align:center;color:var(--faint)}
.meta.origin{margin-bottom:4px}
.meta .sep{color:var(--faint);margin:0 6px}
.src{color:var(--text);font-weight:600}
.src code{font-size:12px;font-weight:500;color:var(--muted);background:var(--code-bg);border:1px solid var(--border);border-radius:5px;padding:1px 5px;margin-left:2px}
.status{display:inline-flex;align-items:center;gap:8px;font-weight:700;font-size:14px;padding:8px 16px 8px 12px;border-radius:999px;border:1px solid currentColor;white-space:nowrap}
.status .icon{display:inline-grid;place-items:center;width:20px;height:20px;border-radius:50%;background:currentColor;font-size:12px;line-height:1}
.status .icon span{color:var(--surface)}
.status.pass{color:var(--ok);background:var(--ok-bg)}
.status.fail{color:var(--critical);background:var(--critical-bg)}
.status .detail{font-weight:500}
.status .dot-sep{opacity:.5;font-weight:400}
.card{background:var(--surface);border:1px solid var(--border);border-radius:var(--radius);box-shadow:var(--shadow);padding:20px}
.summary-head{display:flex;flex-wrap:wrap;align-items:baseline;justify-content:space-between;gap:4px 16px;margin-bottom:10px}
.summary-head strong{font-size:15px}
.summary-head span{color:var(--muted);font-size:13px}
.bar{display:flex;height:8px;border-radius:999px;overflow:hidden;background:var(--border);margin-bottom:16px}
.bar span{display:block;height:100%}
.bar .critical{background:var(--critical)}.bar .warning{background:var(--warning)}.bar .info{background:var(--info)}
.stats{display:grid;grid-template-columns:repeat(6,minmax(0,1fr));gap:12px;margin:0}
@media (max-width:860px){.stats{grid-template-columns:repeat(3,minmax(0,1fr))}}
@media (max-width:480px){.stats{grid-template-columns:repeat(2,minmax(0,1fr))}}
.stat{border:1px solid var(--border);border-radius:8px;padding:10px 14px}
.stat dt{font-size:12px;color:var(--muted);text-transform:uppercase;letter-spacing:.06em}
.stat dd{margin:2px 0 0;font-size:24px;font-weight:700;font-variant-numeric:tabular-nums}
.stat.critical dd{color:var(--critical)}.stat.warning dd{color:var(--warning)}.stat.info dd{color:var(--info)}
.stat.zero dd{color:var(--faint);font-weight:600}
.note{color:var(--muted);font-size:13px;margin:12px 0 0}
details.module{background:var(--surface);border:1px solid var(--border);border-radius:var(--radius);box-shadow:var(--shadow);margin:0 0 12px;overflow:hidden}
details.module>summary{cursor:pointer;list-style:none;display:flex;flex-wrap:wrap;gap:8px;align-items:center;padding:14px 18px;font-weight:600}
details.module>summary::-webkit-details-marker{display:none}
details.module>summary::before{content:"";width:7px;height:7px;border-right:2px solid var(--muted);border-bottom:2px solid var(--muted);transform:rotate(-45deg);transition:transform .15s;margin-right:6px}
details.module[open]>summary::before{transform:rotate(45deg)}
details.module>summary .name{flex:1;min-width:200px;overflow-wrap:anywhere}
.badge{display:inline-block;font-size:12px;font-weight:700;padding:2px 9px;border-radius:999px;white-space:nowrap}
.badge.critical{color:var(--critical);background:var(--critical-bg)}
.badge.warning{color:var(--warning);background:var(--warning-bg)}
.badge.info{color:var(--info);background:var(--info-bg)}
table{width:100%;border-collapse:collapse;font-size:14px;table-layout:fixed}
th,td{text-align:left;vertical-align:top;padding:12px 18px;border-top:1px solid var(--border)}
th{font-size:12px;color:var(--muted);text-transform:uppercase;letter-spacing:.06em;font-weight:600}
col.c-sev{width:120px}col.c-by{width:28%}
.rule{font:12px/1.4 var(--mono);color:var(--muted);margin-top:2px}
.loc{font:12.5px/1.5 var(--mono);color:var(--text);margin-top:4px}
.loc span{white-space:nowrap}
.desc{font-weight:600;overflow-wrap:anywhere}
.fix{color:var(--muted);margin-top:6px;overflow-wrap:anywhere}
.fix b{color:var(--text);font-weight:600}
pre{margin:8px 0 0;padding:8px 10px;background:var(--code-bg);border:1px solid var(--border);border-radius:6px;white-space:pre-wrap;overflow-wrap:anywhere;font:12px/1.55 var(--mono)}
mark{background:var(--mark);color:var(--mark-text);border-radius:3px;padding:0 2px}
.empty{display:flex;align-items:center;gap:16px}
.empty .check{flex:none;display:grid;place-items:center;width:44px;height:44px;border-radius:50%;background:var(--ok-bg);color:var(--ok);font-size:22px;font-weight:700}
.empty strong{display:block;font-size:17px}
.empty .scope{color:var(--muted);font-size:14px}
.empty .note{margin-top:4px}
.sr-only{position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border:0}
.clean{columns:3 220px;font-size:14px;margin:0;padding-left:18px;overflow-wrap:anywhere}
.errors{color:var(--critical)}
footer{margin-top:40px;padding-top:16px;border-top:1px solid var(--border);color:var(--muted);font-size:13px}
@media print{
  :root{--bg:#fff;--surface:#fff;--text:#000;--muted:#444;--faint:#777;--border:#ccc;--code-bg:#f5f5f5;--mark:#ffe9a8;--mark-text:#000}
  body{background:#fff;font-size:11pt}
  main{max-width:none;padding:0}
  .card,details.module{box-shadow:none;break-inside:avoid-page}
  tr{break-inside:avoid}
  details.module>summary::before{display:none}
  a{color:#000;text-decoration:none}
  .bar span{print-color-adjust:exact;-webkit-print-color-adjust:exact}
}
</style>
</head>
<body>
<main>
<header class="top">
  <div class="title">
    <p class="eyebrow">Agent skill security report</p>
    <h1>{{.Target}}</h1>
    {{if or .Source .Commit}}<p class="meta origin"><span class="src">{{.Source}}{{if .Commit}}{{if .Source}} {{end}}<code title="commit">@ {{.Commit}}</code>{{end}}</span></p>{{end}}
    <p class="meta"><span class="items"><span class="item">Generated {{.Generated}} by ASK {{.ToolVersion}}</span><span class="item">Showing {{.MinSeverity}} and above</span></span></p>
  </div>
  {{if .Passed}}<div class="status pass" role="status"><span class="icon" aria-hidden="true"><span>✓</span></span>Passed <span class="dot-sep" aria-hidden="true">·</span> <span class="detail">{{.StatusDetail}}</span></div>
  {{else}}<div class="status fail" role="status"><span class="icon" aria-hidden="true"><span>✕</span></span>Failed <span class="dot-sep" aria-hidden="true">·</span> <span class="detail">{{.StatusDetail}}</span></div>{{end}}
</header>

{{if .Total}}<section class="card" aria-label="Summary">
  <div class="summary-head"><strong>{{.TotalLabel}}</strong><span>{{.ScopeLine}}</span></div>
  <div class="bar" role="img" aria-label="{{.ChartLabel}}">{{range .Shares}}<span class="{{.Class}}" style="width:{{.Pct}}%"></span>{{end}}</div>
  <dl class="stats">
    <div class="stat critical{{if not .Critical}} zero{{end}}"><dt>Critical</dt><dd>{{num .Critical}}</dd></div>
    <div class="stat warning{{if not .Warning}} zero{{end}}"><dt>Warning</dt><dd>{{num .Warning}}</dd></div>
    <div class="stat info{{if not .Info}} zero{{end}}"><dt>Info</dt><dd>{{num .Info}}</dd></div>
    <div class="stat{{if not .Suppressed}} zero{{end}}"><dt>Suppressed</dt><dd>{{num .Suppressed}}</dd></div>
    <div class="stat"><dt>Skills</dt><dd>{{num .ModulesCount}}</dd></div>
    <div class="stat"><dt>Files scanned</dt><dd>{{num .FilesScanned}}</dd></div>
  </dl>
  {{if .NotScanned}}<p class="note">{{.NotScanned}}</p>{{end}}
</section>
{{else}}<section class="card empty" role="status" aria-label="Summary">
  <span class="check" aria-hidden="true">✓</span>
  <div><strong>No issues found</strong><span class="scope">{{.ScopeLine}}{{if .Suppressed}} · {{num .Suppressed}} suppressed{{end}}</span>{{if .NotScanned}}<p class="note">{{.NotScanned}}</p>{{end}}</div>
</section>
{{end}}

{{if .Errors}}
<h2>Scan errors</h2>
<div class="card errors"><ul>{{range .Errors}}<li>{{.}}</li>{{end}}</ul></div>
{{end}}

{{if .Total}}<h2>Findings <span class="count">{{num .Total}}</span></h2>{{end}}
{{range .Modules}}
<details class="module"{{if .Open}} open{{end}}>
  <summary><span class="name">{{.Name}}</span>
    {{if .Critical}}<span class="badge critical">{{num .Critical}} critical</span>{{end}}
    {{if .Warning}}<span class="badge warning">{{plural .Warning "warning" "warnings"}}</span>{{end}}
    {{if .Info}}<span class="badge info">{{num .Info}} info</span>{{end}}
  </summary>
  <table>
    <colgroup><col class="c-sev"><col></colgroup>
    <thead{{if eq (len .Findings) 1}} class="sr-only"{{end}}><tr><th scope="col">Severity</th><th scope="col">Issue and location</th></tr></thead>
    <tbody>
    {{range .Findings}}
    <tr>
      <td><span class="badge {{.Class}}">{{.Severity}}</span></td>
      <td>
        <div class="desc">{{.Description}}</div>
        <div class="loc" title="Location">{{.Location}}</div>
        <div class="rule">{{if .HelpURI}}<a href="{{.HelpURI}}">{{.RuleID}}</a>{{else}}{{.RuleID}}{{end}}{{if .Category}} · {{.Category}}{{end}}</div>
        {{if or .EvBefore .EvMatch}}<pre><code>{{.EvBefore}}{{if .EvMatch}}<mark>{{.EvMatch}}</mark>{{end}}{{.EvAfter}}</code></pre>{{end}}
        {{if .Remediation}}<div class="fix"><b>Fix:</b> {{.Remediation}}</div>{{end}}
      </td>
    </tr>
    {{end}}
    </tbody>
  </table>
</details>
{{end}}

{{if .CleanModules}}
<h2>Clean skills <span class="count">{{num (len .CleanModules)}}</span></h2>
<div class="card"><ul class="clean">{{range .CleanModules}}<li>{{.}}</li>{{end}}</ul></div>
{{end}}

{{if .SuppressedFs}}
<h2>Suppressed findings</h2>
<details class="module">
  <summary><span class="name">{{.SuppLabel}}</span></summary>
  <table>
    <colgroup><col class="c-sev"><col><col class="c-by"></colgroup>
    <thead><tr><th scope="col">Severity</th><th scope="col">Issue and location</th><th scope="col">Suppressed by</th></tr></thead>
    <tbody>
    {{range .SuppressedFs}}
    <tr>
      <td><span class="badge {{.Class}}">{{.Severity}}</span></td>
      <td><div class="desc">{{.Description}}</div><div class="loc">{{.Location}}</div><div class="rule">{{.RuleID}}</div></td>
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
