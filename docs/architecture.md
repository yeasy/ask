# ASK Architecture

This document describes the technical architecture of ASK (Agent Skills Kit), the package manager for AI agent skills.

## System Overview

ASK is a single Go binary that resolves skills from Git repositories and registries, verifies them, installs them atomically into a project (or `~/.ask`) and links them into every agent's skills directory. A web UI and a desktop app drive the same CLI.

```mermaid
graph LR
    subgraph "User Interface"
        direction TB
        CLI[Terminal / CLI]
        GUI[Web UI / Desktop]
    end

    subgraph "ASK Core"
        direction TB
        Res[Source Resolver]
        Inst[Install Pipeline]
        Sec[Scanner & Trust Score]
        Config[ask.yaml]
        Lock[ask.lock v2]
    end

    subgraph "Sources"
        GitHub[GitHub / Git hosts]
        Registry[Registries & SkillHub]
    end

    subgraph "Agent Environment"
        direction TB
        Project[.agents/skills/]
        Global[~/.ask/skills/]
        Agents{19 Agents}
    end

    CLI --> Res
    GUI -->|subprocess| CLI
    Res <-->|index, trees API| GitHub
    Res <-->|JSON API| Registry
    Res --> Inst
    Inst -->|exact commit| GitHub
    Inst -->|gate| Sec
    Inst <-->|read/write| Config
    Inst <-->|pin & verify| Lock
    Inst -->|atomic rename| Project
    Inst -->|atomic rename| Global
    Project -.->|symlinks| Agents
    Global -.->|symlinks| Agents

    style Inst fill:#4a9eff,color:white
    style Sec fill:#ff6b6b,color:white
    style Agents fill:#90ee90,color:black
```

## Core Components

### 1. CLI Layer (`cmd/`)

Commands are built with [Cobra](https://github.com/spf13/cobra). Each file holds one command; `ask install`, `list`, `search`, `info`, `uninstall`, `update`, `check` and `sync` are root-level shortcuts of `ask skill …` / `ask repo sync`.

```
cmd/
├── root.go              # Root command, global flags (--global, --offline, --log-level), help
├── skill.go, repo.go    # Parent commands
├── install.go           # Install / restore (uses internal/installer)
├── lock_install.go      # Lock-faithful restore (npm ci-style)
├── update.go, outdated.go
├── uninstall.go, list.go, info.go, search.go, sync.go
├── check.go             # Security scan, reports, exit codes
├── audit.go             # Audit of installed skills
├── score.go             # Trust score
├── create.go, test.go, prompt.go, publish.go
├── init.go, quickstart.go, doctor.go, benchmark.go
├── serve.go, service*.go, gui*.go   # Web server, background service, desktop
├── completion.go, version.go
└── utils.go             # Signal handling (exit 130), prompts, trust-gate flags
```

### 2. Internal Packages (`internal/`)

| Package | Responsibility |
| :--- | :--- |
| `repository` | The **source resolver**: turns any input into a canonical `Source`; repository listing and registry/SkillHub fetching |
| `installer` | The **install pipeline**: lock comparison, fetch planning, verification, staging, atomic swap, linking, recording; update checks |
| `git` | One hardened git runner: exact-commit sparse fetches, `ls-remote`, path containment, credential injection |
| `github` | Source spec parsing, GitHub API client (trees, repo info, rate limits), runtime token resolution |
| `config` | `ask.yaml`, `ask.lock` (v1 and v2), agent definitions, enterprise policy, `~/.ask/locks` |
| `filesystem` | Content hashing (`h1:`), inter-process file locks, atomic directory swaps, safe copy (never `.git`) |
| `skill` | SKILL.md parsing and validation, the scanner and its rules, suppressions, trust score, JSON/SARIF/HTML/Markdown reports |
| `cache` | API response cache with per-entry TTLs; repository clone cache and index (`~/.ask/repos`) |
| `skillhub` | SkillHub search and lookup client |
| `server` | HTTP server for the web UI and desktop app |
| `service` | Background service PID management and process verification |
| `app` | Wails desktop application glue (desktop builds only) |
| `ui` | Progress bars, logging, and `Sanitize` for printing untrusted text |

## Source Resolution

Every way of naming a skill goes through `repository.Resolver.Resolve`, which produces a `Source`: kind (`git` or `local`), canonical clone URL, host/owner/repo, path inside the repository, ref, and whether the name was resolved remotely.

```mermaid
graph TD
    In[Input] --> L{Local path?}
    L -->|./, ../, ~/, /| Local[Local directory<br/>must contain SKILL.md]
    L -->|no| U{URL?}
    U -->|https://, git@, github.com/| Spec[Parse URL<br/>tree/blob ref and path]
    U -->|no| S{Contains '/'?}
    S -->|yes| C{Configured repo name?}
    C -->|exact, longest match| Repo[Locate skill via index or trees API]
    C -->|no| GH[owner/repo/path@ref]
    S -->|no| B{Exactly one match<br/>in local index?}
    B -->|yes| Repo
    B -->|several| Amb[Error: list candidates]
    B -->|none| Reg{Listed in a<br/>configured registry?}
    Reg -->|yes| GH
    Reg -->|no| Hub[SkillHub lookup<br/>Remote = needs confirmation]
```

It replaces several ad-hoc URL builders from earlier releases, which could record uncloneable or attacker-registrable URLs. A configured repository is expanded as a whole only on an exact name or URL match. Stale cached repositories (older than 24 hours) are refreshed through the shared cache clone before they are used.

## Install Pipeline

```mermaid
sequenceDiagram
    participant U as User
    participant R as Resolver
    participant P as Installer
    participant G as Git
    participant S as Scanner
    participant FS as File System
    participant L as ask.yaml / ask.lock

    U->>R: ask install anthropics/pdf
    R-->>P: Source{url, path, ref}
    P->>L: Compare with lock (no-op / conflict / pin)
    P->>P: Enterprise policy, SkillHub confirmation
    P->>G: Fetch once per (repo, ref): shallow, sparse, exact commit
    G-->>P: Checkout at commit
    P->>P: Verify path containment, SKILL.md, integrity vs lock
    P->>FS: Copy into staging dir (.ask-staging, no .git)
    P->>S: Trust score of the staged files
    S-->>P: Grade (F always blocks)
    P->>FS: Atomic rename into .agents/skills/<name>
    P->>FS: Link into agent directories
    P->>L: Record source and pin commit + h1 hash (under ~/.ask/locks)
    P-->>U: Installed (exit 0) / failed (exit 1) / interrupted (exit 130)
```

Key properties:

- **Reproducible.** `ask.lock` v2 pins the clone URL, path, ref, full commit and an `h1:` content hash. Restores (`ask install` with no arguments, `ask lock-install`) fetch the locked commit and verify the hash; names are never re-resolved remotely.
- **Exact.** A missing ref is an error, never a fallback to `HEAD`. Fetches are grouped so each repository/ref is fetched once, even for many skills.
- **Atomic.** Files are staged in a hidden `.ask-staging` folder inside the skills directory (same filesystem) and renamed into place; the previous version is moved aside and restored if anything fails. Failures and Ctrl-C leave no partial directories; stale staging folders are cleaned up later.
- **Idempotent.** Same source and version is a no-op that leaves `ask.lock` untouched; a different source or version under an existing name needs `--force`.
- **Serialized.** `ask.yaml`/`ask.lock` updates take an inter-process lock under `~/.ask/locks` (flock on Unix, exclusive lock files elsewhere). Repository cache clones have per-repository locks.

`ask update` and `ask outdated` read `ask.lock`, query remotes in parallel with `git ls-remote` (no clone, no git inside installed skills) and install updates through the same pipeline.

### Git hardening

All git commands go through one runner: no terminal prompts (`GIT_TERMINAL_PROMPT=0`, `GCM_INTERACTIVE=never`, no askpass, SSH batch mode), repository hooks and fsmonitor disabled, no CRLF conversion, stderr captured into actionable errors. Tokens are passed only via an environment-scoped `http.<host>.extraHeader` (`GIT_CONFIG_COUNT`) and redacted from output. `git@` and `ssh://` inputs are normalized to `https://` clone URLs; `file://` remotes are accepted only in tests. Checkouts use `core.eol=lf` and `core.symlinks=false` without global attributes, so content hashes are identical on every platform. ASK requires git 2.25+ to install (2.31+ for private repositories; sparse checkout needs 2.35+, older versions check out the whole commit).

### Credentials

Tokens are resolved at runtime and never written to disk. One rule decides which host may receive which credential: GitHub tokens (`ASK_GITHUB_TOKEN`, `GITHUB_TOKEN`, `GH_TOKEN`, `gh auth token`) go only to `github.com`, `api.github.com` and `raw.githubusercontent.com`; Enterprise tokens (`GH_ENTERPRISE_TOKEN`, `GITHUB_ENTERPRISE_TOKEN`, `gh auth token --hostname`) go only to hosts trusted explicitly through the global `~/.ask/config.yaml`, `ASK_GIT_HOSTS` or the current command line; every other host gets nothing. Host matching is exact (port included), so look-alike hosts receive nothing. Tokens in old `ask.yaml` files are honoured for the current run and dropped on the next save.

## Security Scanner and Trust Score

```mermaid
graph LR
    D[Skill dir] --> W[Walk: skip only root .git<br/>nested .git flagged]
    W --> T{Entry type}
    T -->|symlink| SL[FILE-SYMLINK*]
    T -->|FIFO/device| SP[FILE-SPECIAL, never opened]
    T -->|regular| K[Sniff content]
    K -->|text / UTF-16 / NUL tricks| N[Normalize:<br/>NFKC, homoglyphs, continuations]
    N --> R[Line rules + multi-line<br/>state machines]
    K -->|executable / binary| EX[FILE-EXECUTABLE-BINARY<br/>printable strings scanned]
    K -->|image / archive| AR[Printable strings +<br/>appended data scanned]
    R --> SUP[Suppressions:<br/>trusted, project, bundled INFO, inline]
    SUP --> RES[CheckResult: findings + suppressed]
    RES --> REP[console / JSON / SARIF / HTML / Markdown]
    RES --> SC[Trust score]
```

- One scanner backs `ask check`, `ask audit`, `ask skill score` and the install gate. Every rule has an ID, severity, category, description and remediation; see [Security Rules](security-rules.md).
- Bypass resistance: content-based classification (NUL bytes cannot disguise text; binaries and media get printable-string scanning; data appended to images and archives is scanned), only the root `.git` skipped, text normalization (line continuations, `$IFS`, quoting, NFKC, homoglyphs), long lines matched on a compacted copy, and per-file state machines for download-then-execute, multi-line reverse shells and environment exfiltration. `dataflow.go` follows values through assignments in Python and JavaScript to recognize downloaded code that is executed and credentials that are sent away. Rules for instructions in prose (`rules_prose.go`) match a normalized view of the text. [Detection Quality](detection.md) has the measured results.
- Fail closed: unreadable content, the 64 MiB / 50,000-file budget and the per-skill deadline (`--timeout`, 60s by default, 30s in the install gate) produce CRITICAL `SCAN-*` findings and exit code 2.
- Trust model for configuration: `--config` and `~/.ask/askcheck.yaml` are fully trusted; a project-root or working-directory `.askcheck.yaml` may suppress INFO/WARNING only and is ignored with `--strict` and for remote targets; a `.askcheck.yaml` inside the skill may add up to 20 simple rules and silence INFO only. `CONFIG-*`/`SCAN-*` findings can only be suppressed by a fully trusted config, custom rule IDs are namespaced `CUSTOM-*`, and inline comments are honoured only for local, non-CI scans (unless `allow_inline_ignore`). Suppressed findings are always reported. The trust score ignores all suppressions.
- Trust score = weighted mean of Security (45%), Transparency (20%), Quality (20%) and Publisher (15%, skipped when unknown). Any CRITICAL finding or a failed scan forces grade F and caps the score at 59; a WARNING caps the grade at B, or at C for prompt injection and exfiltration. Grade F always blocks installation unless `--allow-untrusted`.
- Secrets are redacted at the source, and every report renderer redacts again.

## Web UI Server

`ask serve` (and the desktop app) embed the web UI. The browser never runs CLI logic itself: API handlers invoke the `ask` binary as a subprocess in the project root, so the web UI inherits the resolver, trust gate and lock handling.

```mermaid
graph LR
    L[Login link ?token=] -->|session cookie| B[Browser page<br/>served by this process]
    B -->|X-Ask-Token + same Origin| M[Middleware]
    M --> H[Host check<br/>loopback only]
    H --> O[Origin allowlist]
    O --> T[API token<br/>constant-time]
    T --> API[/api/* handlers/]
    API -->|subprocess, 5 min timeout| CLI[ask CLI]
```

| Layer | Purpose |
| :--- | :--- |
| Loopback bind | Listens on `127.0.0.1` only; binds before announcing the URL |
| Login link | `/?token=<launch token>` sets an `HttpOnly`, `SameSite=Strict` session cookie; `index.html` (which carries the API token) is served only with that cookie |
| Host check | Rejects non-loopback `Host` headers (DNS rebinding) |
| Origin allowlist | Exact origins of this server (or the Wails webview); anything else is rejected |
| API token | 32 random bytes per launch, embedded in `index.html`, required in `X-Ask-Token` on every `/api/` call |
| Security headers | Strict CSP (`'self'` only, no inline script), `frame-ancestors 'none'`, `nosniff`, COOP/CORP same-origin |
| Handlers | JSON-only bodies up to 1 MiB, symlink-aware path containment, sanitized and redacted error `detail` |

The project root is server state (no process-wide `chdir`); changing it in the UI does not create `ask.yaml`. `GET /healthz` reports `status`, `version` and `pid`, which `ask service start` uses to confirm that the process it launched is the one serving the port; `ask service stop/status` verify that the PID still belongs to an ASK service before signaling it.

## Skill Sources

```mermaid
graph TB
    Sources[Skill Sources]
    Sources --> Registry[registry: JSON index]
    Sources --> Dir[dir: path in a Git repo]
    Sources --> Topic[topic: GitHub search]
    Sources --> Hub[skillhub: SkillHub API]

    Registry --> R1[featured]
    Dir --> D1[anthropics]
    Dir --> D2[openai]
    Dir --> D3[composio]
    Dir --> D4[vercel]
    Dir --> D5[openclaw]

    style Registry fill:#ffd93d
    style Dir fill:#90ee90
```

`dir` repositories are cloned once into `~/.ask/repos` (clone into a temp dir, rename into place, per-repository lock, re-clone on corruption) and indexed for offline search and name resolution. Remote listings use a single Git Trees API call plus parallel raw `SKILL.md` fetches; API responses, including negative ones, are cached with explicit TTLs. Registry indexes are fetched from `main` or `master`.

## File Structure

### Project Layout

```
my-agent-project/
├── ask.yaml              # What you asked for (sources)
├── ask.lock              # What was installed (commits + hashes)
├── .askcheck.yaml        # Optional trusted scanner config
├── .agents/
│   └── skills/           # Central copy of installed skills
│       ├── pdf/
│       └── mcp-builder/
└── .claude/skills/pdf -> ../../.agents/skills/pdf   # only for agents that do not read .agents/skills
```

Projects created before ASK 1.15 use `.agent/skills` as the store, recorded as the `agent` target in `ask.yaml`, and link every agent. `ask migrate` moves them.

Where symlinks are not supported, skills are copied into agent directories instead.

### User Directory

```
~/.ask/
├── config.yaml, ask.lock, skills/   # Global scope (--global)
├── repos/                           # Repository cache + index (.locks/ inside)
├── use/                             # Skills fetched by ask use, deleted after a week without use
├── cache/                           # GitHub API / search cache
├── locks/                           # Inter-process locks
├── askcheck.yaml                    # Personal trusted scanner config (optional)
└── ask.pid, ask.log                 # Background service
```

## Build, Test and Release

- **Toolchain:** `go.mod` declares `go 1.26.0` and pins `toolchain go1.27.5`; CI reads the Go version from `go.mod`.
- **Make targets:** `build` (`-trimpath -ldflags "-s -w"`), `test` and `coverage` (with `-race`), `lint` (golangci-lint, pinned), `vuln` (govulncheck), `sec` (gosec with audited exclusions), `check-js` (`node --check` on the web UI), `tidy-check`, and `ci`, which runs everything CI enforces.
- **CI (`ci.yml`):** tests with `-race` on Ubuntu, macOS and Windows; lint (`go mod tidy -diff`, golangci-lint); web UI JavaScript check. `security.yml` runs `make vuln` and `make sec` on push, pull requests and weekly. All third-party actions are pinned by commit SHA.
- **Release (`release.yml`):** a verify job checks that the tag matches `ask version` and runs the tests before GoReleaser (pinned) publishes binaries, `.deb`/`.rpm` packages, checksums and the Homebrew cask. Desktop apps are built for Linux, Windows and macOS (universal) before anything is published and attached with their own `ask-desktop-checksums.txt`. Workflow permissions default to none and each job requests only what it needs.
- **GitHub Action:** `.github/actions/ask-check` downloads a release for the runner (Linux/macOS, x64/ARM64), verifies it against `checksums.txt`, runs `ask check --ci`, derives its outputs from the unsuppressed results of a SARIF report and can upload to Code Scanning.

## Technical Decisions

### Why Go?

1. **Single binary**: easy distribution, no runtime dependencies besides git
2. **Fast**: compiled, with goroutines for parallel fetches, searches and update checks
3. **Cross-platform**: macOS, Linux and Windows from one code base
4. **Standard library first**: hashing, locking and HTTP security without extra dependencies

### Why Git (and GitHub)?

1. **Ubiquitous**: most skills already live in Git repositories
2. **Exact versions**: commits are immutable identifiers that can be pinned and verified
3. **Efficient**: shallow, sparse, blob-less fetches download only the skill directory

### Why SKILL.md?

1. **Human-readable**: easy to review before installing
2. **Standard**: follows the Agent Skills specification
3. **Structured**: YAML frontmatter for metadata, Markdown for instructions

---

For more details, see:
- [Configuration Guide](configuration.md)
- [Security Rules](security-rules.md)
- [SKILL.md Format](skill-format.md)
- [Development Guide](../CONTRIBUTING.md)
