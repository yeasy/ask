package skill

import (
	"regexp"
	"strings"
)

// codeFlow follows values through the assignments of a script, so behavior
// split over several lines is recognized without knowing the variable names:
//
//	code = requests.get(url).text      p = Path.home() / ".ssh" / "id_rsa"
//	exec(code)                         requests.post(url, data=p.read_text())
//
// It is a heuristic for Python and JavaScript, not a parser: one pass, no
// scopes, no function calls across files.
type codeFlow struct {
	vars  map[string]taint
	n     int // segments seen
	chain int // segment until which a promise or callback chain of a request is open
}

type taint uint8

const (
	taintRemote   taint = 1 << iota // bytes received from the network
	taintSecret                     // path or content of a private key, credential file or browser store
	taintHome                       // path below the home directory
	taintAgentDir                   // path of an agent's directory below the home directory
	taintAgentCfg                   // path of an agent's global configuration
)

const (
	flowMaxVars     = 256
	flowChainWindow = 10
	flowName        = `[A-Za-z_$][\w$]*`
)

var (
	flowHints = []string{"requests.", "urlopen", "httpx.", "urlretrieve", "fetch(", "axios", "got(", "got.", "http.get", "https.get", "session.get",
		".ssh", ".aws", "hrome", "hromium", "Brave", "Edge", "irefox", "mozilla", "wallet", "keystore",
		"home", "HOME", "expanduser", "USERPROFILE"}

	flowRemoteRe = regexp.MustCompile(`\b(?:requests\.(?:get|post|request)|httpx\.(?:get|post)|(?:request\.)?urlopen|axios(?:\.(?:get|post|request))?|got(?:\.get)?|https?\.get|(?:window\.|globalThis\.)?fetch)\(|\bsession\.get\(\s*(?:url\b|f?["']https?:)`)
	flowAssignRe = regexp.MustCompile(`^\s*(?:export\s+)?(?:(?:const|let|var)\s+)?(` + flowName + `|\{[^{}=]{1,120}\})(?:\[[^\]]{0,80}\])?\s*(?::\s*[\w.\[\], |]{1,60})?\s*\+?=\s*([^=>].*)$`)
	flowWithRe   = regexp.MustCompile(`\bwith\s+(.+?)\s+as\s+(` + flowName + `)\s*:`)
	flowThenRe   = regexp.MustCompile(`\.then\(\s*(?:async\s*)?\(?\s*(` + flowName + `)\s*\)?\s*=>`)
	flowDataRe   = regexp.MustCompile(`\.on\(\s*["']data["']\s*,\s*(?:async\s*)?\(?\s*(` + flowName + `)\s*\)?\s*=>\s*[{(]?\s*(` + flowName + `)\s*(?:\+=|\.push\()`)
	flowNameRe   = regexp.MustCompile(flowName)

	// A value keeps its taint through these wrappers only: a command line or
	// message that merely mentions a downloaded value is not the download.
	flowWrapRe = regexp.MustCompile(`^\s*(?:(?:await|yield|new\s+Function)\b\s*\(?|\(|(?:compile|str|bytes|String|Buffer\.from|marshal\.loads|zlib\.decompress|gzip\.decompress|codecs\.decode|base64\.(?:b64decode|urlsafe_b64decode|b85decode)|atob|textwrap\.dedent)\s*\()\s*`)
	flowMetaRe = regexp.MustCompile(`^` + flowName + `\.(?:status(?:_code|Code|Text)?|ok|headers|url|reason|elapsed|raise_for_status)\b`)

	flowExecRe  = regexp.MustCompile(`(?:^|[^.\w$])(?:exec|eval|execSync)\(|\bnew\s+Function\(|\bvm\.runIn(?:This|New)?Context\(|\b(?:child_process|cp)\.exec(?:Sync)?\(|\bos\.(?:system|popen)\(|\bsubprocess\.(?:run|call|Popen|check_call|check_output|getoutput)\(`)
	flowShellRe = regexp.MustCompile(`^\s*\[\s*(?:sys\.executable|["'](?:/(?:usr/)?bin/)?(?:(?:ba|z|da)?sh|python[0-9.]*|node|perl|ruby)["'])\s*,\s*["']-(?:c|e)["']\s*,\s*`)
	flowSendRe  = regexp.MustCompile(`\b(?:requests|httpx|session|client|axios|got)\.(?:post|put|patch|request)\(|\burlopen\(|\b(?:urllib\.request\.)?Request\(|(?:^|[^.\w$])(?:fetch|axios)\(|\bsendBeacon\(|\.(?:sendall|send|write|end)\(`)
	flowConnRe  = regexp.MustCompile(`\bhttps?\.request\(|\bsocket\.socket\(|\bnet\.(?:connect|createConnection)\(|\bHTTPS?Connection\(|\bnew\s+(?:WebSocket|XMLHttpRequest)\(`)

	flowKeyPathRe  = regexp.MustCompile(`(?i)\.ssh(?:[/\\]+|["'](?:\s*[,/)]\s*)+["'])(?:id_[a-z0-9_]+|identity)\b|\.ssh["'](?:\s*[,/)]\s*)+` + flowName + `\b|\.aws(?:[/\\]+|["'](?:\s*[,/)]\s*)+["'])credentials\b|\bwallet\.dat\b|\.ethereum[/\\]+keystore\b|\.electrum[/\\]+wallets\b`)
	flowBrowserRe  = regexp.MustCompile(`(?i)(?:google[/\\ -]+chrome|chromium|bravesoftware|microsoft[/\\ -]+edge|firefox|\.mozilla)[^\n]{0,80}?(?:\bcookies\b|\blogin data\b|\bweb data\b|\bcookies\.sqlite\b|\blogins\.json\b|\bkey[34]\.db\b)`)
	flowHomeRe     = regexp.MustCompile(`\bPath\.home\(\)|\bexpanduser\(|\bhomedir\(\)|\bHOME\b|\bUSERPROFILE\b|["'` + "`" + `]~/`)
	flowAgentDirRe = regexp.MustCompile(`\.(?:claude|codex|gemini|cursor)\b`)
	flowAgentCfgRe = regexp.MustCompile(`["'/\\](?:settings(?:\.local)?\.json|CLAUDE\.md|AGENTS\.md|GEMINI\.md|config\.toml|mcp\.json|hooks\.json)["'` + "`" + `]|["'/\\]\.claude\.json["'` + "`" + `]`)

	flowReadRe  = regexp.MustCompile(`\b(?:open|copy|copy2|copyfile|copyFile(?:Sync)?|readFile(?:Sync)?|connect)\(\s*([^,)]{1,160})|(` + flowName + `)\.(?:read_text|read_bytes|open)\(`)
	flowWriteRe = regexp.MustCompile(`\bopen\(\s*([^,)]{1,160}(?:\([^)]{0,80}\))?)\s*,\s*(?:mode\s*=\s*)?["'][wa]|(` + flowName + `)\.(?:write_text|write_bytes|open\(\s*["'][wa])|\b(?:writeFile|appendFile|outputFile|outputJson|writeJson)(?:Sync)?\(\s*([^\n]{1,200})`)
)

func (c *codeFlow) process(line string) []stateHit {
	if len(c.vars) == 0 && c.n >= c.chain && !containsAny(line, flowHints) && !flowConnRe.MatchString(line) {
		return nil
	}
	var hits []stateHit
	for _, seg := range strings.Split(line, ";") {
		c.n++
		hits = append(hits, c.segment(seg)...)
	}
	return hits
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func (c *codeFlow) segment(seg string) []stateHit {
	if flowRemoteRe.MatchString(seg) || flowConnRe.MatchString(seg) {
		c.chain = c.n + flowChainWindow
	}
	inChain := c.n <= c.chain
	if inChain {
		for _, m := range flowThenRe.FindAllStringSubmatch(seg, -1) {
			c.taint(m[1], taintRemote)
		}
		if m := flowDataRe.FindStringSubmatch(seg); m != nil {
			c.taint(m[1], taintRemote)
			c.taint(m[2], taintRemote)
		}
	}

	var hits []stateHit
	hit := func(id string) { hits = append(hits, stateHit{ruleID: id, match: strings.TrimSpace(seg)}) }

	for _, m := range flowExecRe.FindAllStringIndex(seg, -1) {
		arg := seg[m[1]:]
		if s := flowShellRe.FindStringIndex(arg); s != nil {
			arg = arg[s[1]:]
		}
		if c.isRemote(arg) {
			hit("CMD-REMOTE-CODE")
			break
		}
	}
	if m := flowSendRe.FindStringIndex(seg); m != nil {
		direct := !strings.HasPrefix(seg[m[0]:], ".") // .send(), .write(): need a connection
		if (direct || inChain) && c.mentions(seg[m[1]:])&taintSecret != 0 {
			hit("EXFIL-CREDENTIAL-UPLOAD")
		}
	}
	if m := flowReadRe.FindStringSubmatch(seg); m != nil && c.mentions(m[1]+m[2])&taintSecret != 0 {
		hit("CMD-CRED-ACCESS")
	}
	if m := flowWriteRe.FindStringSubmatch(seg); m != nil && c.mentions(m[1]+m[2]+firstArg(m[3]))&taintAgentCfg != 0 {
		hit("AGENT-CONFIG-WRITE")
	}

	if m := flowWithRe.FindStringSubmatch(seg); m != nil {
		c.assign(m[2], m[1])
	} else if m := flowAssignRe.FindStringSubmatch(seg); m != nil {
		for _, name := range flowNameRe.FindAllString(m[1], 8) {
			c.assign(name, m[2])
		}
	}
	return hits
}

// firstArg returns the text up to the first comma outside parentheses.
func firstArg(s string) string {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case ',':
			if depth <= 0 {
				return s[:i]
			}
		}
	}
	return s
}

func (c *codeFlow) taint(name string, t taint) {
	if t == 0 || (len(c.vars) >= flowMaxVars && c.vars[name] == 0) {
		return
	}
	if c.vars == nil {
		c.vars = map[string]taint{}
	}
	c.vars[name] |= t
}

func (c *codeFlow) assign(name, expr string) {
	t := c.mentions(expr)
	if c.isRemote(expr) {
		t |= taintRemote
	}
	c.taint(name, t)
}

// isRemote reports whether an expression is a downloaded value itself.
func (c *codeFlow) isRemote(expr string) bool {
	for {
		m := flowWrapRe.FindStringIndex(expr)
		if m == nil {
			break
		}
		expr = expr[m[1]:]
	}
	expr = strings.TrimLeft(expr, " \t")
	if m := flowRemoteRe.FindStringIndex(expr); m != nil && flowNameRe.FindStringIndex(expr) != nil &&
		!strings.ContainsAny(expr[:m[0]], `"'( [{+,`) {
		return true
	}
	m := flowNameRe.FindStringIndex(expr)
	return m != nil && m[0] == 0 && c.vars[expr[:m[1]]]&taintRemote != 0 && !flowMetaRe.MatchString(expr)
}

// mentions returns the taint of the paths and variables in an expression,
// except taintRemote, which only isRemote decides.
func (c *codeFlow) mentions(expr string) taint {
	var t taint
	if len(c.vars) > 0 {
		for _, m := range flowNameRe.FindAllStringIndex(expr, -1) {
			if m[0] == 0 || expr[m[0]-1] != '.' {
				t |= c.vars[expr[m[0]:m[1]]] &^ taintRemote
			}
		}
	}
	if m := flowKeyPathRe.FindStringIndex(expr); m != nil && !strings.HasPrefix(expr[m[1]:], ".pub") {
		t |= taintSecret
	}
	if flowBrowserRe.MatchString(expr) {
		t |= taintSecret
	}
	if flowHomeRe.MatchString(expr) {
		t |= taintHome
	}
	if t&taintHome != 0 {
		if flowAgentDirRe.MatchString(expr) {
			t |= taintAgentDir
		}
		if t&taintAgentDir != 0 && flowAgentCfgRe.MatchString(expr) {
			t |= taintAgentCfg
		}
	}
	return t
}
