# Command Reference

Complete reference for all ASK commands. Run `ask <command> --help` for the authoritative flag list of your installed version.

**Shortcuts.** `ask install` (aliases `ask add`, `ask i`), `ask list`, `ask search`, `ask info`, `ask uninstall`, `ask update`, `ask outdated` and `ask check` are shortcuts for the matching `ask skill …` command; `ask sync` is a shortcut for `ask repo sync`. `ask skills` is an alias for `ask skill`.

In your project, run `ask install anthropics/pdf`, then `ask list`. `Shared` in the `AGENTS` column beside `pdf` means that Codex, Cursor and the other agents that read `.agents/skills` can use it. For Claude Code, add `--agent claude`. The first install initializes the project automatically. For a graphical interface, run `ask serve`. Running `ask` shows common actions, including restore and update checks when you have locked skills. Use `ask --help` for the full command list.

---

## ask init

Optional before the first install. Choose one or more agents and optionally install a starter pack.

```bash
ask init        # Interactive setup
ask init --yes  # Non-interactive with defaults
```

**Flags:**
- `--yes, -y`: Non-interactive mode with defaults

**What it does:**
- Walks you through selecting your AI agents; agent directories already present in the project are detected and pre-selected
- Creates `ask.yaml` and the `.agents/skills/` directory in the current directory (does nothing if `ask.yaml` already exists)
- Optionally installs a starter pack (`essentials` or `developer`, see [`ask quickstart`](#ask-quickstart)); exits non-zero if any skill of the pack fails to install

If you deselect a detected agent, ASK records it as disabled in `ask.yaml`. Selecting an agent works even before its directory exists. With `--yes`, ASK skips the prompts and uses automatic detection.

---

## ask migrate

Projects created before ASK 1.15 store skills in `.agent/skills` and need a link for almost every agent. This command moves them to `.agents/skills`, which most agents read directly.

```bash
ask migrate --dry-run   # Show what would change
ask migrate
```

- Moves only skills recorded in `ask.yaml` or `ask.lock`; anything else stays where it is and is listed
- Removes links that are no longer needed, updates the rest (such as Claude Code's), and records the new store in `ask.yaml`
- Changes nothing if a file is in the way, and restores the previous state if a step fails

Older ASK versions do not know the new store, so everyone working on the project should upgrade first. Without migrating, existing projects keep working as before.

---

## Skill Management Commands

```mermaid
stateDiagram-v2
    [*] --> Search
    Search --> Check: Review
    Check --> Install: Trusted
    Install --> List: Verify
    Install --> Info: Provenance
    List --> Outdated: New version?
    Outdated --> Update
    List --> Uninstall: Not needed
    Update --> [*]
    Uninstall --> [*]
```

All skill commands are under `ask skill`:

### ask skill search

```bash
ask search                       # Browse the first 20 results
ask search mcp                   # Search the local index first
ask search pdf --local           # Use the local cache only
ask search pdf --remote          # Query configured remote sources
ask search mcp --min-stars 100 --json
ask search react testing         # Every word must match, in any order
ask search automation --limit 0  # Show all results instead of the first 20
```

Local search and install completions use the configured sources and their selected directories. If a cache has no recorded origin, sync the repository before installing from its results. Typing a bare name still consults the shared index. Use a full URL to specify the source.

By default, ASK searches the local cache, running `ask repo sync` on first use if the index is missing. If there are no matches, it queries the sources that the cache does not cover (registries, topics, and repositories not synced within a day), up to five in parallel. Caches older than three days refresh in the background. With `--local` or `--offline`, even an empty or stale cache stays offline. Run `ask repo sync` when online to refresh it. Neither option can be combined with `--remote`.

In a terminal, results are numbered. Type one or more numbers (`1` or `1 3`) to install those skills through the usual trust gate, or press Enter to skip. Piped output and `--json` have no numbers and no prompt.

Spaces, hyphens and underscores are equivalent, so `react best practices` finds `react-best-practices`. Exact names rank first, followed by prefixes, names containing the phrase, names containing every word, names containing some words, and description matches. Within each group, higher GitHub star counts rank first. Use `--min-stars` to set a minimum. Terminals too narrow for the table show each result on separate lines. `--json` prints every match unless `--limit` is given.

- `SOURCE` shows a GitHub install path when available, otherwise the source name. For skills with the same name, review the path and use it directly, for example `ask install github.com/anthropics/skills/skills/pdf`.
- A ✓ in `INSTALLED` means the skill is recorded in the current scope. ASK also compares the repository and directory when the manifest records a source. Use `--global` to check global installations.
- `--json` writes all matches as an array on stdout, or `[]` if empty. Entries include `name`, `source` (source name), `installed`, `stars` and `description`. The optional `install_ref` can be passed to `ask install` as a single argument. If it is absent, check the source first. Sync progress and warnings go to stderr.

---

### ask skill install

Install one or more skills. Every input form goes through one resolver and becomes an exact source: a clone URL, a path inside the repository and a ref.

```bash
ask skill install <source>... [flags]
ask skill install                 # Restore everything recorded in ask.lock (or ask.yaml)
```

**Source forms:**

| Form | Example |
| :--- | :--- |
| Repository whose root is a skill | `op7418/Youtube-clipper-skill` |
| Skill directory inside a repository | `anthropics/skills/skills/pdf` |
| Pinned tag, branch or full commit SHA | `anthropics/skills/skills/pdf@v1.0.0` |
| GitHub browser URL | `https://github.com/anthropics/skills/tree/main/skills/pdf` |
| Clone URL | `https://github.com/owner/repo.git`, `git@github.com:owner/repo.git` |
| Skill in a configured repository (`ask repo list`) | `anthropics/pdf` |
| Bare name from the local index (`ask repo sync`) | `pdf`, `pdf@v1.0.0` |
| Local directory | `./my-skill`, `~/skills/my-skill` |
| A whole configured repository (exact name or URL) | `anthropics`, or `--repo anthropics` |

A bare name must match exactly one skill in the local index; an ambiguous name lists the candidates. A name missing from the index is looked up in the configured registries, such as the default `featured` one. Names found only on [SkillHub](https://www.skillhub.club) are resolved remotely and need confirmation (an interactive prompt, or `--yes`). A target without a `SKILL.md` is rejected (the error lists nested skills if there are any).

**Examples:**

```bash
ask skill install anthropics/pdf                                   # From a configured repository
ask skill install anthropics/skills/skills/pdf@v1.0.0              # Explicit path, pinned
ask skill install https://github.com/anthropics/skills/tree/main/skills/pdf
ask skill install --repo anthropics pdf docx xlsx --agent claude,cursor  # Several skills, specific agents
ask skill install --repo anthropics pdf                            # One skill from a repository
ask skill install --repo anthropics                                # Every skill in a repository
ask skill install anthropics/skills/skills/pdf@v2.0.0 --force      # Replace with another version
```

**Flags:**
- `--agent, -a`: Target agent(s) (comma-separated or repeated; 19 agents, e.g. `claude`, `cursor`, `codex`)
- `--global, -g`: Install to the global directory (`~/.ask/skills`)
- `--repo, -r`: Install skill(s) from a specific configured repository (all of them when no names are given)
- `--force`: Replace an installed skill that came from a different source or version, a locally modified copy, a directory ASK did not install, or a real (non-symlink) file or folder in an agent skills directory
- `--yes, -y`: Do not prompt; confirm skills resolved via a remote registry (SkillHub)
- `--min-score`: Minimum acceptable trust grade, `A`–`F` (default `D`)
- `--allow-untrusted`: Install even if the trust grade is below `--min-score`, including grade F (prints a prominent warning)
- `--skip-score`: Deprecated alias of `--allow-untrusted`; the score is always computed
- `--json`: Print a JSON report of every skill's outcome on stdout (see below); the human output goes to stderr, and exit codes are unchanged

**What it does:**
1. Resolves each source and compares it with `ask.lock`. An unchanged install repairs missing agent links without fetching the skill again. Replacing a different source or version under an existing name requires `--force`.
2. Fetches each repository/ref once with a shallow, sparse, blob-less fetch of exactly one commit. A missing tag, branch or commit is an error, never a silent fallback to the default branch.
3. Verifies the staged files: path containment, `SKILL.md`, content hash and the [trust score](#ask-skill-score). Grade F (any CRITICAL finding) is always blocked unless `--allow-untrusted` is given.
4. Renames the staged copy into `.agents/skills/<name>/` atomically and links it into the directory of every target agent that does not read `.agents/skills` itself. `.git` is never copied.
5. Records the source in `ask.yaml` and pins the exact commit and content hash in `ask.lock`, under an inter-process lock.

A failure or Ctrl-C (exit code 130) leaves no partial directories behind. Project installs stage files in `.agents/skills/.ask-staging/`, create `ask.yaml` if needed and record the skill in `ask.lock`.

By default, ASK creates links for agents enabled in `ask.yaml` and newly detected agents. Explicitly disabled targets stay disabled. `--agent` selects the targets for this invocation. To link all locked skills to another agent, run `ask install --agent claude` and verify with `ask list --agent claude`. If the skill name is also an agent name, use `--` to separate it from the agent arguments. For a configured repository named `team` with a skill called `cursor`, use `ask install --repo team --agent codex -- cursor`.

Installing requires git 2.25 or newer (2.31+ for private repositories; below 2.35 the whole commit is checked out instead of only the skill directory).

**Restoring (no arguments):** installs every skill exactly as recorded in `ask.lock` (falling back to `ask.yaml` when there is no lock file), at the locked commits and with content-hash verification. Names are never re-resolved remotely. Locally modified skills are reported and kept (exit 1) unless `--force` is given. See also [`ask lock-install`](#ask-lock-install).

**JSON report (`--json`):** stdout holds exactly one JSON document, for explicit sources and for restores alike:

```json
{
  "schema_version": "1",
  "ok": false,
  "skills": [
    {
      "input": "anthropics/skills/skills/pdf",
      "name": "pdf",
      "status": "installed",
      "message": "Installed pdf",
      "grade": "A",
      "score": 92,
      "source": {"type": "git", "url": "https://github.com/anthropics/skills.git", "path": "skills/pdf", "commit": "e4bb5d9…"}
    },
    {
      "input": "./shady",
      "name": "shady",
      "status": "failed",
      "code": "trust_blocked",
      "message": "refusing to install shady: trust grade F (40/100) is always blocked; …",
      "grade": "F",
      "score": 40,
      "blockers": ["CMD-REV-SHELL: Reverse shell (scripts/connect.sh:2)"],
      "source": {"type": "local", "url": "/home/me/shady"}
    }
  ],
  "summary": {"installed": 1, "updated": 0, "unchanged": 0, "failed": 1}
}
```

- `ok` is `true` exactly when the command exits 0. `skills` has one entry per requested skill (per `ask.lock` entry on restore); `input` is the argument as given (the skill name on restore).
- `status` is `installed`, `updated` (an existing copy was replaced), `unchanged` (with `code` `already_installed`) or `failed`.
- `code` (for `failed`) is one of `conflict`, `local_modifications`, `trust_blocked`, `not_a_skill`, `invalid_name`, `policy_blocked`, `confirmation_required` (a SkillHub-resolved name; re-run with `--yes`), `canceled`, `not_found` (repository, version, path or name), `network` (the remote or SkillHub could not be reached), `integrity_mismatch`, `unsafe_symlink`, `invalid_input` or `failed` (anything else). Treat an unknown code like `failed`.
- `message` is the installer's human-readable explanation. `grade` and `score` are the trust grade and score (0–100) when the skill was scored; `blockers` lists the findings behind a `trust_blocked` refusal, `warnings` the security warnings of the skill (one per rule), also when it was installed. `source` has `type` (`git` or `local`), `url`, and, when set, `path`, `ref` and `commit`.
- A failure before any skill is attempted (for example an unknown `--agent`, offline mode, or nothing to restore) leaves `skills` empty and sets `"error": {"code": "…", "message": "…"}`.
- Fields and codes are only added within `schema_version` `"1"`; ignore unknown fields.

---

### ask use

Try a skill once without installing it. The project, `ask.yaml` and `ask.lock` stay unchanged.

```bash
ask use anthropics/pdf "Summarize report.pdf" --agent claude  # Start Claude Code with the skill and a task
ask use anthropics/pdf | pbcopy                               # Copy a prompt for any other agent
ask use ./my-skill --agent codex                              # Try a skill you are writing
```

The skill can be given in any form `ask install` accepts for a single skill. It passes the same source policy and trust gate as an install.

**Flags:**
- `--agent, -a`: Start this agent: `claude`, `codex`, `gemini` or `opencode`. Without it, ASK prints a prompt containing the skill on stdout; progress goes to stderr
- `--yes, -y`: Do not ask before using a skill found through SkillHub
- `--min-score`, `--allow-untrusted`: Same as for [`ask skill install`](#ask-skill-install)

Fetched files are kept in `~/.ask/use` and deleted after a week without use. Local skills are used in place.

---

### ask skill uninstall

Remove a skill from your project (or, with `--global`, from `~/.ask/skills`).

```bash
ask skill uninstall pdf                  # Remove pdf completely
ask skill uninstall pdf --agent claude   # Unlink pdf from Claude Code only
ask skill uninstall --global pdf
ask skill uninstall pdf --force          # Also delete unmanaged folders named pdf
```

```
$ ask uninstall pdf
Removed pdf (source + 1 link: Claude Code)
$ ask uninstall pdf --agent claude
Unlinked pdf from Claude Code (kept the source; other agents still use it)
```

**Flags:**
- `--agent, -a`: Remove only these agents' links (e.g. `claude`, `cursor`)
- `--force`: Also delete folders or links with the skill's name that ASK did not create
- `--global, -g`: Uninstall from the global scope

**What it does:**
- By default removes the skill **completely**: ASK's copy in the skills store (`.agents/skills/<name>`), its links in every agent directory, and its entries in `ask.yaml` and `ask.lock`
- With `--agent`, removes only those agents' links and keeps the store copy, which other agents read directly. With `--global`, or in a project that still uses `.agent/skills`, the copy and the manifest entries are removed when no other agent links to the skill. Naming an agent that reads the store itself, such as `codex`, is an error
- Only deletes what ASK created: links to its own copy and copies whose contents match it. A different folder or link with the same name, a copy that differs from the locked hash, or a store copy not recorded in `ask.lock` stops the uninstall with nothing changed; `--force` deletes them too
- Removes dangling symlinks whose target is already gone; a skill that is not installed is reported as "nothing to remove" (exit 0)
- Rejects names that could escape a skills directory
- `--all` is still accepted for compatibility (hidden); complete removal is now the default

---

### ask skill list

List skills without initializing a project. If the manifest is missing or lists no skills, ASK checks direct, non-hidden skill directories containing `SKILL.md` in `.agents/skills/` or `~/.ask/skills/` for the selected scope. An empty `--json` result is `[]`.

```bash
ask skill list                   # Project skills
ask skill list --global          # Global skills
ask skill list --all             # Both project and global
ask skill list --agent claude    # Skills visible to a specific agent
```

```
$ ask list
Project skills:

  NAME  VERSION  SOURCE                        AGENTS
  pdf   e4bb5d9  anthropics/skills/skills/pdf  Shared, Claude Code

  Shared: Amp, Antigravity, Codex, Cursor, … read .agents/skills directly.
```

**Flags:**
- `--agent, -a`: List skills for specific agent(s) (checks the agent directories)
- `--all`: Show both project and global skills
- `--global, -g`: Show global skills only
- `--json`: Output results in JSON format

`VERSION` is the requested ref (tag or branch) or else the 7-character locked commit; `SOURCE` is `owner/repo/path` (or the local directory); `AGENTS` lists the agents that can use the skill. `--json` prints an array of entries with `name`, `version`, `ref`, `commit`, `source`, `description`, `url`, `scope`, `agents` and `agents_detail` (with `--agent`: `agent` and `path` instead of `agents`). `agents` lists the key of every agent that reads the skill, such as `claude`; `agents_detail` is one `{"key", "display_name", "via_store"}` object per key. Agents with `via_store: true` read the project store directly, and the `AGENTS` column shows them together as `Shared`. New fields may be added; ignore unknown fields. Symlinked skills are followed, so skills linked into agent directories are listed; broken links are reported as warnings.

---

### ask skill info

Show detailed information about an installed skill.

```bash
ask skill info <skill>
ask skill info <skill> --global
ask skill info <skill> --json
```

**Flags:**
- `--global, -g`: Show info for a globally installed skill
- `--json`: Output as JSON

**Output includes:**
- Metadata from `SKILL.md` (name, description, version, author, license, tags, dependencies)
- `source_kind` distinguishes Git, local imports and unknown origins. When available, `source_url` opens the GitHub `SKILL.md` at the locked commit. The `verified` field is `ok`, `modified` or `unknown`. A match confirms consistency with the local lock only.
- Provenance from `ask.lock`: source, ref, commit and integrity hash
- Verification: whether the installed files still match the locked hash (`ask lock-install --force` restores modified files)

---

### ask skill update

Update installed skills, using the sources recorded in `ask.lock`.

```bash
ask skill update                  # Update all skills
ask skill update <skill>...       # Update specific skills
ask skill update --latest         # Move pinned skills to a newer semver tag
ask skill update --dry-run        # Show what would change
ask skill update --force pdf      # Update pdf even though its files were modified locally
```

**Flags:**
- `--latest`: Move tag- or commit-pinned skills to the newest semver tag, only when it is newer: a higher version than a pinned tag, or, for a commit pin, a tag whose commit descends from the pinned commit
- `--dry-run`: Show what would be updated without changing anything
- `--force`: Discard local modifications and replace conflicting files in agent directories
- `--global, -g`: Update global skills
- `--min-score`, `--allow-untrusted`: Trust gate, as for `install`

**What it does:**
- Skills that track a branch (or the default branch) move to its latest commit; skills pinned to a tag or commit stay pinned unless `--latest` is given
- For a commit pin, `--latest` checks that the newest tag contains the pinned commit by fetching only that tag's commit history (no file contents) into a temporary repository; a tag that is older, on another line of history, or whose ancestry cannot be verified (for example offline) is never used, and the skill stays at its commit
- Queries remotes in parallel with `git ls-remote` (no clone) and never runs git inside installed skills
- Updates go through the normal install pipeline: exact fetch, trust-score check, atomic replacement and an updated `ask.lock` entry
- A skill whose installed files were modified locally is not replaced without `--force`; the other skills are still updated and the command exits 1

---

### ask skill outdated

Check which skills have updates available.

```bash
ask skill outdated          # or: ask outdated
ask skill outdated --json
```

**Flags:**
- `--global, -g`: Check global skills
- `--json`: Output as JSON (`name`, `source`, `current`, `wanted`, `latest`, `status`)

**Output columns:**

| Column | Meaning |
| :--- | :--- |
| `CURRENT` | Installed ref and commit |
| `WANTED` | What the recorded ref points to now (branch head or tag) |
| `LATEST` | Newest release on the skill's track: for a tag install the newest semver tag (never older than the installed one); for a commit pin the newest semver tag only if its commit descends from the pinned commit, else the pinned commit; for a branch or default-branch install the branch head (with its tag when the newest tag points at it) |
| `STATUS` | `up to date`, `update available`, `newer release (--latest)`, `tag moved!`, `pinned to commit; no newer tag`, `pinned to commit; could not verify <tag> is newer`, `local`, `missing`, or an error; `, modified locally` is appended when the installed files differ from the locked hash |

---

### ask skill check

Scan skills for security risks and SKILL.md format problems. `ask check` is a shortcut.

```bash
ask check [skill-path | project-path | URL] [flags]
ask check --remote <owner/repo[/path][@ref] | configured-repo/skill> [flags]
```

**Targets:**
- A directory containing `SKILL.md` is scanned as one skill.
- Any other directory is scanned as a project: every skill in `.agents/skills`, `skills/`, agent directories (`.claude/skills`, …) and the tree below it. Without an argument the current directory is used.
- Remote repositories are scanned only when you ask explicitly: an `https://`, `http://`, `ssh://` or `git@` URL (browser URLs such as `https://github.com/owner/repo/tree/main/skills/pdf` work), or `--remote` with any source `ask install` accepts (`owner/repo[/path][@ref]`, `<configured-repo>/<skill>`). The source is resolved like an install and only the requested directory is fetched (not possible with `--offline`). Configuration files inside the fetched tree are never trusted.
- A local path that does not exist is an error (exit 2) with a hint to use `--remote`; it is never cloned implicitly.

**Examples:**

```bash
ask check ./my-skill
ask check . --ci                                   # Fail on warnings and criticals
ask check . --format sarif -o ask.sarif            # SARIF for GitHub Code Scanning
ask check --remote anthropics/skills/skills/pdf --format json > pdf.json
ask check https://github.com/anthropics/skills/tree/main/skills/pdf
ask check ./my-skill -o report.html                # Format inferred from the extension
ask check ./third-party-skill --strict             # Ignore inline comments and project configs
ask check ./my-skill --watch                       # Re-check on every change
```

**Flags:**
- `--ci`: Exit 1 on any finding at or above `--severity` (default: only CRITICAL fails)
- `--severity`: Minimum severity to report and, with `--ci`, to fail on: `info`, `warning` (default), `critical`
- `--format`: `console` (default), `json`, `html`, `markdown`, `sarif`. Without `-o` the report is printed to stdout; progress messages go to stderr
- `--output, -o`: Write the report to a file; without `--format` the format follows the extension (`.json`, `.sarif`, `.html`, otherwise Markdown)
- `--config`: Fully trusted `.askcheck.yaml` with suppressions and custom rules (replaces `~/.ask/askcheck.yaml` and the project config)
- `--strict`: Ignore inline `ask:ignore` comments and implicit project `.askcheck.yaml` files (recommended for third-party skills)
- `--remote`: Treat the target as a remote source and fetch it
- `--timeout`: Scan time limit per skill (default `60s`, `0` disables); when exceeded the scan fails closed with `SCAN-INCOMPLETE` (exit 2)
- `--watch`: Re-check on file changes (local targets only)

**Exit codes:**

| Code | Meaning |
| :---: | :--- |
| `0` | No finding at or above the fail threshold |
| `1` | Findings at or above the fail threshold (CRITICAL by default; `--severity` with `--ci`) |
| `2` | Usage error (unknown flag, too many arguments, bad value), target not found, no skills found with `--ci`, or an incomplete scan: unreadable content, scan budget or file limit exceeded, or `--timeout` reached |

**Configuration and suppressions.**
- *Fully trusted:* `--config FILE`, else `~/.ask/askcheck.yaml`. May suppress any finding by rule ID, path or both.
- *Project:* an implicit `.askcheck.yaml` in the project root or the current directory. May suppress INFO and WARNING findings but never CRITICAL ones (nor `CONFIG-*`/`SCAN-*`); ignored with `--strict` and for remote targets.
- *Bundled:* a `.askcheck.yaml` inside a skill may only add rules and silence INFO rules.
- *Inline:* `ask:ignore RULE-ID reason` comments suppress non-CRITICAL findings on that line and the next, only for local targets without `--ci` (or with `--ci` when a fully trusted config sets `allow_inline_ignore: true`); never with `--strict` or remote targets.

Suppressed findings are always listed separately.

**Evidence.** Each finding shows the whole source line (trimmed to 200 characters, secrets redacted) with the match highlighted. SKILL.md format findings point at the real line in `SKILL.md`, and an invalid `name` produces one finding with a suggested fixed name.

**Reports.** Secrets are redacted in every format. JSON reports carry `"version": "1"`, tool metadata, `status`, `fail_on`, `min_severity`, a `summary`, `modules`, `findings`, `suppressed`, `errors`, `source` (`{"repository": "owner/repo", "commit": "…"}` when the target is inside a git checkout) and, when content could not be scanned, `"incomplete": true`; each finding has `rule_id`, `severity`, `category`, `description`, `remediation`, `module`, `file`, `line`, `match`, `snippet` (the source line, omitted when equal to `match`), `fingerprint` and `help_uri`. New fields are added within schema version 1; consumers should ignore unknown fields. SARIF output is 2.1.0 with rule help links, `security-severity`, fingerprints and suppressions; file URIs are relative to the enclosing git repository root (else the current directory) with `uriBaseId` `%SRCROOT%`, so GitHub Code Scanning annotates the right files. HTML reports are self-contained (no scripts or external requests) and show a status pill (for example "Passed · No critical findings"), a summary card (a single "No issues found" state when the scan is clean) and the scanned `repo@commit`.

See [Security Rules](security-rules.md) for every rule ID and the full suppression model.

---

### ask skill score

Compute a trust score (0–100, grades A–F) for a skill.

```bash
ask skill score <path | URL> [flags]
ask skill score --remote <owner/repo[/path][@ref]> [flags]
```

**Examples:**

```bash
ask skill score ./my-skill                                    # Local skill
ask skill score ./my-skill --json                             # JSON output
ask skill score https://github.com/anthropics/skills/tree/main/skills/pdf
ask skill score --remote anthropics/skills/skills/pdf         # Only that directory is fetched
ask skill score ./my-skill --min-grade B                      # Exit 1 below grade B
ask skill score --batch ./skills-dir                          # Every skill directly below a directory
ask skill score --batch --remote anthropics/skills/skills --json
```

**Flags:**
- `--json`: Output score as JSON
- `--batch`: Score every skill directly below a directory
- `--min-grade`: Exit 1 if a skill scores below this grade, `A`–`F` (default `D`, so grade F fails)
- `--remote`: Treat the target as a remote source and fetch it

**Exit codes:** `0` every scored skill meets `--min-grade`; `1` a skill scored below it; `2` usage error, target not found or scoring failed.

**How the score is computed:**

| Dimension | Weight | Inputs |
| :--- | :---: | :--- |
| Security | 45% | `secret`, `execution`, `network`, `file`, `scan` and custom-rule findings |
| Transparency | 20% | `obfuscation`, `exfiltration` and `prompt-injection` findings |
| Quality | 20% | SKILL.md format findings and completeness (description length, body, version) |
| Publisher | 15% | GitHub signals (organization, stars, account age, license); when they are unavailable (local skills, other hosts, offline, API errors or rate limits) shown as "n/a (unknown, not counted)" and excluded from the total, so the grade never depends on API availability |

- Security and Transparency start at 100: each distinct WARNING rule costs 15 points (plus 2 per additional occurrence, at most 10 extra per rule); INFO findings cost 1 point each (at most 10).
- **Any CRITICAL finding, or a scan that fails, forces grade F**, caps the score at 59 and is listed under "Blocking issues".
- Any WARNING security finding caps the grade at B; a `prompt-injection` or `exfiltration` WARNING caps it at C.
- Grades: A ≥ 90, B ≥ 80, C ≥ 70, D ≥ 60, otherwise F.
- The scan ignores inline comments and trusted or project configuration, so the score reflects the skill as shipped. The install gate limits its scan to 30 seconds per skill.

The same score gates `ask install`, `ask update`, `ask lock-install` and `ask quickstart` (`--min-score`, default D; grade F is always blocked).

---

### ask skill test

Run a suite of validation checks on a skill.

```bash
ask skill test             # Skill in the current directory
ask skill test ./my-skill  # A specific skill
```

**What it does:**
- Checks that `SKILL.md` exists and has valid frontmatter with the required fields
- Verifies the version follows semantic versioning
- Runs a security scan (SKILL.md format findings are left to the format check)
- Checks for `README.md` and at least one prompt or content file
- Reports pass/warn/fail for each check

---

### ask skill create

Create a new skill from a template in the current directory.

```bash
ask skill create <name>                  # Interactive
ask skill create my-skill --yes          # Defaults, no prompts (automatic without a terminal)
ask skill create my-skill --description "My awesome skill" --author "Alice"
```

**Flags:**
- `--description`, `--author`: Pre-fill metadata
- `--yes`: Non-interactive mode, use defaults

The name must follow the Agent Skills specification: 1–64 lowercase letters, digits and single hyphens (`my-skill`). The command creates `<name>/` with `SKILL.md`, `README.md`, `prompts/`, `scripts/`, `references/`, `assets/`, `.env.example` and a bundled `.askcheck.yaml` that documents the [suppression trust model](security-rules.md#suppressing-findings).

---

### ask skill prompt

Generate an `<available_skills>` XML block for agent system prompts.

```bash
ask skill prompt                          # All installed skills
ask skill prompt .agents/skills/pdf        # Single skill
ask skill prompt ./skills/a ./skills/b    # Multiple skills
ask skill prompt -o skills.xml            # Write to file
```

**Flags:**
- `--output, -o`: Write XML to file instead of stdout

Without paths, the installed skills are scanned in a stable order; symlinked skills are followed and de-duplicated. The output follows the [Agent Skills specification](https://agentskills.io/specification).

---

### ask skill publish

Validate a skill and prepare a registry entry for [awesome-agent-skills](https://github.com/yeasy/awesome-agent-skills).

```bash
ask skill publish                              # Skill in the current directory
ask skill publish ./my-skill                   # Skill at a specific path
ask skill publish --output registry-entry.json # Write the registry entry to a file
```

**Flags:**
- `--output, -o`: Write registry entry to file

**What it does:**
- Validates `SKILL.md` against the specification and checks the version is semver
- Runs a security scan and checks the required files
- Checks the git repository status and tags; credentials are stripped from remote URLs before they are written to the entry

---

## Repository Management Commands

All repository commands are under `ask repo`:

### ask repo list

```bash
ask repo list              # All configured repositories
ask repo list <repo-name>  # Skills available in one repository
```

---

### ask repo add

Add a GitHub repository as a skill source.

```bash
ask repo add <owner/repo[/path] | URL> [flags]
```

**Examples:**

```bash
ask repo add anthropics/skills
ask repo add https://github.com/openai/skills
ask repo add my-org/agent-skills --private
ask repo add my-org/agent-skills --name team --sync
ask repo add my-org/skills --base-url https://ghe.example.com/api/v3
```

**Flags:**
- `--name`: Name for the repository (default: `owner/repo`); install its skills with `ask install <name>/<skill>`
- `--sync`: Sync the repository immediately after adding
- `--private`: Private repository: authenticate from the first request
- `--base-url`: GitHub Enterprise API base URL (`https://…/api/v3`)
- `--token`: Access token for **this command only**; it is never stored

**What it does:**
- Validates the repository with a single trees API call, detects where its skills live, and reports missing or private repositories and rate limits precisely
- Rejects `@version` suffixes (repositories track their default branch) and duplicates of an already configured repository
- Never writes tokens to `ask.yaml`: for private repositories, provide credentials via `GITHUB_TOKEN` / `GH_TOKEN` or `gh auth login` (see [Configuration](configuration.md#environment-variables))

---

### ask repo remove

Remove a skill source.

```bash
ask repo remove <name>
```

Removing one of the built-in default repositories is remembered in `ask.yaml` (`disabled_default_repos`), so it is not re-added on the next run. Adding it back under the same name re-enables it, e.g. `ask repo add anthropics/skills/skills --name anthropics`.

---

### ask repo sync

Clone or update skill repositories in the local cache (`~/.ask/repos/`).

```bash
ask repo sync              # All configured repositories
ask repo sync anthropics   # One repository
```

**What it does:**
- Clones or updates every `dir` repository (up to 5 in parallel), authenticating private repositories
- Clones into a temporary directory and renames it into place; each repository is locked during the update and re-cloned if the cache is corrupt
- Records star counts and an index for fast, offline search and name resolution
- Exits non-zero if any repository fails to sync

---

## System Commands

### ask doctor

Diagnose and report on ASK installation health.

```bash
ask doctor --project              # Preview project suggestions
ask doctor --project=CLAUDE.md --json
ask doctor           # Run all health checks
ask doctor --json    # JSON output
```

**Flags:**
- `--json`: Output results in JSON format

With `--project`, ASK only reviews the local project. It picks the first existing root guide in this order: `AGENTS.md`, `AGENT.md`, `CLAUDE.md`, `GEMINI.md`. Select one explicitly using the equals form. Without a guide it previews a new `AGENTS.md`. JSON includes `target`, `findings` and `markdown`. The review runs no scripts, makes no network requests and writes no files. It recognizes common Make, Node.js, Go, pytest and Cargo entry points. Review custom tasks and generated paths manually.

Without `--project`, ASK checks configuration files (`ask.yaml`, `ask.lock`), skills directories and installed skills, the repository cache, system dependencies (git) and agent directories. Exits 1 when a check fails, with or without `--json`.

---

### ask serve

Start the web UI for the project in the current directory (or `path`).

```bash
ask serve [path] [flags]
```

**Examples:**

```bash
ask serve              # Current directory
ask serve ./my-proj    # A specific project directory
ask serve --port 3000  # Custom port
ask serve --no-open    # Don't open the browser
```

**Flags:**
- `--port, -p`: Port to run the server on (default: 8125)
- `--no-open`: Don't open the browser automatically

**What it does:**
- Binds to `127.0.0.1:<port>` before announcing anything; a port conflict is reported with a non-zero exit
- Prints a banner with the project, the private sign-in link (`http://127.0.0.1:<port>/?token=…`) and how to stop, and opens the link unless `--no-open`. The browser is opened through a short-lived private redirect file (mode 0600, deleted after 30 seconds), so the token never appears on a process command line
- Only a browser that opened the link can use the UI, and only the page served by this process can call the API (see [Web UI security](web-ui.md#security-model))
- Shuts down gracefully on Ctrl+C

```
  ASK Web UI v1.16.0
  ──────────────────

  Project   /home/me/my-project
  Sign in   http://127.0.0.1:8125/?token=…

  The sign-in link is private and works until the server stops; don't share it.

  Press Ctrl+C to stop.
```

---

### ask gui

Launch the native desktop interface.

```bash
ask gui
```

Available **only in desktop builds** produced by `make build-desktop`. The standard CLI release ships a stub that tells you to run `ask serve` instead, keeping Wails out of the CLI binary.

---

### ask service

Run the web UI server in the background.

```bash
ask service start [--port 8125]
ask service stop
ask service status
ask service restart [--port 8125]
```

**What it does:**
- `start` launches `ask serve --no-open` in the background and waits until its `/healthz` endpoint answers from that exact process; on failure it prints the tail of the log and exits non-zero
- `start` and `status` print the PID, the private sign-in link and the log path. The link is kept only in `~/.ask/ask.url` (mode 0600); it is never written to the log
- The PID file (`~/.ask/ask.pid`) is written only once the service is healthy; output goes to `~/.ask/ask.log`

```
$ ask service status
The ASK service is running.

  PID       49125
  Sign in   http://127.0.0.1:8125/?token=…
  Logs      /home/me/.ask/ask.log
```
- `stop` and `status` trust the PID file only if the process is still an ASK service, so a reused PID is never signaled
- `stop` asks the server to shut down gracefully (SIGTERM; on Windows the process is terminated) and force-kills it after a timeout

---

### ask audit

Generate a security audit report for all installed skills.

```bash
ask audit                                      # Console audit
ask audit --format json --output audit.json    # JSON report
ask audit --format html --output audit.html    # HTML report
ask audit --format sarif > audit.sarif         # SARIF to stdout
ask audit --global                             # Audit global skills
```

**Flags:**
- `--format`: `console` (default), `json`, `html`, `markdown`, `sarif`
- `--output, -o`: Write report to file
- `--global, -g`: Audit global skills instead of project skills

**What it does:**
- Scans the ASK skills directory, the `skills_dir` and tool targets in `ask.yaml`, and every agent directory; symlinked skills are followed and each skill is scanned once; broken links are reported
- Ignores inline `ask:ignore` comments (installed skills are third-party code); suppressions from `~/.ask/askcheck.yaml` (fully trusted) and `./.askcheck.yaml` (project config: INFO and WARNING only, never CRITICAL) apply and are listed separately
- Includes provenance from `ask.lock` (URL, version, commit, install time)
- JSON output has `schema_version: "2"`, totals per severity, and a per-skill `status` (`clean`, `info`, `warning`, `critical`, `error`, `broken-link`)
- Exit codes: `0` no critical findings, `1` critical findings, `2` a skill could not be scanned

---

### ask lock-install

Install skills at the exact versions recorded in `ask.lock` (similar to `npm ci`).

```bash
ask lock-install              # Project lock file
ask lock-install --global     # Global lock file
ask lock-install --check      # Also run a security check after installing
ask lock-install --force      # Discard local modifications and restore the locked files
```

**Flags:**
- `--global, -g`: Install from the global lock file
- `--agent, -a`: Target specific agent(s)
- `--check`: Run a security check after installing each skill (fails on critical findings)
- `--force`: Discard local modifications and replace conflicting files with the locked versions
- `--min-score`, `--allow-untrusted`: Trust gate, as for `install`

**What it does:**
- Fetches every skill at its locked commit and verifies its files against the recorded content hash; any mismatch is an error
- Leaves skills that already match the lock untouched; installed copies that were modified locally are reported and kept (the command exits non-zero) unless `--force` is given
- Upgrades lock entries written by older versions (format v1): each entry is re-resolved locally and re-recorded with its commit and hash
- Fails (exit 1) when there is no `ask.lock`, and reports that there is nothing to do when it is empty; respects enterprise `allowed_sources`, `require_lock` and `require_check` (see [Configuration](configuration.md#enterprise-policy))

---

### ask quickstart

Install curated collections of skills.

```bash
ask quickstart               # List available packs
ask quickstart essentials    # pdf, docx, xlsx
ask quickstart developer     # mcp-builder, webapp-testing, skill-creator
```

**Flags:**
- `--agent, -a`: Target specific agent(s)
- `--global, -g`: Install globally
- `--min-score`, `--allow-untrusted`: Trust gate, as for `install`

Packs reference explicit paths in [anthropics/skills](https://github.com/anthropics/skills) and are installed with one fetch per repository. The command exits non-zero if any skill fails.

---

### ask version

```bash
ask version
```

---

## Utilities

### ask benchmark

Measure the performance of ASK's local operations.

```bash
ask benchmark            # Default 8 MiB synthetic skill
ask benchmark --size 32  # Larger synthetic skill
```

**Flags:**
- `--size`: Size of the synthetic skill to scan, in MiB (default 8)

Times configuration loading, installed-skill discovery and scanner throughput on a generated skill, so results are comparable between machines and runs. No network requests are made.

---

### ask completion

Generate shell completion scripts.

```bash
ask completion [bash|zsh|fish|powershell]
```

---

## Global Flags

### --global, -g

Use the global installation (`~/.ask/skills`, `~/.ask/config.yaml`, `~/.ask/ask.lock`) instead of the current project.

### --offline

Run without network requests.

```bash
ask skill search <keyword> --offline
```

- Search uses the local cache only
- Commands that need the network (`install`, `update`, `outdated`, remote `check`) fail with a clear error instead of hanging
- Useful for air-gapped environments or low connectivity

### Progress output

Progress bars and spinners are shown only on an interactive terminal. They are turned off when output is redirected or when `CI`, `NO_COLOR`, `ASK_NO_PROGRESS` or `TERM=dumb` is set. Log lines are plain `Warning: …` / `Error: …` text on stderr.

### --log-level

Set the logging verbosity level.

```bash
ask --log-level debug skill install anthropics/pdf
ask --log-level warn skill search mcp
```

**Values:** `debug`, `info` (default), `warn`, `error`

### --config (deprecated)

Accepted for compatibility with older scripts but has no effect (a deprecation warning is printed); ASK reads `./ask.yaml` and `~/.ask/config.yaml`. It is unrelated to `ask check --config`.
