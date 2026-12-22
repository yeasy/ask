# Configuration

ASK uses two files per project: `ask.yaml` records what you asked for (sources and settings), and `ask.lock` records exactly what was installed (commits and content hashes). Commit both. A third, optional file, `.askcheck.yaml`, configures the security scanner.

| Scope | Config | Lock | Skills |
| :--- | :--- | :--- | :--- |
| Project | `./ask.yaml` | `./ask.lock` | `./.agents/skills/` (linked into agent directories) |
| Global (`--global`) | `~/.ask/config.yaml` | `~/.ask/ask.lock` | `~/.ask/skills/` |

---

## ask.yaml

The project configuration file, created by `ask init` (or automatically by the first command that needs it).

### Full Example

```yaml
version: "1.2"

# Agents to install for. "agent" is the project store that holds every skill.
tool_targets:
  - name: agent
    skills_dir: .agents/skills
    enabled: true
  - name: claude
    skills_dir: .claude/skills
    enabled: true

# Installed skills: the source each one was requested from
skills_info:
  - name: pdf
    description: Comprehensive PDF manipulation toolkit
    url: https://github.com/anthropics/skills.git
    path: skills/pdf
    ref: v1.0.0          # omitted = track the default branch
  - name: my-skill
    url: /home/me/skills/my-skill   # local directory

# Skill sources
repos:
  - name: featured
    type: registry
    url: yeasy/awesome-agent-skills/registry/index.json
  - name: anthropics
    type: dir
    url: anthropics/skills/skills
  - name: my-org/agent-skills          # repos added with `ask repo add` are named owner/repo
    type: dir
    url: my-org/agent-skills/skills
    private: true                      # authenticate from the first request
  - name: corp
    type: dir
    url: platform/skills
    base_url: https://ghe.example.com/api/v3   # GitHub Enterprise

# Default repositories removed with `ask repo remove` (not re-added on load)
disabled_default_repos:
  - composio

# Optional organization policy
enterprise:
  allowed_sources:
    - "anthropics/*"
    - "my-org/*"
  require_lock: true
  require_check: true
```

### Fields

| Field | Description |
| :--- | :--- |
| `version` | Configuration schema version |
| `skills_dir` | Central skills directory (default `.agents/skills`) |
| `tool_targets` | Agent directories that installed skills are linked into (`name`, `skills_dir`, `enabled`) |
| `skills_info` | Installed skills with `name`, `description`, `url` (canonical clone URL or local directory), `path` (directory inside the repository) and `ref` (requested tag, branch or commit) |
| `skills` | Plain list of installed skill names, kept for compatibility; names without a `skills_info` entry are restored by resolving them locally |
| `repos` | Skill sources (`name`, `type`, `url`, optional `private`, `base_url`); see [Skill Sources](skill-sources.md) |
| `disabled_default_repos` | Built-in default repositories you removed |
| `enterprise` | Organization policy, see [below](#enterprise-policy) |

The built-in default repositories are merged in on every load unless listed in `disabled_default_repos`.

**Tokens are never stored in `ask.yaml`.** Older releases wrote a `token:` field for private repositories. Such tokens are still used for the current run with a warning and are dropped the next time ASK saves the file; revoke them if the file was ever shared. Provide credentials through the [environment](#environment-variables) instead.

## Supported Agents

Skills are installed once into the project store, `.agents/skills`. Most agents read it directly, according to their documentation (checked December 2026; Kiro CLI needs 3.7.1 or later). For the others, ASK links each skill into the agent's own directory. Commands accept the key (or an alias such as `claude-code`, `github-copilot`, `gemini-cli`); output uses the display name.

| Key (`--agent`) | Display name | Reads `.agents/skills` | Own project directory | Global directory |
| :--- | :--- | :---: | :--- | :--- |
| `claude` | Claude Code | – | `.claude/skills` | `~/.claude/skills` |
| `cursor` | Cursor | Yes | `.cursor/skills` | `~/.cursor/skills` |
| `codex` | Codex | Yes | `.codex/skills` | `~/.codex/skills` |
| `opencode` | OpenCode | Yes | `.opencode/skills` | `~/.config/opencode/skills` |
| `antigravity` | Antigravity | Yes | `.agent/skills` | `~/.gemini/antigravity/skills` |
| `gemini` | Gemini CLI | Yes | `.gemini/skills` | `~/.gemini/skills` |
| `copilot` | GitHub Copilot | Yes | `.github/skills` | `~/.copilot/skills` |
| `windsurf` | Windsurf | Yes | `.windsurf/skills` | `~/.codeium/windsurf/skills` |
| `amp` | Amp | Yes | `.agents/skills` | `~/.config/agents/skills` |
| `goose` | Goose | Yes | `.goose/skills` | `~/.config/goose/skills` |
| `kilo` | Kilo Code | Yes | `.kilocode/skills` | `~/.kilocode/skills` |
| `kiro` | Kiro | Yes | `.kiro/skills` | `~/.kiro/skills` |
| `roo` | Roo Code | Yes | `.roo/skills` | `~/.roo/skills` |
| `trae` | Trae | – | `.trae/skills` | `~/.trae/skills` |
| `droid` | Factory Droid | Yes | `.factory/skills` | `~/.factory/skills` |
| `clawdbot` | Clawdbot | – | `skills` | `~/.clawdbot/skills` |
| `neovate` | Neovate | – | `.neovate/skills` | `~/.neovate/skills` |
| `codebuddy` | CodeBuddy | – | `.codebuddy/skills` | `~/.codebuddy/skills` |
| `openclaw` | OpenClaw | Yes | `.openclaw/skills` | `~/.openclaw/workspace/skills` |

Agents that read the store have no link of their own, so `ask uninstall <skill> --agent codex` is an error; uninstall the skill completely instead. Skills you place in an agent's own directory yourself keep working.

Projects created before ASK 1.15 keep their store in `.agent/skills`, where every agent except Antigravity needs a link. Run [`ask migrate`](commands.md#ask-migrate) to move them.

---

## ask.lock

The lock file makes installs reproducible and verifiable. **Do not edit it by hand**; ASK writes it under an inter-process lock.

### Format (version 2)

```yaml
version: 2
skills:
    - name: pdf
      source: git
      url: https://github.com/anthropics/skills.git
      path: skills/pdf
      ref: v1.0.0
      commit: 3f2a9c4e8b1d7a6f5e4c3b2a1908f7e6d5c4b3a2
      integrity: h1:yQ8fJ0b1mBf2b3Vv5m2a3J0eK9wXcB1y2Z3dE4fG5hI=
      installed_at: 2026-11-28T08:00:00Z
    - name: my-skill
      source: local
      url: /home/me/skills/my-skill
      integrity: h1:faVIjsIqRHO5GtP2VyF8FRcTW29Ggnaa/BoxHZmcjRQ=
      installed_at: 2026-11-28T08:05:00Z
```

### Fields

| Field | Description |
| :--- | :--- |
| `name` | Installed directory name |
| `source` | `git` or `local` (entries without it are git sources) |
| `url` | Canonical clone URL (`https://github.com/owner/repo.git`), or the absolute directory for local sources |
| `path` | Directory of the skill inside the repository (omitted for the repository root) |
| `ref` | Requested tag, branch or commit (omitted = default branch) |
| `commit` | Full commit SHA that was installed |
| `integrity` | Content hash of the installed files (`h1:` + base64 SHA-256, the same format as Go's `dirhash`); excludes `.git`, symlinks and a root `.env`. It is platform-independent: skills are checked out with LF line endings and without repository symlinks |
| `installed_at` | Installation timestamp (RFC 3339) |

### How it is used

- **Restore:** `ask install` (no arguments) and `ask lock-install` fetch each skill at its locked commit and verify the integrity hash. A mismatch is an error, and locally modified skills are kept (exit 1) unless `--force` is given.
- **No-op installs:** installing a skill again from the same source and version leaves the lock untouched.
- **Updates:** `ask skill outdated` compares the locked commit with the remote; `ask skill update` re-pins the entry.
- **Tamper detection:** `ask skill info` and `ask skill outdated` report installed files that no longer match the hash; `ask lock-install --force` restores them.

### Version 1 compatibility

Lock files written before v1.12.0 (`version: 1`, with `url`, `commit` and `version` only) still load. Their `version` is read as `ref`, and each entry is re-resolved locally and upgraded to the v2 format on the next `ask install` or `ask lock-install`; the file keeps `version: 1` until every entry is upgraded. A lock file from a newer ASK release is rejected with an upgrade hint, and a corrupt lock file is reported rather than silently replaced.

---

## Enterprise Policy

The `enterprise` section of `ask.yaml` lets an organization constrain installs.

| Key | Effect |
| :--- | :--- |
| `allowed_sources` | Glob patterns (case-insensitive) matched against `owner/repo[/path]` (or `host/owner/repo[/path]` for non-GitHub hosts). Sources that do not match, and local directories, are refused. `org/*` and `org/**` match everything under `org`. |
| `require_lock` | Restores (`ask install` without arguments, `ask lock-install`) require `ask.lock`, and every git entry must have a pinned `commit` and `integrity`. |
| `require_check` | `ask lock-install` runs a security check on every installed skill and fails on critical findings. |
| `private_registry` | GitHub Enterprise API base URL. When set in the global `~/.ask/config.yaml`, its host is trusted to receive Enterprise credentials. |

Independently of policy, every install is gated by the trust score: grade F (any CRITICAL finding) is always blocked unless `--allow-untrusted` is passed.

---

## .askcheck.yaml

Configures `ask check` and `ask audit`: suppressions and custom rules. Where the file lives decides how much it is trusted:

| Location | Trust | Allowed keys |
| :--- | :--- | :--- |
| `--config <file>`, else `~/.ask/askcheck.yaml` | Fully trusted | `ignore`, `ignore_paths`, `suppressions`, `allow_inline_ignore`, `allow_inline_critical`, `rules`; may suppress any finding (unknown keys are an error) |
| `.askcheck.yaml` in the project root or current directory | Project | Same keys, but suppressions apply to INFO and WARNING findings only (never CRITICAL or `CONFIG-*`/`SCAN-*`) and `allow_inline_*` is ignored; not used with `--config`, `--strict` or remote targets |
| Inside a skill (bundled by its author) | Untrusted | Up to 20 simple `rules`, and `ignore` for INFO rules only |

Custom rule IDs are reported with a `CUSTOM-` prefix and may not reuse a built-in rule ID.

```yaml
ignore: [NET-HTTP]
ignore_paths: ["tests/fixtures/**"]
suppressions:
  - rule: SECRET-GENERIC-TOKEN
    path: "examples/*.py"
    reason: documented dummy credentials
allow_inline_ignore: false     # honour ask:ignore comments with --ci (fully trusted only)
allow_inline_critical: false   # let ask:ignore comments silence CRITICAL (fully trusted only)
rules:
  - id: INTERNAL-HOST           # reported as CUSTOM-INTERNAL-HOST
    pattern: 'internal\.example\.corp'
    severity: warning
    description: Reference to an internal host
```

Suppressed findings are always reported separately. See [Security Rules](security-rules.md#suppressing-findings) for the full model and every rule ID.

---

## Environment Variables

| Variable | Description |
| :--- | :--- |
| `ASK_GITHUB_TOKEN` | GitHub token for ASK; takes priority over `GITHUB_TOKEN` and `GH_TOKEN` |
| `GITHUB_TOKEN` / `GH_TOKEN` | GitHub token (higher API rate limits, private repositories) |
| `GH_ENTERPRISE_TOKEN` / `GITHUB_ENTERPRISE_TOKEN` | Token for trusted GitHub Enterprise hosts |
| `ASK_GIT_HOSTS` | Additional trusted Enterprise/git hosts (`host[:port]`, comma- or space-separated) that may receive Enterprise credentials |
| `ASK_NO_GH_AUTH` | Set to any value to stop ASK from asking the GitHub CLI (`gh auth token`) for a token |

**Which host gets which token.** Credentials are resolved at runtime and only ever sent to hosts that are allowed to receive them:

- `github.com`, `api.github.com` and `raw.githubusercontent.com` receive `ASK_GITHUB_TOKEN`, then `GITHUB_TOKEN`, then `GH_TOKEN`, then `gh auth token --hostname github.com`.
- A **trusted** Enterprise host receives `GH_ENTERPRISE_TOKEN`, then `GITHUB_ENTERPRISE_TOKEN`, then `gh auth token --hostname <host>`. A host is trusted if it is the host of a `base_url` or `enterprise.private_registry` in your **global** `~/.ask/config.yaml`, is listed in `ASK_GIT_HOSTS`, or was typed on the command line for the current command (`ask repo add --base-url …`, `--token`).
- Every other host receives nothing. A project's `ask.yaml` (which may come from a cloned repository) cannot direct your tokens to a host of its choosing.

Tokens are passed to git only through environment-scoped HTTP headers; git never prompts for credentials, and tokens are redacted from error output.

```bash
export GITHUB_TOKEN=ghp_xxxxxxxxxxxx   # or: gh auth login
ask search browser
```

---

## Default Sources

ASK automatically includes these sources unless you remove them:

| Name | Type | URL |
| :--- | :--- | :--- |
| `featured` | registry | `yeasy/awesome-agent-skills/registry/index.json` |
| `anthropics` | dir | `anthropics/skills/skills` |
| `openai` | dir | `openai/skills/skills` |
| `composio` | dir | `ComposioHQ/awesome-claude-skills` |
| `vercel` | dir | `vercel-labs/agent-skills` |
| `openclaw` | dir | `openclaw/openclaw/skills` |

To add custom sources, see [Skill Sources](skill-sources.md).

---

## Files under ~/.ask

| Path | Purpose |
| :--- | :--- |
| `~/.ask/config.yaml`, `~/.ask/ask.lock`, `~/.ask/skills/` | Global scope |
| `~/.ask/repos/` | Search index: the `SKILL.md` files of each source (`ask repo sync`); per-repository locks in `~/.ask/repos/.locks/` |
| `~/.ask/use/` | Skills fetched by `ask use`, deleted after a week without use |
| `~/.ask/cache/` | GitHub API and search cache |
| `~/.ask/locks/` | Inter-process locks for `ask.yaml` / `ask.lock` updates and the background sync |
| `~/.ask/askcheck.yaml` | Personal trusted scanner configuration |
| `~/.ask/ask.pid`, `~/.ask/ask.log`, `~/.ask/ask.url` | Background service (`ask service`): PID, log, private login link |

---

## Best Practices

1. **Commit both files**: add `ask.yaml` and `ask.lock` to version control, and restore with `ask lock-install` in CI.
2. **Don't edit `ask.lock`**: let ASK manage it.
3. **Review updates**: run `ask skill outdated` before `ask skill update`.
4. **Pin versions**: use `source@tag` for critical skills; `ask skill update --latest` moves them deliberately.
5. **Keep tokens out of files**: use `GITHUB_TOKEN` or `gh auth login`.
