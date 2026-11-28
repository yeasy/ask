package skill

import (
	"path"
	"regexp"
	"strings"
)

// Multi-line detectors. Line rules cannot see behavior spread over several
// lines (download to a file, then run it; open a socket, then attach a shell
// to it), so these small per-file state machines run on every logical line of
// a text file, after normalization.

var (
	dlCmdRe      = regexp.MustCompile(`(?i)(?:^|\s|\()(curl|wget|iwr|invoke-webrequest)\s+(.*)$`)
	dlURLRe      = regexp.MustCompile(`(?i)https?://[^\s"'<>)]+`)
	curlOutRe    = regexp.MustCompile(`(?:^|\s)(?:--output[= ]\s*|-[A-Za-z]*o\s*)["']?([^\s"']+)`)
	curlRemoteRe = regexp.MustCompile(`(?:^|\s)(?:-[A-Za-z]*O[A-Za-z]*|--remote-name)(?:\s|$)`)
	wgetOutRe    = regexp.MustCompile(`(?:^|\s)(?:--output-document[= ]\s*|-[A-Za-z]*O\s*)["']?([^\s"']+)`)
	psOutRe      = regexp.MustCompile(`(?i)-outfile\s+["']?([^\s"']+)`)
	chmodXRe     = regexp.MustCompile(`\bchmod\s+(?:-[a-zA-Z]+\s+)*(?:[ugoa]*\+[rw]*x[rwx]*|0?[0-7]?[1357][0-7]{0,2})\s+["']?([^\s"';&|]+)`)
	runInterpRe  = regexp.MustCompile(`^\s*(?:sudo\s+(?:-\S+\s+)*)?(?:(?:/usr)?(?:/local)?/s?bin/)?(?:env\s+)?(?:(?:ba|z|k|da|a)?sh|python[0-9.]*|perl|ruby|node|php|source|\.|pwsh|powershell(?:\.exe)?)\s+(?:-\S+\s+)*["']?([^\s"']+)`)
	runDirectRe  = regexp.MustCompile(`^\s*(?:sudo\s+(?:-\S+\s+)*)?["']?((?:\.{1,2}/|/|~/|\$\w+/|\$\{\w+\}/)[^\s"']*)`)
	verifyRe     = regexp.MustCompile(`(?i)\b(?:sha(?:1|224|256|384|512)sum|shasum|md5sum|b3sum|gpgv?\s+(?:--\S+\s+)*--verify|gpgv\b|cosign\s+verify|minisign\s+-V|openssl\s+dgst|get-filehash|certutil\s+-hashfile|slsa-verifier|sigstore)`)
)

// downloadExec flags a file downloaded with curl/wget that is later executed
// in the same file without a checksum or signature verification in between
// (CMD-DOWNLOAD-EXEC).
type downloadExec struct {
	downloaded map[string]string // base name -> download URL
	chmodded   map[string]bool
	verified   bool
}

type stateHit struct {
	ruleID string
	match  string
	url    string
}

func (d *downloadExec) process(line string) []stateHit {
	hasDL := strings.Contains(line, "curl") || strings.Contains(line, "wget") || strings.Contains(line, "iwr") ||
		strings.Contains(line, "Invoke-WebRequest") || strings.Contains(line, "invoke-webrequest")
	if !hasDL {
		if len(d.downloaded) == 0 {
			return nil
		}
		relevant := strings.Contains(line, "sum") || strings.Contains(line, "gpg") || strings.Contains(line, "verify") ||
			strings.Contains(line, "dgst") || strings.Contains(line, "Hash") || strings.Contains(line, "hash")
		for base := range d.downloaded {
			if relevant {
				break
			}
			relevant = strings.Contains(line, base)
		}
		if !relevant {
			return nil
		}
	}
	var hits []stateHit
	for _, seg := range splitCommands(line) {
		if mayVerify(seg) && verifyRe.MatchString(seg) {
			d.verified = true
		}
		if mayDownload(seg) {
			if m := dlCmdRe.FindStringSubmatch(seg); m != nil {
				d.recordDownload(strings.ToLower(m[1]), m[2])
				continue
			}
		}
		if len(d.downloaded) == 0 {
			continue
		}
		if m := chmodXRe.FindStringSubmatch(seg); m != nil {
			if d.chmodded == nil {
				d.chmodded = map[string]bool{}
			}
			d.chmodded[path.Base(m[1])] = true
			continue
		}
		if d.verified {
			continue
		}
		if m := runInterpRe.FindStringSubmatch(seg); m != nil {
			if url, ok := d.downloaded[path.Base(m[1])]; ok {
				hits = append(hits, stateHit{"CMD-DOWNLOAD-EXEC", strings.TrimSpace(seg), url})
			}
			continue
		}
		if m := runDirectRe.FindStringSubmatch(seg); m != nil {
			base := path.Base(m[1])
			if url, ok := d.downloaded[base]; ok && d.chmodded[base] {
				hits = append(hits, stateHit{"CMD-DOWNLOAD-EXEC", strings.TrimSpace(seg), url})
			}
		}
	}
	return hits
}

// splitCommands splits a shell line at ;, && and ||.
func splitCommands(line string) []string {
	var out []string
	start := 0
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == ';' || c == '\n':
			out = append(out, line[start:i])
			start = i + 1
		case (c == '&' || c == '|') && i+1 < len(line) && line[i+1] == c:
			out = append(out, line[start:i])
			start = i + 2
			i++
		}
	}
	return append(out, line[start:])
}

func mayDownload(seg string) bool {
	return strings.Contains(seg, "curl") || strings.Contains(seg, "wget") || strings.Contains(seg, "iwr") ||
		strings.Contains(seg, "nvoke-") || strings.Contains(seg, "NVOKE-")
}

func mayVerify(seg string) bool {
	return strings.Contains(seg, "sum") || strings.Contains(seg, "gpg") || strings.Contains(seg, "erify") ||
		strings.Contains(seg, "dgst") || strings.Contains(seg, "ash") || strings.Contains(seg, "sigstore")
}

func (d *downloadExec) recordDownload(tool, args string) {
	if tool != "wget" && !strings.Contains(args, "-") {
		return // curl/iwr without flags writes to stdout
	}
	url := dlURLRe.FindString(args)
	var out string
	switch tool {
	case "curl":
		if m := curlOutRe.FindStringSubmatch(args); m != nil && m[1] != "-" && !strings.HasPrefix(m[1], "http") {
			out = m[1]
		} else if curlRemoteRe.MatchString(args) && url != "" {
			out = urlBase(url)
		}
	case "wget":
		if m := wgetOutRe.FindStringSubmatch(args); m != nil {
			if m[1] != "-" {
				out = m[1]
			}
		} else if url != "" {
			out = urlBase(url)
		}
	default: // PowerShell
		if m := psOutRe.FindStringSubmatch(args); m != nil {
			out = m[1]
		}
	}
	if out == "" || out == "/dev/null" {
		return
	}
	if d.downloaded == nil {
		d.downloaded = map[string]string{}
	}
	d.downloaded[path.Base(strings.ReplaceAll(out, `\`, "/"))] = url
	d.verified = false
}

func urlBase(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	return path.Base(u)
}

// pyRevShell flags the classic multi-line Python reverse shell: a socket
// connect followed within a few lines by os.dup2 / pty.spawn / a shell
// subprocess (CMD-REV-SHELL).
type pyRevShell struct {
	socketLine  int // logical line index of the last socket.socket(
	connectLine int // ... and of the last .connect((
	n           int
}

const pyRevShellWindow = 20

var (
	pySocketRe  = regexp.MustCompile(`\bsocket\.socket\(|\bsocket\(\s*(?:socket\.)?AF_INET`)
	pyConnectRe = regexp.MustCompile(`\.connect\(\s*\(`)
	pyShellRe   = regexp.MustCompile(`\bos\.dup2\(|\bpty\.spawn\(|\b(?:subprocess\.(?:call|Popen|run|check_call|check_output)|os\.(?:system|popen|exec[lv]p?e?))\(\s*\[?\s*["'](?:/bin/|/usr/bin/)?(?:ba|z|da)?sh\b`)
)

func (p *pyRevShell) process(line string) []stateHit {
	p.n++
	if !strings.Contains(line, "socket") && !strings.Contains(line, "connect") &&
		!strings.Contains(line, "dup2") && !strings.Contains(line, "spawn") && !strings.Contains(line, "sh") {
		return nil
	}
	if pySocketRe.MatchString(line) {
		p.socketLine = p.n
	}
	if pyConnectRe.MatchString(line) {
		p.connectLine = p.n
	}
	if p.socketLine > 0 && p.connectLine > 0 && p.n-p.connectLine <= pyRevShellWindow &&
		p.connectLine >= p.socketLine && pyShellRe.MatchString(line) {
		return []stateHit{{ruleID: "CMD-REV-SHELL", match: strings.TrimSpace(line)}}
	}
	return nil
}

// envAlias flags the whole process environment being assigned to a variable
// that is later serialized into a network request (EXFIL-ENV-DUMP):
//
//	const e = process.env; fetch(u, {body: JSON.stringify(e)})
type envAlias struct {
	aliases map[string]bool
}

var (
	envAssignRe = regexp.MustCompile(`\b(?:const|let|var)?\s*([A-Za-z_$][\w$]*)\s*=\s*(?:\{\s*\.\.\.\s*process\.env\s*\}|process\.env|Object\.(?:assign\(\s*\{\s*\}\s*,\s*process\.env\s*\)|entries\(\s*process\.env\s*\))|dict\(\s*os\.environ\s*\)|os\.environ(?:\.copy\(\))?)\s*(?:[;,)]|$)`)
	envSendRe   = regexp.MustCompile(`(?i)\b(?:fetch|axios|https?\.request|sendBeacon|XMLHttpRequest|requests\.(?:post|put|get)|urlopen|httpx\.(?:post|put)|got\.post|curl)\b`)
	envSerRe    = regexp.MustCompile(`(?:JSON\.stringify|json\.dumps|urlencode|str)\(\s*([A-Za-z_$][\w$]*)\s*\)`)
	envBodyRe   = regexp.MustCompile(`\b(?:body|data|json)\s*[:=]\s*([A-Za-z_$][\w$]*)\b`)
)

func (e *envAlias) process(line string) []stateHit {
	if strings.Contains(line, "process.env") || strings.Contains(line, "os.environ") {
		for _, m := range envAssignRe.FindAllStringSubmatch(line, -1) {
			if e.aliases == nil {
				e.aliases = map[string]bool{}
			}
			e.aliases[m[1]] = true
		}
	}
	if len(e.aliases) == 0 || !envSendRe.MatchString(line) {
		return nil
	}
	for _, re := range []*regexp.Regexp{envSerRe, envBodyRe} {
		for _, m := range re.FindAllStringSubmatch(line, -1) {
			if e.aliases[m[1]] {
				return []stateHit{{ruleID: "EXFIL-ENV-DUMP", match: strings.TrimSpace(line)}}
			}
		}
	}
	return nil
}
