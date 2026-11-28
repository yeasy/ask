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

The server binds to `127.0.0.1:8125` before it announces anything, and reports a port conflict with a non-zero exit. It then prints a **private login link** and opens it in your browser (unless `--no-open`):

```
🌐 ASK Web UI is ready. Open this private link to sign in:

   http://127.0.0.1:8125/?token=…
```

Opening the link signs the browser in with a session cookie and removes the token from the address bar. Without it, the page only explains how to get the link, so other users of the machine cannot use the UI. The link is valid until the server stops; treat it like a password. For the background service, `ask service start` and `ask service status` print the link. Press Ctrl+C to shut the server down gracefully.

### Desktop App

Download a pre-built app from [Releases](https://github.com/yeasy/ask/releases) (or `brew install --cask yeasy/tap/ask-desktop` on macOS), or build it from source:

```bash
make install-wails   # Wails CLI at the version pinned in go.mod
make build-desktop   # Output in build/bin/
```

The desktop app opens the GUI when launched without a command (double-click, Dock or Start menu) and reopens the project root you used last. It talks to the server in-process, so it needs no login link. Desktop downloads come with `ask-desktop-checksums.txt` for verification.

## Features

### 1. Dashboard
- **Installed skills**, **configured repositories** and **synced repositories** at a glance.
- **Quick actions:** scan local skills and import them, browse skills, sync all repositories, manage agents.

### 2. Skills
- **Search** across the synced repository cache first and then the configured sources; sources that fail or time out are shown as warnings instead of failing the search.
- **Install** with one click, or by pasting an `https://` GitHub URL or `owner/repo[/path][@ref]`. Skills that are found only through SkillHub ask for your confirmation before they are installed.
- **Uninstall** with a confirmation dialog.
- **Details:** rendered `SKILL.md`, the skill's files, and which agents it is linked into; add an installed skill to another enabled agent without downloading it again. Symlinked skills (agent directories linked to the central store) are listed and readable.
- **Filter** installed skills by agent.

![Skills Grid](images/skills.png)

### 3. Repositories
- View configured repositories and their sync status.
- Add a repository by `owner/repo[/path]` or full GitHub URL, sync one or all, and remove repositories.

![Repositories](images/repos.png)

### 4. Agents
- Lists **every supported agent** (19) and lets you enable or disable each one for the project. Enabling an agent keeps the default `.agent/skills` target.

### 5. Settings

![Settings](images/settings.png)

- **Theme** (system, light, dark), **language** (English, 中文) and **auto-refresh interval**.
- **Project root:** the directory whose `ask.yaml` and agent folders the UI manages. Switching the root does not create an `ask.yaml` there; one is written only when you change something, and a `skills_dir` inside the project is stored as a relative path.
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
- `GET /api/skills/search` returns `{"results": [...], "source": "local" | "remote", "warnings": [...]}`; each result carries the exact `install` reference (`owner/repo/path`). Items of `GET /api/skills` carry an `install` reference too.
- `POST /api/skills/install` accepts a skill name, `owner/repo[/path][@ref]` or an `https://` URL; flags and local paths are rejected.
- `POST /api/skills/link` with `{"name": "…", "agent": "…"}` links an installed skill into another enabled agent without downloading it again. It answers `409` if something not created by ASK is already there and `404` with `"code": "not_installed"` if the skill is not installed.
- Uninstalling a skill that is not installed returns `404`.
