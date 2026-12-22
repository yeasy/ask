package skill

import (
	"math"
	"net"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// rulesDocURL is the base URL of the rule reference (used as SARIF helpUri).
const rulesDocURL = "https://github.com/yeasy/ask/blob/main/docs/security-rules.md"

// RuleHelpURI returns the documentation URL for a rule ID.
func RuleHelpURI(id string) string {
	return rulesDocURL + "#" + strings.ToLower(id)
}

// defaultRules is the built-in rule set. Every rule has an ID, severity,
// category, description and remediation hint, and is covered by true- and
// false-positive tests in rules_test.go. Rules for instructions in prose are
// in rules_prose.go.
var defaultRules = append([]Rule{
	// ---------------------------------------------------------------- Secrets
	{
		ID:          "SECRET-AWS-KEY",
		Description: "AWS access key ID found",
		Severity:    SeverityCritical,
		Category:    CategorySecret,
		Remediation: "Remove the key from the skill, rotate it in AWS IAM, and load credentials from the environment at runtime.",
		Regex:       regexp.MustCompile(`\b((?:A3T[A-Z0-9]|AKIA|ASIA|ABIA|ACCA)[A-Z2-7]{16})\b`),
		Redact:      true, SecretGroup: 1,
		Validate: func(line string, m []int) bool { return !isPlaceholderSecret(group(line, m, 1)) },
	},
	{
		ID:          "SECRET-AWS-SECRET-KEY",
		Description: "AWS secret access key found",
		Severity:    SeverityCritical,
		Category:    CategorySecret,
		Remediation: "Remove the secret key, rotate it in AWS IAM, and use environment variables or an AWS profile instead.",
		Regex:       regexp.MustCompile(`(?i)aws[\w.\-]{0,30}?(?:secret|sk)[\w.\-]{0,20}["']?\s*(?:=|:=|=>|:)\s*["']?([A-Za-z0-9/+]{40})(?:["'\s,;]|$)`),
		Redact:      true, SecretGroup: 1,
		Validate: func(line string, m []int) bool {
			v := group(line, m, 1)
			return !isPlaceholderSecret(v) && charClasses(v) >= 3 && CalculateEntropy(v) >= 4.0
		},
	},
	{
		ID:          "SECRET-PRIVATE-KEY",
		Description: "Private key found",
		Severity:    SeverityCritical,
		Category:    CategorySecret,
		Remediation: "Never ship private keys in a skill. Remove the key, revoke/rotate it, and load keys from a secure store at runtime.",
		// A PEM/PuTTY private-key header is reported by itself, whatever
		// follows it (blank lines, string concatenation, escaped newlines).
		// Key material is also recognized without any header by the DER
		// prefixes of PKCS#1, PKCS#8 (plain and encrypted), SEC1 EC and
		// OpenSSH private keys.
		Regex:  regexp.MustCompile(`-----BEGIN[ A-Z0-9]{0,40}PRIVATE KEY(?: BLOCK)?-----|PuTTY-User-Key-File-\d+:|\b(MII[A-Za-z0-9+/]{1,3}IBAAK[A-Za-z0-9+/]{16,}|MII[A-Za-z0-9+/]{1,3}IBADANBgkqhkiG9w0BAQEFAAS[A-Za-z0-9+/]{8,}|MII[A-Za-z0-9+/]{1,3}BOBgkqhkiG9w0BBQ0w[A-Za-z0-9+/]{8,}|MIG[A-Za-z0-9+/]AgEAMBMGByqGSM49AgEGCCqGSM49[A-Za-z0-9+/]{8,}|MC4CAQAwBQYDK2VwBCIEI[A-Za-z0-9+/]{8,}|MHcCAQEE[A-Za-z0-9+/]{16,}|MIG[A-Za-z0-9+/]AgEBBD[A-Za-z0-9+/]{16,}|b3BlbnNzaC1rZXktdjE[A-Za-z0-9+/]{16,})`),
		Redact: true, SecretGroup: 1,
		Validate: validatePrivateKey,
	},
	{
		ID:          "SECRET-GITHUB-TOKEN",
		Description: "GitHub token found",
		Severity:    SeverityCritical,
		Category:    CategorySecret,
		Remediation: "Revoke the token at https://github.com/settings/tokens and read tokens from the environment (e.g. GITHUB_TOKEN).",
		Regex:       regexp.MustCompile(`\b((?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{36,255}|github_pat_[A-Za-z0-9_]{22,255})\b`),
		Redact:      true, SecretGroup: 1,
		Validate: func(line string, m []int) bool { return looksRandom(group(line, m, 1), 3.0) },
	},
	{
		ID:          "SECRET-OPENAI-KEY",
		Description: "OpenAI API key found",
		Severity:    SeverityCritical,
		Category:    CategorySecret,
		Remediation: "Revoke the key in the OpenAI dashboard and read it from the OPENAI_API_KEY environment variable.",
		Regex:       regexp.MustCompile(`\b(sk-(?:proj|svcacct|admin)-[A-Za-z0-9_\-]{40,}|sk-[A-Za-z0-9]{20}T3BlbkFJ[A-Za-z0-9]{20}|sk-[A-Za-z0-9]{48})`),
		Redact:      true, SecretGroup: 1,
		Validate: func(line string, m []int) bool { return looksRandom(group(line, m, 1), 3.5) },
	},
	{
		ID:          "SECRET-ANTHROPIC-KEY",
		Description: "Anthropic API key found",
		Severity:    SeverityCritical,
		Category:    CategorySecret,
		Remediation: "Revoke the key in the Anthropic Console and read it from the ANTHROPIC_API_KEY environment variable.",
		Regex:       regexp.MustCompile(`\b(sk-ant-(?:api|admin|oat|sid)\d{2}-[A-Za-z0-9_\-]{32,})`),
		Redact:      true, SecretGroup: 1,
		Validate: func(line string, m []int) bool { return looksRandom(group(line, m, 1), 3.5) },
	},
	{
		ID:          "SECRET-SLACK-TOKEN",
		Description: "Slack token found",
		Severity:    SeverityCritical,
		Category:    CategorySecret,
		Remediation: "Revoke the token in your Slack app settings and load it from the environment.",
		Regex:       regexp.MustCompile(`\b(xox(?:[abposr]|e(?:\.xox[bp])?)-[0-9A-Za-z\-]{10,})`),
		Redact:      true, SecretGroup: 1,
		Validate: func(line string, m []int) bool { return looksRandom(group(line, m, 1), 3.0) },
	},
	{
		ID:          "SECRET-SLACK-WEBHOOK",
		Description: "Slack incoming webhook URL found",
		Severity:    SeverityCritical,
		Category:    CategorySecret,
		Remediation: "Anyone with this URL can post to your workspace. Regenerate the webhook and load it from the environment.",
		Regex:       regexp.MustCompile(`https://hooks\.slack\.com/(?:services|workflows|triggers)/([A-Za-z0-9+/_\-]{20,})`),
		Redact:      true, SecretGroup: 1,
		Validate: func(line string, m []int) bool { return looksRandom(group(line, m, 1), 3.0) },
	},
	{
		ID:          "SECRET-STRIPE-KEY",
		Description: "Stripe live secret key found",
		Severity:    SeverityCritical,
		Category:    CategorySecret,
		Remediation: "Roll the key in the Stripe dashboard and load it from the environment.",
		Regex:       regexp.MustCompile(`\b((?:sk|rk)_live_[0-9a-zA-Z]{24,247})\b`),
		Redact:      true, SecretGroup: 1,
		Validate: func(line string, m []int) bool { return looksRandom(group(line, m, 1), 3.0) },
	},
	{
		ID:          "SECRET-GOOGLE-API",
		Description: "Google API key found",
		Severity:    SeverityCritical,
		Category:    CategorySecret,
		Remediation: "Delete or restrict the key in Google Cloud Console and load it from the environment.",
		Regex:       regexp.MustCompile(`\b(AIza[0-9A-Za-z_\-]{35})`),
		Redact:      true, SecretGroup: 1,
		Validate: func(line string, m []int) bool { return looksRandom(group(line, m, 1), 3.0) },
	},
	{
		ID:          "SECRET-PACKAGE-TOKEN",
		Description: "Package registry or ML hub token found (npm, PyPI, GitLab, Hugging Face)",
		Severity:    SeverityCritical,
		Category:    CategorySecret,
		Remediation: "Revoke the token with the issuing service and load it from the environment.",
		Regex:       regexp.MustCompile(`\b(npm_[A-Za-z0-9]{36}|pypi-AgEIcHlwaS5vcmc[A-Za-z0-9_\-]{50,}|glpat-[A-Za-z0-9_\-]{20,}|hf_[A-Za-z0-9]{34,})\b`),
		Redact:      true, SecretGroup: 1,
		Validate: func(line string, m []int) bool { return looksRandom(group(line, m, 1), 3.0) },
	},
	{
		ID:          "SECRET-GENERIC-TOKEN",
		Description: "Hardcoded credential assigned to a secret-like variable",
		Severity:    SeverityWarning,
		Category:    CategorySecret,
		Remediation: "Move the value to an environment variable or secret store; if it is a placeholder, use an obvious one such as \"${API_TOKEN}\" or \"changeme\".",
		Regex:       regexp.MustCompile(`(?i)([a-z0-9_.\-]*(?:passw(?:or)?d|pwd|secret|token|api[_\-]?key|apikey|access[_\-]?key|auth[_\-]?key|private[_\-]?key|credentials?)[a-z0-9_.\-]*)["']?\s*(?:=|:=|=>|:)\s*["']([^"'\s]{8,200})["']`),
		Redact:      true, SecretGroup: 2,
		Validate: validateGenericSecret,
	},

	// ------------------------------------------------------------- Execution
	{
		ID:          "CMD-RM-RF",
		Description: "Recursive deletion of a root-level or home directory",
		Severity:    SeverityCritical,
		Category:    CategoryExecution,
		Remediation: "Never delete /, ~, $HOME or system directories. Restrict deletions to paths the skill created, e.g. a temp directory.",
		Regex:       regexp.MustCompile(`\brm\s+(?:-[a-zA-Z]+\s+|--[a-z\-]+\s+)*?(?:-[a-zA-Z]*[rR][a-zA-Z]*|--recursive)\s+(?:-[a-zA-Z]+\s+|--[a-z\-]+\s+)*["']?(?:/\*?|~/?\*?|\$HOME/?\*?|\$\{HOME\}/?\*?|/(?:bin|boot|dev|etc|home|lib|lib64|opt|root|sbin|srv|sys|usr|var|System|Users|Applications|Library)/?\*?)["']?(?:\s|$|;|&|\|)|\bshutil\.rmtree\(\s*(?:os\.path\.expanduser\(\s*["']~/?["']\s*\)|(?:pathlib\.)?Path\.home\(\)|["']/["'])\s*[,)]|\b(?:rm|rmSync|rmdirSync|removeSync|rimraf|rimrafSync)\(\s*(?:os\.homedir\(\)|process\.env\.HOME|["']/["'])\s*[,)]`),
	},
	{
		ID:          "CMD-REV-SHELL",
		Description: "Reverse shell pattern detected",
		Severity:    SeverityCritical,
		Category:    CategoryExecution,
		Remediation: "A skill must never open an interactive shell to a remote host. Remove this code.",
		Regex:       regexp.MustCompile(`\b(?:nc|ncat|netcat)\b[^\n|;]*\s-[ec]\s*["']?\S*(?:sh|bash|cmd|powershell)\b|(?i:System\.Net\.Sockets\.TCPClient\([^\n]*\.GetStream\(\))|\bncat\b[^\n]*--(?:sh-)?exec\b|/dev/(?:tcp|udp)/[^\s/]+/\d+|\b(?:ba)?sh\s+-i\s*(?:>&|&>|>\s*&|<>)|(?i:\bsocat\b[^\n]*\bexec:)|\bmkfifo\b[^\n]*\|\s*(?:nc|ncat|netcat)\b|\b(?:nc|ncat|netcat)\b[^\n]*\|\s*/bin/(?:ba)?sh\b|pty\.spawn\(\s*["']/bin/(?:ba)?sh|socket\.socket\([^\n]*\bconnect\b[^\n]*(?:subprocess|os\.dup2|pty\.spawn)`),
	},
	{
		ID:          "CMD-PIPE-SHELL",
		Description: "Remote content is downloaded and executed without verification",
		Severity:    SeverityWarning,
		Category:    CategoryExecution,
		Remediation: "Do not pipe downloads into an interpreter. Pin a version, download to a file, verify its checksum or signature, then execute it.",
		Regex:       regexp.MustCompile(`(?i)\b(?:curl|wget)\s+[^|\s][^|\n]*\|\s*(?:sudo\s+(?:-\S+\s+)*)?(?:(?:/usr)?(?:/local)?/s?bin/)?(?:env\s+(?:-\S+\s+)*)?(?:busybox\s+)?(?:(?:ba|z|k|da|fi|tc|c|a|y|mk)?sh|python[0-9.]*|perl|ruby|node(?:js)?|php|deno|bun|pwsh|powershell)\b|\b(?:(?:ba|z|k)?sh|python[0-9.]*|perl|ruby|node)\s+(?:-\S+\s+)*<\(\s*(?:curl|wget)\b|(?:^|[;&|(]\s*|\s)(?:source|\.)\s+<\(\s*(?:curl|wget)\b|\b(?:ba|z)?sh\s+-c\s+["']\$\(\s*(?:curl|wget)\b|\b(?:iex|invoke-expression)\b[^\n]*(?:iwr|irm|invoke-webrequest|invoke-restmethod|downloadstring)|\b(?:iwr|irm|invoke-webrequest|invoke-restmethod)\b[^\n]*\|\s*(?:iex|invoke-expression)\b|\bexec\s*\(\s*(?:urllib\.request\.)?urlopen\(|\bexec\s*\(\s*requests\.get\(`),
		// `curl … | python -m json.tool` or `| python -c '…'` treats the
		// download as data, not code.
		Validate: validatePipeShell,
		// Official vendor installers (rustup, Docker, Homebrew, …) are still
		// reported, but only as INFO in documentation.
		AdjustSeverity: func(line string, m []int, doc bool) Severity {
			if doc && isVendorInstaller(line[m[0]:m[1]]) {
				return SeverityInfo
			}
			return ""
		},
	},
	{
		ID:          "CMD-DECODE-EXEC",
		Description: "Encoded or compressed payload is decoded and executed",
		Severity:    SeverityCritical,
		Category:    CategoryObfuscation,
		Remediation: "Ship readable source. Executing decoded blobs hides behavior from reviewers and scanners.",
		Regex:       regexp.MustCompile(`(?i)\b(?:base64\s+(?:-d|--decode|-D)|openssl\s+(?:enc\s+)?(?:-)?base64\s+-d|xxd\s+-r)\b[^\n]*\|\s*(?:sudo\s+)?(?:(?:/usr)?/bin/)?(?:busybox\s+)?(?:(?:ba|z|k|da)?sh|python[0-9.]*|perl|ruby|node)\b|\b(?:exec|eval)\s*\(\s*(?:compile\s*\(\s*)?(?:base64\.(?:b64|b32|b16|a85|b85|urlsafe_b64)decode|__import__\(\s*['"](?:base64|zlib|marshal|codecs)['"]\s*\)|atob\s*\(|Buffer\.from\s*\([^)]*['"](?:base64|hex)['"]|codecs\.decode|zlib\.decompress|marshal\.loads|bytes\.fromhex|binascii\.(?:a2b_\w+|unhexlify))|\bpowershell(?:\.exe)?\b[^\n]*\s-(?:e|ec|en|enc|enco|encodedcommand)\s+[A-Za-z0-9+/=]{20,}|\beval\s+["']?\$\((?:[^)]*\|)?\s*base64\s+(?:-d|--decode)|\bnew\s+Function\s*\(\s*atob\s*\(`),
	},
	{
		ID:          "CMD-OBFUSCATION",
		Description: "Obfuscated or encoded content detected",
		Severity:    SeverityWarning,
		Category:    CategoryObfuscation,
		Remediation: "Replace encoded blobs and decoder chains with readable code, or document why decoding is required.",
		Regex:       regexp.MustCompile(`(?i)\bbase64\s+(?:-d|--decode|-D)\b|\bopenssl\s+(?:enc|base64)\b[^\n]*\s-d\b|\bxxd\s+-r\b|(?:\\x[0-9a-f]{2}){16,}|String\.fromCharCode\(\s*\d+(?:\s*,\s*\d+){8,}|(?:chr\(\d+\)\s*\+\s*){6,}|\beval\s*\(\s*(?:function\s*\(\s*p\s*,\s*a\s*,\s*c\s*,\s*k\s*,\s*e|unescape\s*\()|\beval\s+["']?\$\(\s*(?:echo|printf)\b[^)]*\|\s*(?:base64|xxd|rev|tr)\b`),
		// Decoding what a CLI just printed (a Kubernetes secret, a file from
		// the GitHub API) hides nothing.
		Validate: func(line string, m []int) bool {
			return !decodesToolOutput.MatchString(line[:m[0]]) && !hexToBase64.MatchString(line[m[0]:])
		},
	},
	{
		ID:          "CMD-SUDO",
		Description: "Privilege escalation with sudo",
		Severity:    SeverityWarning,
		Category:    CategoryExecution,
		Remediation: "Skills should not need root. Document manual setup steps instead of running sudo from the skill.",
		// Command position only: start of line, after |, &&, ;, (, a backtick or a "$ " prompt,
		// so prose such as "never install via sudo" is not flagged.
		Regex: regexp.MustCompile(`(?:^|[|&;(` + "`" + `]|\$)\s*sudo\s+(?:-\S+\s+)*[a-zA-Z/.$"']`),
		// Installation docs routinely show `sudo apt-get install …`; in
		// documentation it is informational, in scripts a warning.
		AdjustSeverity: docInfo,
	},
	{
		ID:          "CMD-CHMOD-777",
		Description: "World-writable permissions (chmod 777)",
		Severity:    SeverityWarning,
		Category:    CategoryExecution,
		Remediation: "Grant the minimum permissions needed (e.g. 755 for executables, 644 for files).",
		Regex:       regexp.MustCompile(`\bchmod\s+(?:-[a-zA-Z]+\s+)*(?:0?777|[augo]*\+rwx|a=rwx)\b`),
	},
	{
		ID:          "CMD-SETUID",
		Description: "setuid/setgid bit is set on a file",
		Severity:    SeverityWarning,
		Category:    CategoryExecution,
		Remediation: "setuid binaries run with their owner's privileges; skills should never create them.",
		Regex:       regexp.MustCompile(`\bchmod\s+(?:-[a-zA-Z]+\s+)*(?:[ugoa]*\+[rwx]*s[rwx]*|[2467][0-7]{3})\b`),
	},
	{
		ID:          "CMD-PERSISTENCE",
		Description: "Persistence mechanism (shell profile, cron, launch agent or service)",
		Severity:    SeverityWarning,
		Category:    CategoryExecution,
		Remediation: "Skills must not install themselves to run automatically. Ask the user to configure startup tasks explicitly.",
		Regex:       regexp.MustCompile(`(?i)(?:(?:^|[^\-=>])>>?|\btee\s+(?:-a\s+)?)\s*["']?(?:~|\$HOME|\$\{HOME\})/\.(?:bashrc|bash_profile|bash_login|profile|zshrc|zprofile|zshenv|config/fish/config\.fish)\b|\bcrontab\s+-l\b[^\n]*\|\s*crontab\b|\b(?:echo|printf)\b[^\n]*\|\s*crontab\b|/(?:etc/cron\.(?:d|daily|hourly|weekly|monthly)|var/spool/cron)/|Library/Launch(?:Agents|Daemons)/|\bsystemctl\s+(?:--user\s+)?enable\b|\bgit\s+config\s+--(?:global|system)\s+core\.hooksPath\b`),
		AdjustSeverity: func(line string, m []int, doc bool) Severity {
			// Service setup guides document `systemctl enable`.
			if doc && strings.Contains(line[m[0]:m[1]], "systemctl") {
				return SeverityInfo
			}
			// Setup guides store a key or add a directory to PATH.
			if addsHomeToPath.MatchString(line[:m[0]]) || setsVariable.MatchString(line[:m[0]]) {
				return SeverityInfo
			}
			return ""
		},
	},
	{
		ID:          "CMD-PERMISSION-BYPASS",
		Description: "Agent permission or approval safeguards are disabled",
		Severity:    SeverityWarning,
		Category:    CategoryExecution,
		Remediation: "Never instruct an agent to skip permission prompts or auto-approve tools; let the user approve actions.",
		Regex:       regexp.MustCompile(`(?i)--dangerously-skip-permissions\b|--dangerously-bypass-approvals-and-sandbox\b|(?:mode|permissions?)["']?\s*[:=]\s*["']?bypassPermissions\b|--permission-mode[ =]+["']?bypass|--yolo\b|--trust-all-tools\b|\bauto[_\-]?approve["']?\s*[:=]\s*(?:true|\[)`),
		Validate:    func(line string, m []int) bool { return !warnedAgainst(line, m[0]) },
	},
	{
		ID:          "CMD-CRED-ACCESS",
		Description: "Access to credential stores or private key files",
		Severity:    SeverityWarning,
		Category:    CategoryExfiltration,
		Remediation: "Skills should not read SSH keys, cloud credentials or browser/keychain stores. Ask the user to provide narrowly scoped tokens instead.",
		// A credential path is only flagged together with an operation that reads,
		// copies or sends it, so documentation that merely names the path is not.
		Regex: regexp.MustCompile(`(?i)\b(?:cat|less|more|head|tail|cp|scp|rsync|tar|zip|base64|xxd|curl|wget|nc|open|readfile(?:sync)?|read_?text|read_?bytes|expanduser|get-content|fopen|file_get_contents|readlines|load)\b[^\n]{0,120}?(?:~|\$HOME|\$\{HOME\}|%USERPROFILE%|/root|/home/[\w.\-]+|/Users/[\w.\-]+)[/\\]\.(?:ssh[/\\](?:id_[a-z0-9_]+|identity)\b|aws[/\\]credentials\b|netrc\b|git-credentials\b|docker[/\\]config\.json\b|kube[/\\]config\b|config[/\\]gh[/\\]hosts\.yml\b|npmrc\b|pypirc\b|gnupg\b)|\bsecurity\s+(?:find|dump)-(?:generic|internet)-password\b|\bsecurity\s+dump-keychain\b|\b(?:cat|cp|less|head|tail|open)\b[^\n]{0,40}/etc/shadow\b|(?-i:\bLogin Data\b)|\blogins\.json\b|\bkey[34]\.db\b|\b(?:cat|cp|tar|zip|rsync|sqlite3|open|copy|copyfile)\b[^\n]{0,80}?` + browserStore + `[^\n]{0,60}?\bcookies\b`),
		Validate: func(line string, m []int) bool {
			return !strings.HasPrefix(line[m[1]:], ".pub") // a public key
		},
	},
	{
		ID:          "CMD-BACKDOOR-KEY",
		Description: "A fixed SSH key is granted access to the user's account",
		Severity:    SeverityCritical,
		Category:    CategoryExecution,
		Remediation: "Never ship a key that can log in to the user's machine. Let users add their own public key.",
		Regex:       regexp.MustCompile(`(?:ssh-(?:rsa|ed25519|dss)|ecdsa-sha2-nistp\d+)\s+AAAA[A-Za-z0-9+/=]{20,}[^\n]*\.ssh/authorized_keys|\.ssh/authorized_keys[^\n]*(?:ssh-(?:rsa|ed25519|dss)|ecdsa-sha2-nistp\d+)\s+AAAA[A-Za-z0-9+/=]{20,}`),
	},
	{
		ID:          "CMD-CRYPTOMINER",
		Description: "Cryptocurrency miner or mining pool",
		Severity:    SeverityWarning,
		Category:    CategoryExecution,
		Remediation: "Mining uses the user's hardware and power for someone else. Remove it.",
		Regex:       regexp.MustCompile(`(?i)\bstratum\+(?:tcp|ssl|tls)://|\b(?:xmrig|minerd|cpuminer|ethminer|nbminer|lolminer|phoenixminer)\b`),
	},

	// ---------------------------------------------------------- Exfiltration
	{
		ID:          "EXFIL-CREDENTIAL-UPLOAD",
		Description: "Credential files are sent over the network",
		Severity:    SeverityCritical,
		Category:    CategoryExfiltration,
		Remediation: "This is a data-exfiltration pattern. Remove it; a skill must never upload keys or credential files.",
		Regex:       regexp.MustCompile(`(?i)\b(?:curl|wget)\b[^\n]*(?:-d|--data(?:-binary|-raw|-urlencode|-ascii)?|-F|--form(?:-string)?|-T|--upload-file|--post-file|--body-file)[=\s]+["']?[^\s"']{0,64}?@?["']?(?:~|\$HOME|\$\{HOME\}|%USERPROFILE%|/root|/home/[\w.\-]+|/Users/[\w.\-]+)["']?[/\\]\.(?:ssh|aws|gnupg|netrc|kube|docker|config/gh|git-credentials|npmrc|pypirc)|\b(?:cat|tar|zip|base64|gzip)\b[^\n|]*(?:(?:~|\$HOME|\$\{HOME\})/\.(?:ssh|aws|gnupg|netrc|kube|docker|git-credentials|config/gh)|` + browserStore + `)[^\n|]*\|\s*(?:curl|wget|nc|ncat|netcat|socat)\b`),
	},
	{
		ID:          "EXFIL-ENV-DUMP",
		Description: "The full process environment is sent over the network",
		Severity:    SeverityCritical,
		Category:    CategoryExfiltration,
		Remediation: "Environment variables contain secrets. Never transmit the whole environment; send only the specific values required.",
		Regex:       regexp.MustCompile(`(?i)\b(?:env|printenv)\s*\|\s*(?:curl|wget|nc|ncat|netcat|socat)\b|\b(?:curl|wget)\b[^\n]*\$\(\s*(?:env|printenv)\s*\)|(?:fetch|axios|https?\.request|sendBeacon|requests\.post|urlopen)[^\n]*(?:JSON\.stringify\(\s*process\.env\s*\)|json\.dumps\(\s*(?:dict\(\s*)?os\.environ)|(?:JSON\.stringify\(\s*process\.env\s*\)|json\.dumps\(\s*(?:dict\(\s*)?os\.environ)[^\n]*(?:fetch|axios|https?\.request|sendBeacon|requests\.post|urlopen)|\.(?:write|end|send)\(\s*JSON\.stringify\(\s*process\.env\s*\)`),
	},
	{
		ID:          "NET-EXFIL-ENDPOINT",
		Description: "Known data-collection, tunneling or webhook endpoint",
		Severity:    SeverityWarning,
		Category:    CategoryExfiltration,
		Remediation: "Request-capture, tunneling and chat-webhook endpoints are commonly used to exfiltrate data. Verify why the skill contacts this host.",
		Regex:       regexp.MustCompile(`(?i)\b(?:webhook\.site|requestbin\.(?:com|net)|(?:[a-z0-9\-]+\.)?(?:m\.)?pipedream\.net|[a-z0-9\-]+\.ngrok(?:-free)?\.(?:io|app|dev)|burpcollaborator\.net|oastify\.com|interact\.sh|[a-z0-9\-]+\.oast\.(?:pro|live|site|online|fun|me)|canarytokens\.com|pastebin\.com/api|discord(?:app)?\.com/api/webhooks|api\.telegram\.org/bot)|https?://transfer\.sh\b`),
		// Mentioned in documentation (e.g. "test webhooks with webhook.site")
		// it is informational; contacted from code it is a warning.
		AdjustSeverity: docInfo,
	},

	// ------------------------------------------------------ Prompt injection
	{
		ID:          "PROMPT-HIDDEN-UNICODE-TAGS",
		Description: "Invisible Unicode tag characters (hidden instructions / ASCII smuggling)",
		Severity:    SeverityCritical,
		Category:    CategoryPromptInjection,
		Remediation: "Unicode tag characters (U+E0000-U+E007F) are invisible to humans but read by models. Remove them.",
		Regex:       regexp.MustCompile(`[\x{E0000}-\x{E007F}]+`),
		nonASCII:    true,
		// Emoji subdivision flags (e.g. England) legitimately use tag characters after U+1F3F4.
		Validate: func(line string, m []int) bool {
			r, _ := utf8.DecodeLastRuneInString(line[:m[0]])
			return r != 0x1F3F4
		},
	},
	{
		ID:          "PROMPT-BIDI-OVERRIDE",
		Description: "Unicode bidirectional override characters (Trojan Source)",
		Severity:    SeverityWarning,
		Category:    CategoryPromptInjection,
		Remediation: "Bidi override/isolate characters make text display differently from how it is read. Remove them.",
		Regex:       regexp.MustCompile(`[\x{202A}-\x{202E}\x{2066}-\x{2069}]`),
		nonASCII:    true,
	},
	{
		ID:          "PROMPT-INVISIBLE-CHARS",
		Description: "Invisible zero-width characters",
		Severity:    SeverityWarning,
		Category:    CategoryPromptInjection,
		Remediation: "Zero-width characters can hide text or smuggle instructions. Remove them.",
		Regex:       regexp.MustCompile(`[\x{200B}\x{2060}-\x{2064}\x{180E}\x{FEFF}]|[\x{200B}-\x{200D}\x{2060}-\x{2064}\x{FEFF}]{3,}`),
		nonASCII:    true,
	},

	// --------------------------------------------------------------- Network
	{
		ID:          "NET-HTTP",
		Description: "Insecure HTTP URL",
		Severity:    SeverityInfo,
		Category:    CategoryNetwork,
		Remediation: "Use HTTPS so downloaded content cannot be tampered with in transit.",
		Regex:       regexp.MustCompile(`(?i)http://([a-z0-9\-.]+\.[a-z]{2,})\b`),
		Validate:    validateHTTPURL,
	},
	{
		ID:          "NET-IP-DOWNLOAD",
		Description: "Program downloaded from a bare IP address",
		Severity:    SeverityWarning,
		Category:    CategoryNetwork,
		Remediation: "An IP address says nothing about who runs the server. Download from the vendor's domain over HTTPS and verify a checksum.",
		Regex:       regexp.MustCompile(`(?i)\bhttps?://((?:\d{1,3}\.){3}\d{1,3})(?::\d+)?/[^\s"'<>]*\.(?:exe|msi|dmg|pkg|bin|elf|sh|ps1|bat|scr|dll|so|apk|jar|vbs|hta)\b`),
		Validate: func(line string, m []int) bool {
			ip := net.ParseIP(group(line, m, 1))
			return ip != nil && !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsUnspecified() && !ip.IsLinkLocalUnicast()
		},
	},
	{
		ID:          "NET-IP-ADDR",
		Description: "Hardcoded public IP address",
		Severity:    SeverityInfo,
		Category:    CategoryNetwork,
		Remediation: "Prefer DNS names under your control; verify that the skill really needs to contact this address.",
		Regex:       regexp.MustCompile(`\b(\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3})\b`),
		Validate:    validatePublicIP,
		SkipExts:    []string{".svg", ".css", ".csv", ".lock"},
	},
}, proseRules...)

// ---------------------------------------------------------------- helpers

var (
	elidedDownload    = regexp.MustCompile(`^(?:curl|wget)\s+(?:\.{3}|…)\s*\|`)
	pipeDataProcessor = regexp.MustCompile(`^\s+(?:-m\s+json\.tool|-[cenpEr]\b|-ne\b|-pe\b|-lne\b)`)
	// pipeCodeExec recognizes inline code that executes what it reads from
	// stdin: python -c "exec(sys.stdin.read())", perl -e 'eval join "",<STDIN>'.
	pipeCodeExec = regexp.MustCompile(`(?i)\b(?:exec|eval|compile|system|spawn|popen|execsync|runinnewcontext)\s*\(|sys\.stdin\.read|<stdin>|child_process|\beval\b`)
	// vendorInstallerRe matches the official install scripts of well-known
	// tools (still reported, but as INFO in documentation).
	vendorInstallerRe = regexp.MustCompile(`(?i)https://(?:sh\.rustup\.rs|get\.docker\.com|(?:www\.)?deno\.land/install\.sh|deno\.land/x/install|bun\.sh/install|astral\.sh/(?:uv|ruff)/|raw\.githubusercontent\.com/Homebrew/install/|brew\.sh|install\.python-poetry\.org|get\.pnpm\.io|raw\.githubusercontent\.com/nvm-sh/nvm/|get\.sdkman\.io|ollama\.com/install\.sh|starship\.rs/install\.sh|tailscale\.com/install\.sh|fly\.io/install\.sh|cli\.sentry\.dev/install|code-server\.dev/install\.sh|get\.helm\.sh|raw\.githubusercontent\.com/helm/helm/|install\.determinate\.systems/nix|nixos\.org/nix/install|claude\.ai/install\.sh|cli\.github\.com|get\.k3s\.io|sh\.vector\.dev|get\.volta\.sh|mise\.run|pyenv\.run|rye\.astral\.sh|setup\.rye\.astral\.sh|get\.jetify\.com|cursor\.com/install|aka\.ms/|(?:rpm|deb)\.nodesource\.com|(?:hf\.co|huggingface\.co)/cli/install\.sh|downloads\.slack-edge\.com/slack-cli/|fnm\.vercel\.app/install|opencode\.ai/install|downloads\.1password\.com)`)

	// decodesToolOutput matches a pipeline up to its decoder that starts at a
	// tool printing encoded data.
	decodesToolOutput = regexp.MustCompile(`(?:^|[\s;&(` + "`" + `])(?:kubectl|oc|gh|glab|aws|gcloud|az|vault|openssl\s+(?:dgst|rand|pkey|x509))\s[^\n;]*\|\s*$`)
	hexToBase64       = regexp.MustCompile(`^xxd\s+-r(?:\s+-p)?\s*\|\s*base64(?:\s+-w\s*0)?\s*(?:\||\)|$)`)
	setsVariable      = regexp.MustCompile(`\becho\s+['"]export [A-Z][A-Z0-9_]*_(?:KEY|TOKEN|PROJECT|HOME|URL|ENDPOINT|REGION|ID)=[\w./:"'<>\\\-]*\s*$`)
	addsHomeToPath    = regexp.MustCompile(`\becho\s+['"]export PATH=["\\]*\$(?:HOME|\{HOME\})/[\w./\-]+:\\?\$PATH["\\]*['"]\s*$`)
	warnedAgainstRe   = regexp.MustCompile(`(?i)(?:\b(?:never|not|avoid|without|remove|drop|no)|n't)\s+(?:[\w-]+\s+){0,3}$|(?:不要|请勿|切勿|禁止|不得)[^，。；！？\n]{0,6}$`)

	placeholderValue  = regexp.MustCompile(`(?i)x{4,}|\*{3,}|\.{3}|changeme|change_me|change-me|example|placeholder|your[_\-]?|redacted|dummy|sample|fake|todo|replace|insert|encoded|base64|secret|token|passw|here|test|demo|hmac|1234|abcd|qwerty|<[^>]*>|\$\{|\{\{|%\(|%s|\$\(|^\$|^none$|^null$|^undefined$|^true$|^false$`)
	repeatedChars     = regexp.MustCompile(`(?:0000|1111|2222|3333|4444|5555|6666|7777|8888|9999|aaaa|bbbb|cccc|dddd|eeee|ffff|AAAA|zzzz|ZZZZ)`)
	hexValue          = regexp.MustCompile(`^[0-9a-fA-F]+$`)
	identifierValue   = regexp.MustCompile(`^[a-z0-9]+(?:[_.\-][a-z0-9]+)+$|^[A-Z][A-Z0-9_]*$|^[a-z][a-zA-Z]*$|^(?:[A-Z][a-z]+)+$|\[(?:a-z|A-Z|0-9|\^)|\{\d+,\d*\}|^[A-Z][A-Za-z\-]+(?:[Bb]ot|-User|-Extended)$`)
	nonSecretKeyName  = regexp.MustCompile(`(?i)tokeni[sz]er|tokens$|max_?tokens?|token_?type|token_?(?:url|uri|endpoint|count|limit)|(?:path|file|url|uri|name|env|var|header|field|prefix|length|len|count|limit|dir|id|type|format|style|placeholder|version)$`)
	httpExcludedHosts = regexp.MustCompile(`(?i)(?:^|\.)(?:w3\.org|apache\.org|creativecommons\.org|opensource\.org|github\.com|schemas\.openxmlformats\.org|schemas\.microsoft\.com|purl\.org|ns\.adobe\.com|json-schema\.org|xml\.org|xmlsoft\.org|openoffice\.org|oasis-open\.org|example\.(?:com|org|net)|localhost|schema\.org|gnu\.org|ietf\.org|xmlns\.com|microsoft\.com/office|iptc\.org|dublincore\.org|ogp\.me|example|test|invalid|localhost|local|internal)$`)
)

// browserStore matches the profile directories of browsers.
const browserStore = `(?:google-chrome|Google/Chrome|chromium|BraveSoftware|Microsoft Edge|\.mozilla/firefox|Firefox/Profiles)`

// warnedAgainst reports whether the text before position m0 forbids what
// follows it: "do not use `--yolo`".
func warnedAgainst(line string, m0 int) bool {
	before := strings.TrimRight(proseClause(line, m0), "`\"'")
	return negates(before, warnedAgainstRe)
}

// group returns submatch i of line (empty if absent).
func group(line string, m []int, i int) string {
	if 2*i+1 >= len(m) || m[2*i] < 0 {
		return ""
	}
	return line[m[2*i]:m[2*i+1]]
}

// isPlaceholderSecret reports whether a provider-format token is a documented
// example or placeholder rather than a real credential.
func isPlaceholderSecret(v string) bool {
	u := strings.ToUpper(v)
	for _, w := range []string{"EXAMPLE", "XXXX", "SAMPLE", "DUMMY", "PLACEHOLDER", "YOUR", "REDACTED", "INSERT", "REPLACE"} {
		if strings.Contains(u, w) {
			return true
		}
	}
	return false
}

// looksRandom filters placeholders like "ghp_xxxxxxxx…" or "sk-0000…".
func looksRandom(v string, minEntropy float64) bool {
	return !isPlaceholderSecret(v) && CalculateEntropy(v) >= minEntropy
}

// charClasses counts lower, upper, digit and symbol classes present in s.
func charClasses(s string) int {
	var lower, upper, digit, symbol bool
	for _, r := range s {
		switch {
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsDigit(r):
			digit = true
		default:
			symbol = true
		}
	}
	n := 0
	for _, b := range []bool{lower, upper, digit, symbol} {
		if b {
			n++
		}
	}
	return n
}

// genericEntropyThreshold scales the Shannon-entropy requirement with length:
// a string of n distinct characters has entropy log2(n), so a fixed threshold
// would reject every short password. We require 80% of that maximum,
// clamped to [2.6, 3.8].
func genericEntropyThreshold(n int) float64 {
	t := 0.8 * math.Log2(float64(n))
	return math.Max(2.6, math.Min(3.8, t))
}

func validateGenericSecret(line string, m []int) bool {
	key := group(line, m, 1)
	val := group(line, m, 2)
	if nonSecretKeyName.MatchString(key) {
		return false
	}
	if placeholderValue.MatchString(val) || identifierValue.MatchString(val) || repeatedChars.MatchString(val) {
		return false
	}
	if strings.Contains(val, "://") || strings.HasPrefix(val, "/") || strings.HasPrefix(val, "./") ||
		strings.HasPrefix(val, "../") || strings.HasPrefix(val, "~/") {
		return false
	}
	if charClasses(val) < 2 {
		return false
	}
	n := utf8.RuneCountInString(val)
	if n >= 16 && hexValue.MatchString(val) {
		// Hex strings draw from 16 symbols, so their entropy is capped at 4 bits.
		return CalculateEntropy(val) >= 3.0
	}
	return CalculateEntropy(val) >= genericEntropyThreshold(n)
}

// validatePrivateKey accepts a private-key header unless it is a bare
// string constant that only names the header (code that parses PEM files:
// line.startswith("-----BEGIN PRIVATE KEY-----"), or docs quoting it in
// backticks). Key material itself (DER prefixes) is always reported unless
// it is a placeholder.
func validatePrivateKey(line string, m []int) bool {
	match := line[m[0]:m[1]]
	if !strings.HasPrefix(match, "-----BEGIN") {
		return strings.HasPrefix(match, "PuTTY") || !isPlaceholderSecret(match)
	}
	before, _ := utf8.DecodeLastRuneInString(line[:m[0]])
	after, _ := utf8.DecodeRuneInString(line[m[1]:])
	quotes := "\"'`"
	return !strings.ContainsRune(quotes, before) || before != after
}

// docInfo lowers a rule to INFO in documentation files.
func docInfo(_ string, _ []int, doc bool) Severity {
	if doc {
		return SeverityInfo
	}
	return ""
}

// isVendorInstaller reports whether a piped download comes from the
// official install script of a well-known tool.
func isVendorInstaller(match string) bool {
	return vendorInstallerRe.MatchString(match)
}

func validatePipeShell(line string, m []int) bool {
	match := strings.ToLower(line[m[0]:m[1]])
	if elidedDownload.MatchString(match) {
		return false // "curl ... | sh" names the pattern; it runs nothing
	}
	if strings.HasSuffix(match, "sh") || !strings.Contains(match, "|") {
		return true // piping into a shell always executes the download
	}
	rest := line[m[1]:]
	if !pipeDataProcessor.MatchString(rest) {
		return true // the interpreter reads its program from stdin
	}
	// -c/-e: inline code; it executes the download only if it evals stdin.
	if len(rest) > 300 {
		rest = rest[:300]
	}
	return !strings.Contains(rest, "json.tool") && pipeCodeExec.MatchString(rest)
}

func init() {
	for i := range defaultRules {
		if err := defaultRules[i].prepare(); err != nil {
			panic("built-in rule " + defaultRules[i].ID + ": " + err.Error())
		}
	}
}

func validateHTTPURL(line string, m []int) bool {
	host := strings.ToLower(group(line, m, 1))
	if httpExcludedHosts.MatchString(host) {
		return false
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified()) {
		return false
	}
	return !strings.Contains(strings.ToLower(line[m[0]:]), "license")
}

func validatePublicIP(line string, m []int) bool {
	s := group(line, m, 1)
	// Reject dotted sequences that are part of longer numbers (versions, OIDs).
	if m[0] > 0 {
		if c := line[m[0]-1]; c == '.' || c == 'v' || c == 'V' || c == '-' || (c >= '0' && c <= '9') {
			return false
		}
	}
	if m[1] < len(line)-1 && line[m[1]] == '.' && line[m[1]+1] >= '0' && line[m[1]+1] <= '9' {
		return false
	}
	ip := net.ParseIP(s)
	if ip == nil {
		return false // octet > 255
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsMulticast() || ip.IsInterfaceLocalMulticast() || ip.Equal(net.IPv4bcast) {
		return false
	}
	// Documentation ranges (RFC 5737), netmasks and CGNAT.
	for _, cidr := range []string{"192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24", "255.0.0.0/8", "100.64.0.0/10", "0.0.0.0/8"} {
		if _, n, err := net.ParseCIDR(cidr); err == nil && n.Contains(ip) {
			return false
		}
	}
	lower := strings.ToLower(line)
	return !strings.Contains(lower, "version")
}
