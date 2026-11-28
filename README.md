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

## 💡 Why ASK

You find a great skill on Claude, but you also use Cursor.
You set up rules in Cursor, but your teammate uses Copilot.
You want to audit third-party skills, but there's no standard tool.

**ASK solves this.** One install, every agent stays in sync — pinned to an exact commit, verified by content hash, and scanned before it ever reaches your agent.

```
$ ask install anthropics/pdf
Resolved anthropics/pdf → github.com/anthropics/skills/skills/pdf (via repo "anthropics")
Fetching github.com/anthropics/skills...
✓ Installed pdf (e4bb5d9, grade A) from github.com/anthropics/skills/skills/pdf

$ readlink .claude/skills/pdf
../../.agent/skills/pdf
```

## ✨ Key Features

| Feature | Description |
| :--- | :--- |
| **🤖 19 Agents, One CLI** | Install once, auto-sync to Claude, Cursor, Codex, Copilot, Windsurf, Gemini CLI, OpenClaw, and 12 more. No vendor lock-in. |
| **📦 Reproducible Installs** | `ask.lock` pins the exact commit and a content hash of every skill. `ask lock-install` restores and verifies them, like `npm ci`. Installs are atomic: a failure or Ctrl-C never leaves a half-installed skill. |
| **🛡️ Security Scanner** | [61 documented rules](docs/security-rules.md) for secrets, reverse shells, `curl \| sh`, exfiltration, prompt injection, hidden Unicode, disguised binaries and more. SARIF 2.1.0, JSON, HTML and Markdown reports; a reliable CI gate with clear exit codes. |
| **🚦 Trust Gate** | Every install is scored A–F on the exact files being installed. Any critical finding means grade F, and grade F is blocked. |
| **🔍 Curated Registry** | Search across the [official registry](https://github.com/yeasy/awesome-agent-skills), GitHub repos, and community sources. |
| **⚡ Blazing Fast** | Written in Go. One shallow, sparse fetch per repository, parallel update checks, and no runtime dependencies besides git. |
| **🔌 Offline & Enterprise** | Offline mode, private repos and GitHub Enterprise (tokens are never written to disk), source allow-lists, `require_lock`, and audit reports. |
| **🌎 Global & Local** | Project-specific skills (`.agent/skills`) or user-wide tools (`~/.ask/skills`). |
| **🖥️ Desktop & Web** | Beautiful UI via `ask serve` web server or native desktop app via [Wails](https://wails.io). |

## 🖥️ Web UI & Desktop App

<p align="center">
  <img src="docs/images/skills.png" alt="ASK Skills Manager" width="800"/>
</p>

ASK provides a beautiful web interface for skill discovery and management — available as a **web server** (`ask serve`) or a **native desktop app**.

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


### 2. Initialize
Enter your project directory and run:
```bash
ask init
```
This creates an `ask.yaml` configuration file.

### 3. Use

```bash
# Search for skills
ask search mcp

# Install a skill (`ask add` is an alias for `ask install`)
ask install anthropics/mcp-builder                    # skill in a configured repository
ask install mcp-builder                               # bare name: must match one skill in the local index
ask install op7418/Youtube-clipper-skill              # repository whose root is a skill
ask install anthropics/skills/skills/pdf@v1.0.0       # explicit path, pinned to a tag
ask install https://github.com/anthropics/skills/tree/main/skills/pdf

# Install for specific agents
ask install mcp-builder --agent claude,cursor

# Install skills from a specific repository (all of them when no names are given)
ask install --repo anthropics pdf docx

# Review a skill before installing it
ask check --remote anthropics/skills/skills/pdf
ask check ./my-skill -o report.html

# Restore exactly what ask.lock records (commits + content hashes)
ask install                  # or: ask lock-install

# Keep skills up to date
ask skill outdated
ask update

# Start Web UI
ask serve
```

## 🛡️ Security

Skills are code and instructions that your agent will follow, so ASK treats them as untrusted until proven otherwise.

```bash
ask check ./my-skill                              # one skill
ask check .                                       # every skill in a project
ask check --remote anthropics/skills/skills/pdf   # a GitHub skill (only that directory is fetched)
ask check . --ci --format sarif -o ask.sarif      # CI gate + GitHub Code Scanning
ask audit                                         # everything installed for this project
```

- **61 rules** across secrets, dangerous execution, obfuscation, exfiltration, prompt injection, hidden Unicode, network and file checks. Each has a [documented ID](docs/security-rules.md) with remediation.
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

The action runs on Linux and macOS (x64/ARM64), verifies the downloaded release against `checksums.txt`, and exposes `findings-count`, `critical-count` and `report-path` outputs. See [its README](.github/actions/ask-check/README.md).

## 📋 Commands

### Skill Management
| Command | Description |
| :--- | :--- |
| `ask skill search <keyword>` | Search across all sources |
| `ask skill install <source>` | Install skill(s) (aliases: `add`, `i`); no arguments restores `ask.lock` |
| `ask skill list` | List installed skills with version, source and agents |
| `ask skill uninstall <name>` | Remove a skill completely (`--agent` to unlink from one agent only) |
| `ask skill update` | Update skills (`--latest` for newer tags, `--dry-run`) |
| `ask skill outdated` | Show CURRENT / WANTED / LATEST and locally modified skills |
| `ask skill info <name>` | Show skill metadata, provenance and integrity status |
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
| `ask repo sync` | Download/update repos to local cache (`~/.ask/repos`) |

### System Commands
| Command | Description |
| :--- | :--- |
| `ask doctor` | Diagnose and report on ASK health (config, skills, cache, system) |
| `ask serve` | Start web UI for visual skill management |
| `ask gui` | Launch the native desktop UI (desktop builds only; use `ask serve` otherwise) |
| `ask audit` | Generate security audit report for installed skills |
| `ask lock-install` | Install and verify exact versions from `ask.lock` (like `npm ci`) |
| `ask init` | Initialize ASK project configuration |
| `ask benchmark` | Benchmark config loading, skill discovery and scanner throughput |
| `ask quickstart` | Install recommended skill packs |
| `ask service {start\|stop\|status\|restart}` | Run the web UI server in the background |
| `ask completion <shell>` | Generate shell completion script (bash/zsh/fish/powershell) |
| `ask version` | Show current version |

## 🌐 Skill Sources

ASK comes pre-configured with trusted sources:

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

|  | ASK | Claude Native | Cursor Rules |
| :--- | :---: | :---: | :---: |
| **Multi-agent support** | ✅ 19 agents | Claude only | Cursor only |
| **Version locking** | ✅ `ask.lock` | ❌ | ❌ |
| **Security scanning** | ✅ 61 rules + trust gate | ❌ | ❌ |
| **Offline mode** | ✅ | ❌ | ❌ |
| **Team sharing** | ✅ lock file | ❌ | ❌ |
| **Private repos / Enterprise** | ✅ | ❌ | ❌ |
| **CLI interface** | ✅ | ❌ | ❌ |
| **Curated registry** | ✅ | ❌ | ❌ |

## 🤝 Contributing
Contributions are welcome! See [CONTRIBUTING.md](CONTRIBUTING.md) for details.

## 📄 License
MIT License. See [LICENSE](LICENSE) for details.
