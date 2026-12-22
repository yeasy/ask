# ASK: Agent Skills Kit

<p align="center">
  <img src="assets/logo.png" alt="ASK Logo" width="150"/>
</p>

<h3 align="center">One command. Every agent.</h3>

<p align="center">
  Install once — works with Claude, Cursor, Codex, Copilot, Windsurf, Gemini, OpenClaw, and 12 more.
</p>

<p align="center">
  <a href="https://github.com/yeasy/ask/releases"><img src="https://img.shields.io/github/v/release/yeasy/ask?style=flat-square&color=blue" alt="Release"></a>
  <a href="https://github.com/yeasy/ask/blob/main/LICENSE"><img src="https://img.shields.io/github/license/yeasy/ask?style=flat-square" alt="License"></a>
  <a href="https://github.com/yeasy/ask/stargazers"><img src="https://img.shields.io/github/stars/yeasy/ask?style=flat-square" alt="Stars"></a>
  <a href="https://goreportcard.com/report/github.com/yeasy/ask"><img src="https://goreportcard.com/badge/github.com/yeasy/ask?style=flat-square" alt="Go Report Card"></a>
  <img src="https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go" alt="Go Version">
</p>

<p align="center">
  <a href="README.md">English</a> | <a href="README_zh.md">中文</a>
</p>

---

<p align="center">
  <a href="#-why-ask">💡 Why ASK</a> •
  <a href="#-quick-start">🚀 Quick Start</a> •
  <a href="#-key-features">✨ Features</a> •
  <a href="#️-security">🛡️ Security</a> •
  <a href="#-commands">📋 Commands</a> •
  <a href="docs/README.md">📚 Documentation</a>
</p>

---

<p align="center">
  <img src="docs/images/demo.svg" alt="Searching for a PDF skill and installing it, listing the agents that can use it, and ASK refusing a skill that contains a reverse shell" width="800"/>
</p>

## 💡 Why ASK

You find a great skill on Claude, but you also use Cursor.
You set up rules in Cursor, but your teammate uses Copilot.
You want to audit third-party skills, but there's no standard tool.

**Share one skill across agents in the same project.** ASK scans the files before installing and records the commit and content hash in `ask.lock`. Try the PDF skill from your project directory.

```bash
ask install anthropics/pdf --agent claude
ask list
```

Look for `Shared, Claude Code` in the `AGENTS` column of the `pdf` row. "Shared" covers Codex, Cursor, GitHub Copilot, Gemini CLI and ten more agents that read `.agents/skills` directly; ASK links the skill for Claude Code, which does not.

**Help agents navigate your project.** Run `ask doctor --project` at the project root to spot stale paths and commands in your guide. Or open `ask serve` and choose **Review project** to preview and copy or append suggestions. This works even before you install a skill.

[Review a project](docs/images/project-guide.png) · [Check a skill’s origin](docs/images/skill-detail.png)

## ✨ Key Features

| Feature | Description |
| :--- | :--- |
| **🤖 19 Agents, One CLI** | Install once, auto-sync to Claude, Cursor, Codex, Copilot, Windsurf, Gemini CLI, OpenClaw, and 12 more. No vendor lock-in. |
| **📦 Reproducible Installs** | `ask.lock` pins the exact commit and a content hash of every skill. `ask lock-install` restores and verifies them, like `npm ci`. Installs are atomic: a failure or Ctrl-C never leaves a half-installed skill. |
| **🛡️ Security Scanner** | [69 documented rules](docs/security-rules.md) for secrets, reverse shells, `curl \| sh`, exfiltration, prompt injection, hidden Unicode, disguised binaries and more. SARIF 2.1.0, JSON, HTML and Markdown reports; a reliable CI gate with clear exit codes. |
| **🚦 Trust Gate** | Every install is scored A–F on the exact files being installed. Any critical finding means grade F, and grade F is blocked. |
| **🔍 Curated Registry** | Search across the [official registry](https://github.com/yeasy/awesome-agent-skills), GitHub repos, and community sources. |
| **⚡ Blazing Fast** | Written in Go. One shallow, sparse fetch per repository, a local search index of about 18 MB for the default sources, parallel update checks, and no runtime dependencies besides git. |
| **🔌 Offline & Enterprise** | Offline mode, private repos and GitHub Enterprise (tokens are never written to disk), source allow-lists, `require_lock`, and audit reports. |
| **🌎 Global & Local** | Project-specific skills (`.agents/skills`) or user-wide tools (`~/.ask/skills`). |
| **🖥️ Desktop & Web** | Beautiful UI via `ask serve` web server or native desktop app via [Wails](https://wails.io). |

## 🖥️ Web UI & Desktop App

<p align="center">
  <img src="docs/images/dashboard.png" alt="ASK dashboard" width="800"/>
</p>

Open a project in the web or desktop app to see which skills each agent has. Moving to Cursor? Choose **Add skills** and select the ones you already use in Claude Code or Codex. ASK reuses the local files without another download.

| Feature | Description |
| :--- | :--- |
| **📊 Visual Dashboard** | Overview of installed skills, repos, and system stats |
| **🔍 Skill Browser** | Search, filter, and install skills with rich metadata |
| **📦 Repository Manager** | Add and sync skill sources from GitHub |
| **🛡️ Safe by Default** | Loopback only, private per-launch login link, API token, same-origin and DNS-rebinding protection, strict CSP |

### Launch
```bash
# Web Server (any platform)
ask serve

# Desktop App (macOS): install via Homebrew Cask (see Quick Start below)
open -a "ASK Desktop"

# Desktop App (build from source — for contributors only)
make install-wails && make build-desktop && ./build/bin/ask-desktop
```

📖 [Explore the Web UI Documentation →](docs/web-ui.md)

## 🚀 Quick Start

### 1. Install

**Install script (macOS/Linux):**
```bash
curl -fsSL https://raw.githubusercontent.com/yeasy/ask/main/install.sh | sh
```

**Windows (PowerShell):**
```powershell
irm https://raw.githubusercontent.com/yeasy/ask/main/install.ps1 | iex
```

**Homebrew (macOS/Linux):**
```bash
brew install --cask yeasy/tap/ask          # CLI
brew install --cask yeasy/tap/ask-desktop  # Desktop App (macOS only)
```

The scripts verify the release checksum and need no `sudo` or administrator rights. Installs from the scripts, Homebrew and `go install` run without a security prompt. Only files downloaded in a browser trigger macOS Gatekeeper or Windows SmartScreen; see [Installation](docs/installation.md#security-prompts-on-downloaded-files).

**Go Install (Go 1.26+):**
```bash
go install github.com/yeasy/ask@latest
```

**Source Install:**
```bash
git clone https://github.com/yeasy/ask.git
cd ask
make build && mv ask /usr/local/bin/
make build-desktop  # Build Desktop App (requires Wails)
```

**Manual download:** archives, `.deb`/`.rpm` packages and the Desktop App are on the [Releases](https://github.com/yeasy/ask/releases) page, with `checksums.txt`.

### 2. Install and verify your first skill

From your project directory, run the two commands below. If you use Claude Code, add `--agent claude`.

```bash
ask install anthropics/pdf
ask list
```

`Shared` in the `AGENTS` column of the `pdf` row means that Codex, Cursor, GitHub Copilot, Gemini CLI and the other agents listed below the table can use it. Your first install creates `ask.yaml` and `ask.lock`. To choose several agents up front, run `ask init` before the first install. Prefer a browser? Run `ask serve` to find and install skills in the web UI.

### 3. Find more skills and check for updates

```bash
ask search mcp         # Rank matches by relevance
ask search mcp --local # Search only your local cache
ask outdated           # Check for updates and local changes
ask update --dry-run   # Preview changes
```

When names overlap, check the `SOURCE` column. If it shows a full `github.com/…` path, review it and paste it after `ask install`. If you use a bare name, check for a unique match in the local index. Scripts can use the optional `install_ref` field from `ask search mcp --json`. Words match in any order, and the first 20 results are shown; add `--limit 0` for all.

Without `--agent`, project installs also link skills for enabled and newly detected agents that do not read `.agents/skills`, skipping explicitly disabled targets. Projects created before ASK 1.15 keep `.agent/skills` until you run [`ask migrate`](docs/commands.md#ask-migrate). On another machine, run `ask install` to restore the versions in `ask.lock`. Run `ask update` to apply updates.

See the [pre-install checks](docs/commands.md#ask-skill-check) and [installation options](docs/commands.md#ask-skill-install) for version pins and batch installs. Run `ask` for a short list of actions for your project.

## 🛡️ Security

Skills are code and instructions that your agent will follow, so ASK treats them as untrusted until proven otherwise.

```bash
ask check ./my-skill                              # one skill
ask check .                                       # every skill in a project
ask check --remote anthropics/skills/skills/pdf   # a GitHub skill (only that directory is fetched)
ask check . --ci --format sarif -o ask.sarif      # CI gate + GitHub Code Scanning
ask audit                                         # everything installed for this project
```

- **69 rules** across secrets, dangerous execution, obfuscation, exfiltration, prompt injection (English and Chinese), hidden Unicode, network and file checks. Each has a [documented ID](docs/security-rules.md) with remediation.
- **Measured in public:** on [pinned public data](docs/detection.md) the scanner flags 32% of 7,505 malicious skill texts and 2% of 3,160 popular skills. It recognizes known techniques; a clean scan does not replace reading a skill.
- **Hard to bypass:** files are classified by content, text is normalized (Unicode look-alikes, line continuations, padding), NUL bytes, appended payloads and nested `.git` directories are caught, symlinks escaping the skill are flagged, and anything that cannot be scanned fully fails closed.
- **Reliable exit codes:** `0` clean, `1` findings at or above the threshold (CRITICAL; or `--severity` with `--ci`), `2` usage error, missing target or incomplete scan.
- **Honest suppressions:** only your own config (`--config` or `~/.ask/askcheck.yaml`) can suppress criticals; a repository's `.askcheck.yaml` can silence warnings at most, a skill's own config only INFO, and `--ci` ignores inline comments. Suppressed findings are always shown.
- **Trust gate:** installs, updates and restores score the exact files being installed; grade F is blocked unless you pass `--allow-untrusted`.

**GitHub Actions** — scan skills on every pull request and upload results to Code Scanning:

```yaml
jobs:
  skills:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      security-events: write
    steps:
      - uses: actions/checkout@v7
      - uses: yeasy/ask/.github/actions/ask-check@main
        with:
          path: .
          severity: warning   # fail on warnings and criticals
```

The action runs on Linux and macOS (x64/ARM64), verifies the downloaded release against `checksums.txt`, and exposes `findings-count`, `critical-count` and `report-path` outputs. See [its README](.github/actions/ask-check/README.md), which also shows how to add a badge with the latest scan result to your own skill repository.

## 📋 Commands

### Skill Management
| Command | Description |
| :--- | :--- |
| `ask skill search [keyword]` | Search the local index first and show matching sources (`--limit`, `--min-stars`) |
| `ask skill install <source>` | Install skill(s) (aliases: `add`, `i`); no arguments restores `ask.lock` |
| `ask use <skill> [task]` | Try a skill once without installing it (`--agent claude` starts the agent) |
| `ask skill list` | List installed skills with version, source and agents |
| `ask skill uninstall <name>` | Remove a skill completely (`--agent` to unlink from one agent only) |
| `ask skill update` | Update skills (`--latest` for newer tags, `--dry-run`) |
| `ask skill outdated` | Show CURRENT / WANTED / LATEST and locally modified skills |
| `ask skill info <name>` | (alias: `ask info`) Show skill metadata, provenance and integrity status |
| `ask skill check <target>` | Security scan + SKILL.md format validation (local path, project or `owner/repo[/path]`) |
| `ask skill score <path>` | Compute trust score for a skill |
| `ask skill test <path>` | Run validation checks on a skill |
| `ask skill prompt [paths]` | Generate XML for agent system prompts |
| `ask skill create <name>` | Create a new skill from template |
| `ask skill publish <path>` | Validate and prepare skill for publishing |

### Repository Management
| Command | Description |
| :--- | :--- |
| `ask repo list` | Show configured repositories |
| `ask repo add <owner/repo\|URL>` | Add a custom skill source (`--name`, `--private`, `--sync`) |
| `ask repo remove <name>` | Remove a repository |
| `ask repo sync` | Download/update the local search index (`~/.ask/repos`, `SKILL.md` files only) |

### System Commands
| Command | Description |
| :--- | :--- |
| `ask doctor --project` | Review agent instructions and project layout locally |
| `ask doctor` | Diagnose and report on ASK health (config, skills, cache, system) |
| `ask serve` | Start web UI for visual skill management |
| `ask gui` | Launch the native desktop UI (desktop builds only; use `ask serve` otherwise) |
| `ask audit` | Generate security audit report for installed skills |
| `ask lock-install` | Install and verify exact versions from `ask.lock` (like `npm ci`) |
| `ask init` | Optionally select agents and a starter pack |
| `ask benchmark` | Benchmark config loading, skill discovery and scanner throughput |
| `ask quickstart` | Install recommended skill packs |
| `ask service {start\|stop\|status\|restart}` | Run the web UI server in the background |
| `ask completion <shell>` | Generate shell completion script (bash/zsh/fish/powershell) |
| `ask version` | Show current version |

## 🌐 Skill Sources

ASK searches these sources by default. Use `ask skill info pdf` to inspect the recorded origin and compare local files with the lock before updating.

| Source | Description |
| :--- | :--- |
| **Featured** | Curated registry [yeasy/awesome-agent-skills](https://github.com/yeasy/awesome-agent-skills) |
| **Anthropic** | Official [anthropics/skills](https://github.com/anthropics/skills) |
| **Composio** | [ComposioHQ/awesome-claude-skills](https://github.com/ComposioHQ/awesome-claude-skills) collection |
| **OpenAI** | Official [openai/skills](https://github.com/openai/skills) |
| **Vercel** | [vercel-labs/agent-skills](https://github.com/vercel-labs/agent-skills) AI SDK skills |
| **OpenClaw** | [openclaw/openclaw](https://github.com/openclaw/openclaw/tree/main/skills) Built-in skills from OpenClaw |

### Optional Repositories

For specific needs, you can add these additional sources:

| Repository | Command to Add | Description |
| :--- | :--- | :--- |
| **Community** | `ask repo add yeasy/awesome-agent-skills` | Top-rated community skills (GitHub `agent-skill` topics) |
| **Scientific** | `ask repo add K-Dense-AI/claude-scientific-skills` | Data science & research skills |
| **MATLAB** | `ask repo add matlab/skills` | Official MATLAB integration |
| **Superpowers** | `ask repo add obra/superpowers` | Full dev workflow with sub-agents |
| **Planning** | `ask repo add OthmanAdi/planning-with-files` | File-based persistent planning |
| **UI/UX Pro** | `ask repo add nextlevelbuilder/ui-ux-pro-max-skill` | 57 UI styles, 95 color schemes |
| **NotebookLM** | `ask repo add PleasePrompto/notebooklm-skill` | Auto-upload to NotebookLM |
| **AI DrawIO** | `ask repo add GBSOSS/ai-drawio` | Flowchart & diagram generation |
| **PPT Skills** | `ask repo add op7418/NanoBanana-PPT-Skills` | Dynamic PPT generation |
| **Antigravity** | `ask repo add sickn33/antigravity-awesome-skills` | Collection of 600+ skills for Claude Code & Cursor |


## 🏗️ Architecture & Layout

For detailed architecture diagrams and installation layout, see [Architecture Guide](docs/architecture.md).

## 🐞 Debugging

To see detailed operational logs (scanning, updating, searching), use `--log-level debug`:

```bash
ask --log-level debug skill install anthropics/pdf
```

## ⌨️ Shell Completion

ASK supports intelligent tab completion for skill names, repository names, and agent flags.

**Setup (one-time):**
```bash
# Bash
ask completion bash > $(brew --prefix)/etc/bash_completion.d/ask

# Zsh
ask completion zsh > "${fpath[1]}/_ask"

# Fish
ask completion fish > ~/.config/fish/completions/ask.fish
```

**Features:**
- `ask skill install <TAB>` - Complete from cached skills
- `ask skill uninstall <TAB>` - Complete from installed skills  
- `ask repo sync <TAB>` - Complete from configured repositories
- `ask install --agent <TAB>` - Complete agent names (claude, cursor, codex, etc.)

## 📊 Security Audit Reports

<img src="reports/anthropics.png" width="300">
<img src="reports/openai.png" width="300">
<img src="reports/composio.png" width="300">
<img src="reports/vercel.png" width="300">
<img src="reports/superpowers.png" width="300">

Sample reports from scanning popular skill repositories with ASK 1.12 (`ask check <repo> --severity info --format html -o report.html`). Each report is a single self-contained HTML file with no external resources:

- [🛡️ Anthropic Skills](reports/anthropics.html) (`anthropics/skills`)
- [🛡️ OpenAI Skills](reports/openai.html) (`openai/skills`)
- [🛡️ Composio Awesome Claude Skills](reports/composio.html) (`ComposioHQ/awesome-claude-skills`)
- [🛡️ Vercel Agent Skills](reports/vercel.html) (`vercel-labs/agent-skills`)
- [🛡️ Superpowers](reports/superpowers.html) (`obra/superpowers`)

## 🆚 Comparison

ASK and [`skills`](https://github.com/vercel-labs/skills), the CLI from Vercel Labs behind skills.sh, both install Agent Skills into `.agents/skills`, lock commits and content hashes, and can run a skill without installing it. They differ here:

|  | ASK | `skills` 1.12.1 |
| :--- | :--- | :--- |
| **Runs on** | Single binary and git | Node.js 22.20+ and git |
| **Agents** | 19 | 78 |
| **Security check** | Scans the files being installed on your machine: any source, including private and local, also offline | Looks up skills.sh audit results, for public GitHub repositories |
| **Scan your own skills** | `ask check`, with SARIF, JSON, HTML and Markdown reports and a GitHub Action | Not documented |
| **Source allow-list** | ✅ `allowed_sources` | Not documented |
| **Graphical interface** | Web UI and desktop app | Not documented |
| **Telemetry** | None | Anonymous, can be turned off |
| **Finding skills** | Local index of the repositories you configure, plus registries | The skills.sh directory |
| **Skills shipped in npm packages** | ❌ | ✅ `skills sync` |

Checked against the `skills` documentation on 2026-12-21. Corrections are welcome.

## 🤝 Contributing
Contributions are welcome! See [CONTRIBUTING.md](CONTRIBUTING.md) for details.

## 📄 License
MIT License. See [LICENSE](LICENSE) for details.
