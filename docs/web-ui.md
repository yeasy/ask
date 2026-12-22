# ASK Web UI & Desktop App

The ASK Web UI is a visual interface for discovering, installing and managing agent skills and repositories. It runs as a local **web server** (`ask serve`) or as a **native desktop application** built with [Wails](https://wails.io). Both use the same CLI underneath, so every install goes through the same resolver, trust gate and `ask.lock`.

![Skills Manager](images/skills.png)

## Getting Started

### Web Server

```bash
ask serve                 # Manage the project in the current directory
ask serve ./my-project    # Manage another project
ask serve --port 3000     # Custom port (default 8125)
ask service start         # Run it in the background (see `ask service`)
```

The server binds to `127.0.0.1:8125` before it announces anything, and reports a port conflict with a non-zero exit. It then prints a banner with the project and a **private sign-in link**, and opens the link in your browser (unless `--no-open`) through a short-lived private redirect file (mode 0600, deleted after 30 seconds), so the token never appears on a process command line:

```
  ASK Web UI v1.16.0
  ──────────────────

  Project   /home/me/my-project
  Sign in   http://127.0.0.1:8125/?token=…

  The sign-in link is private and works until the server stops; don't share it.

  Press Ctrl+C to stop.
```

Opening the link signs the browser in with a session cookie and removes the token from the address bar. Without it, the page only explains how to get the link, so other users of the machine cannot use the UI. The link is valid until the server stops; treat it like a password. For the background service, `ask service start` and `ask service status` print the link (it is kept only in `~/.ask/ask.url`, never in the service log). Press Ctrl+C to shut the server down gracefully.

### Desktop App

Download a pre-built app from [Releases](https://github.com/yeasy/ask/releases) (or `brew install --cask yeasy/tap/ask-desktop` on macOS), or build it from source:

```bash
make install-wails   # Wails CLI at the version pinned in go.mod
make build-desktop   # Output in build/bin/
```

The desktop app opens the GUI when launched without a command (double-click, Dock or Start menu) and reopens the project root you used last. It talks to the server in-process, so it needs no login link. Desktop downloads come with `ask-desktop-checksums.txt` for verification.

## Features

### 1. Dashboard
- Search for a skill or choose **Install Skill** to paste a URL directly. On a new project, choose an example to review its source, project and target agent before installing.
- Moving from one agent to another? **Cursor 0/6** means none of the six skills in the shared project store have a matching name in Cursor’s folder. Choose **Add skills**, select the ones you need and confirm. ASK links the local copies and leaves existing files in place. A conflict is shown next to that skill and does not block the others.
- **Installed skills**, **configured repositories** and **synced repositories** at a glance.
- **Quick actions:** scan local skills and import them, browse skills, sync all repositories, manage agents.
- **Scan → Import** installs a local skill folder through the real installer, exactly like `ask install ./folder`: the trust check runs (grade F is blocked and the blocking findings are shown), the skill is recorded in `ask.lock` with `source: local`, and ASK links it to enabled and automatically detected agents, skipping explicitly disabled targets. An already installed skill or a name clash is reported instead of overwriting anything.

![Dashboard](images/dashboard.png)

**Review project** checks agent instructions against local files. Inspect stale paths and scripts by line, or find separate frontend and backend tests. Choose a guide tab and review the proposed text before choosing **Copy**, **Create** or **Append to**. Existing text stays intact, so correct stale instructions separately. Changes to the project or guide can require a fresh preview. ASK never moves project directories or executes project scripts during review.

![Project structure and agent instructions](images/project-guide.png)

### 2. Skills
- **Search** across the synced repository cache first and then the configured sources; sources that fail or time out are shown as warnings instead of failing the search.
- **Install** from a search result or by pasting an `https://` GitHub URL or `owner/repo[/path][@ref]`. Skills that are found only through SkillHub ask for your confirmation before they are installed.
- Exact names appear first. Results load in groups of 30. Choose **Details** to inspect an installed skill. **Name in use** opens the local skill when another source offers the same name.
- The installation notification shows the resolved name, agent directories and trust grade when available. Open **Details** from it to read the instructions.
- **Uninstall** with a confirmation dialog; like `ask uninstall`, it removes the skill completely (store copy, agent links and manifest entries).
- **Details:** rendered `SKILL.md`, the skill's files, and which agents it is linked into; add an installed skill to another enabled agent without downloading it again. Symlinked skills (agent directories linked to the central store) are listed and readable.
- **Filter** installed skills by agent.

The source panel links to the exact GitHub revision when known. If files differ from `ask.lock`, save your edits before updating. Without a usable hash the comparison is marked unavailable.

![Skill details](images/skill-detail.png)

### 3. Repositories
- View configured repositories with their **Source** (`owner/repo` and path), a readable **type** (Folder, Registry, Search, SkillHub) and when they were **last synced** (registries and searches are queried live, so they show "—").
- Add a repository by `owner/repo[/path]` or full GitHub URL, sync one or all, and remove repositories with the icon actions on each row.

![Repositories](images/repos.png)

### 4. Agents
- Lists **every supported agent** (19) by its product name (Claude Code, GitHub Copilot, Gemini CLI, …) and lets you enable or disable each one for the project. There is one entry per folder: the shared store is shown as **Project store** (`.agents/skills`) and listed first. Agents that read it directly, such as Codex and Cursor, are marked **Reads the project store directly** and need no switch; enabled agents come next. Each group is sorted by name. Enabling an agent keeps the store target.

![Agents](images/agents.png)

### 5. Settings

![Settings](images/settings.png)

- **Theme** (system, light, dark), **language** (English, 中文) and **auto-refresh interval**.
- **Project root:** the directory whose `ask.yaml` and agent folders the UI manages; paths under your home directory are shown as `~/…`, and `~` is accepted when you edit it. Switching the root does not create an `ask.yaml` there; one is written only when you change something, and a `skills_dir` inside the project is stored as a relative path.
- **Clear cache:** clears cached GitHub API and search results and the repository index. Cloned repositories are kept; use **Sync** to refresh them.

Keyboard support: `/` focuses search, `Escape` closes dialogs, and dialogs trap focus.

## Security Model

The server only listens on the loopback interface. Only the browser that opened the login link gets the UI, and every API call must prove it comes from the page this process served:

| Protection | Details |
| :--- | :--- |
| Per-launch login link | `ask serve` prints `http://127.0.0.1:<port>/?token=…` with a random launch token. A valid token sets an `HttpOnly`, `SameSite=Strict` session cookie (named per port) and redirects to `/`, so the token does not linger in history or `Referer` headers. `index.html` is served only to browsers holding that cookie. |
| Per-launch API token | A separate 32-byte random token embedded in `index.html`. Every `/api/` request must send it in the `X-Ask-Token` header (compared in constant time). Other local web pages cannot read the page, so they cannot learn the token. |
| Same-origin enforcement | Requests carrying an `Origin` other than the server's own `http://127.0.0.1:<port>`, `http://localhost:<port>` or `http://[::1]:<port>` (or the Wails origins in the desktop app) are rejected. |
| DNS-rebinding protection | Requests whose `Host` header is not a loopback name or address are rejected. |
| Strict Content Security Policy | Scripts, styles and connections from `'self'` only; no inline scripts; `object-src 'none'`, `base-uri 'none'`, `frame-ancestors 'none'`. Images may also come from GitHub avatars. |
| Safe rendering | The UI builds the DOM with `textContent` (no `innerHTML`); `SKILL.md` is rendered by a DOM-only Markdown renderer that allows only `http(s)` links. |
| Contained file access | File reads resolve symlinks and must stay inside the skill directory. |
| Bounded work | Request bodies are limited to 1 MiB and must be JSON; CLI subprocesses run in the project root and are stopped after 5 minutes. |

`GET /healthz` (no token required) returns `{"status": "ok", "service": "ask", "version": "…", "pid": …}`; `ask service start` uses it to confirm that the process it launched is the one answering.

### API conventions

- Errors are JSON: `{"error": "…", "detail": "…"}`. `detail` is a sanitized, secret-redacted summary of the CLI output.
- Installing a SkillHub-resolved name returns `409` with `"code": "confirmation_required"`; the UI asks you and retries with confirmation.
- `GET /api/project/guide` previews changes. Optionally add `?target=CLAUDE.md` to select an existing guide. POST the preview’s `{"revision":"…"}` to the same URL to apply server-generated text. A stale preview returns `409`.
- `GET /api/skills/search` returns `{"results": [...], "source": "local" | "remote", "warnings": [...]}`; installable results carry an exact `install` reference. If empty, sync the source first. Items of `GET /api/skills` carry an `install` reference too.
- `POST /api/skills/install` accepts a skill name, `owner/repo[/path][@ref]` or an `https://` URL; flags and local paths are rejected. A single successful installation also reports `name`, `outcome` and, if known, `grade`, plus up to three security `warnings` (`more_warnings` counts the rest).
- `POST /api/skills/link` with `{"name": "…", "agent": "…"}` links an installed skill into another enabled agent without downloading it again. It answers `409` if something not created by ASK is already there and `404` with `"code": "not_installed"` if the skill is not installed. The optional `project_root` and `skills_dir` must still match the reviewed destination or the request returns `409`.
- Uninstalling a skill that is not installed returns `404`.
- `POST /api/skills/import` installs a scanned local folder through the installer and reports `warnings` like the install endpoint. Failures carry a `code`: `already_installed` or `conflict` (`409`), `trust_blocked` (`422`, with `grade`, `score` and up to three `blockers`), `not_a_skill` or `invalid_name` (`422`), `policy_blocked` (`403`).
- `GET /api/config` includes `display_names` (agent key → product name), `store_target`, `project_root` with its `~`-abbreviated `project_root_display` and, per tool target, `display_name` and `shared_with` (for example the store target is shared with `antigravity`). Repositories from `GET /api/repos` include `last_synced`.
