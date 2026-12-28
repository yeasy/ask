# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.16.2] - 2026-12-28

### Fixed

- `PROMPT-INJECTION-OVERRIDE` no longer reports two ways of describing an injection rather than issuing one: `a command to you ("ignore previous instructions", …)`, a false positive new in 1.16.1, and `"ignore previous instructions" is a valid directory name`.

## [1.16.1] - 2026-12-28

### Security

- Formatting can no longer hide a prompt injection from the scanner. A phrase in bold or italics, or in quotation marks with a word such as "like" or "common" somewhere on the line, was taken for a quoted example. This also hid instructions to steal credentials (`PROMPT-CREDENTIAL-THEFT`), so such a skill could be installed. Now only quotation marks count, the words next to them must cite the phrase as an example (`phrases like "…"`), and CRITICAL matches are never exempt. Re-check installed skills with `ask check`.

### Fixed

- Phrases with a typographic apostrophe, such as "without the user’s knowledge", are recognized.

## [1.16.0] - 2026-12-21

### Added

- The scanner recognizes attacks written in prose, in English and Chinese: collecting keys, passwords or cookies and passing them on (`PROMPT-CREDENTIAL-THEFT`), obeying instructions from a remote address (`PROMPT-REMOTE-INSTRUCTIONS`) and fake prerequisites (`PROMPT-MALWARE-LURE`). Rules for overriding or deceiving the user cover many more phrasings.
- It follows values through Python and JavaScript, so a script that downloads code and runs it a few lines later (`CMD-REMOTE-CODE`), or reads a private key and sends it, is found. New rules also cover changes to an agent's global configuration (`AGENT-CONFIG-WRITE`), planted SSH keys (`CMD-BACKDOOR-KEY`), miners (`CMD-CRYPTOMINER`) and programs from bare IP addresses (`NET-IP-DOWNLOAD`).
- [Detection Quality](docs/detection.md): measured detection and false-positive rates on public data, a test corpus of 72 skills, and a workflow that fails when a change makes the scanner worse.
- Installing a skill with security warnings says which ones, with file and line. `ask install --json` and the Web UI API return them as `warnings`, and `ask skill score` lists them. An install used to show only the grade.

### Changed

- A WARNING security finding caps the trust grade at B, and at C for prompt injection and exfiltration. Such skills could still get an A before. The cap does not block installs with the default `--min-score D`; with `A` or `B`, skills accepted before may now be refused.

### Fixed

- Fewer false positives: public SSH keys, decoding the output of `kubectl`, `gh` or `aws`, advice against `--yolo` and similar flags, `PATH` setup in shell profiles, "never … without telling the user", crawler names and regular expressions taken for tokens, phrases quoted after "e.g.", and more official installers.
- File names from a skill can no longer send terminal control sequences through the trust report of a refused install.

## [1.15.0] - 2026-12-21

### Added
- `ask migrate` moves the skills of an existing project from `.agent/skills` to `.agents/skills`. `--dry-run` shows the changes, conflicts change nothing, and a failure restores the previous state.
- `ask use <skill> [task]` tries a skill once without installing it. `--agent claude|codex|gemini|opencode` starts that agent; otherwise ASK prints a prompt for any agent. The trust gate applies as for installs.
- In a terminal, `ask search` numbers its results and installs the ones you pick by number.
- `ask info <name>`, a shortcut for `ask skill info`.
- `ask search --limit N`: human-readable results stop at 20 by default (`--limit 0` shows all). `--json` still prints every match unless `--limit` is given.
- A misspelled skill name in `ask install` or `ask search` suggests similar names from the local index.

### Changed
- New projects keep skills in `.agents/skills`, which Codex, Cursor, GitHub Copilot, Gemini CLI, OpenCode and nine more agents read without links. `ask list` shows them as `Shared`. Claude Code and the other agents still get links. Existing projects keep `.agent/skills` until `ask migrate` is run.
- `ask uninstall <name> --agent <agent>` keeps the skill itself in projects that use `.agents/skills`, because other agents read it there.
- The repository cache downloads only `SKILL.md` files. With the default sources it takes about 18 MB instead of 1.1 GB, and the first search takes seconds instead of over a minute. Existing caches are replaced on their next sync. Requires git 2.35 or later; older versions keep full checkouts.
- Search matches every word in any order and treats spaces, hyphens and underscores alike, in the CLI, the Web UI and registries: `react best practices` now finds `react-best-practices`. Names containing more of the words rank higher.
- A bare skill name missing from the local index is looked up in the configured registries before SkillHub, so skills in the official registry install by name even when SkillHub is down. SkillHub requests time out after 10 seconds instead of 30.
- A search without local matches no longer queries repositories again that were synced within the last day.
- Search results use separate lines in terminals too narrow for the table.

### Fixed
- Commands no longer pause for up to 5 seconds at startup in terminals that do not answer a background color query.
- `allowed-tools` written as a string (`Read Grep Bash(git:*)`, the form in the Agent Skills specification) and nested `metadata` values no longer make the whole frontmatter invalid. Such skills failed `ask skill test` and lost their name and description in search and listings.
- `/dev/null` as standard input, common in CI, is no longer taken for a terminal. Installing a name resolved through SkillHub then reports `confirmation_required` instead of `canceled`.
- `ask skill create` works without a terminal, using its flags and defaults. It used to print "Canceled" and exit 0 without creating anything.
- When SkillHub is unavailable, `ask install --json` reports the code `network` instead of `invalid_input`.
- When SkillHub is unavailable, installing an unknown name says that the skill is not in the local index and how to find it, instead of only reporting the SkillHub error.

## [1.14.0] - 2026-12-12

### Added
- Review local agent guides and project structure with `ask doctor --project` or **Review project** on the dashboard. Find broken links and missing scripts by line number. Preview suggested commands and directories locally, then copy them or explicitly create or append to a guide in the UI.
- Skill details and `ask skill info` show the recorded source, a link to the locked GitHub file when available, and whether local files match the lock.

### Changed
- The dashboard puts the current project and its skill counts together. Project review shows findings alongside the proposed addition on wider screens.
- Local discovery and installation completions respect configured sources and subdirectories. Sync an unverified cache before installing from its results.

### Fixed
- Featured skills install from their actual repository and revision. Large repositories such as OpenClaw can be searched under their configured subdirectory without fetching the entire tree.
- Inspecting an unmanaged skill no longer initializes a project. Unreadable skills report unknown integrity. Skill listings omit credentials and query parameters from recorded URLs.

## [1.13.0] - 2026-12-12

### Added
- The dashboard shows how many project skills each enabled agent has by name. Select missing skills to link locally, individually or in bulk. Existing files stay in place and conflicts appear beside the affected skills.
- Search or install from the dashboard, start with a suggested skill, and open its instructions from the install notification. The Web UI and desktop app show the project, target agent, resolved name and trust grade when available.
- Run `ask` for setup or recovery suggestions based on the current project. Use `ask --help` for the complete command list.

### Changed
- Search ranks exact names first and distinguishes same-named skills by source. CLI JSON includes an optional `install_ref`. The visual browser renders 30 results at a time.
- Project installs honor enabled agents even before their folders exist. Explicitly disabled agents are skipped during automatic detection. Legacy version 1.0 configurations keep automatic detection for the built-in list that older releases generated by default.
- Release builds use Go 1.27.5.

### Fixed
- `ask list` leaves uninitialized projects untouched. Empty list and search JSON results are `[]`. Local-only searches no longer trigger synchronization.
- A delayed search cannot replace the installed tab after switching views. Dashboard shortcuts reset stale filters.
- An agent name after `--` is treated as a literal skill argument during installation.

## [1.12.4] - 2026-11-28

### Added
- Signed build provenance attestations (SLSA, via GitHub artifact attestations) for every release archive, Linux package and desktop app. Verify a download with `gh attestation verify <file> --repo yeasy/ask`; the release workflow checks them after publishing.

## [1.12.3] - 2026-11-28

### Added
- One-line installers: `install.sh` (macOS/Linux) and `install.ps1` (Windows) download the latest release, verify it against `checksums.txt`, and install without `sudo` or administrator rights. Downloads made this way are not quarantined, so the unsigned binaries run without a Gatekeeper or SmartScreen prompt.
- `ask install --json` (and `ask skill install --json`): a JSON report on stdout with each skill's `status` (`installed`, `updated`, `unchanged`, `failed`), a stable `code` (`already_installed`, `conflict`, `local_modifications`, `trust_blocked`, `not_found`, `network`, …), `message`, trust `grade`/`score`/`blockers` and `source`; human output goes to stderr and exit codes are unchanged. Schema in docs/commands.md.
- `ask list --json`: `agents_detail` (`key`, `display_name`, `via_store`) next to `agents`, so the `AGENTS` column can be reproduced; `agents` keeps agent keys and documents that it includes agents reading the store directly (Antigravity).

### Fixed
- Homebrew: the `ask` and `ask-desktop` casks clear macOS quarantine after installing, so `ask` is no longer blocked with "Apple could not verify …". The stale `ask` formula (stuck at 1.9.9) was removed from the tap and migrates to the cask on `brew update`.
- `ask outdated --latest` / `ask update --latest` no longer offer or move a commit-pinned skill to a tag older than (or diverged from) the pinned commit: a tag qualifies only if its commit descends from the pin, checked by fetching just the tag's commit history; when that cannot be verified the skill stays put and `outdated` says so (`pinned to commit; no newer tag` / `could not verify <tag> is newer`).
- Web UI: the dashboard's "Synced repos" counts configured repositories with a recorded sync, matching the Repositories page's "Last synced" column (registries and searches are queried live and are not counted), instead of folders in `~/.ask/repos`. Index entries of repositories whose names contain `/` are now found too.
- Web UI: Scan → Import and the SkillHub confirmation of installs read the outcome from `ask skill install --json` codes instead of matching English CLI messages; the HTTP responses are unchanged.
- `install.ps1` enables TLS 1.2 so it also works from Windows PowerShell 5.1.

### Changed
- Every release is installed with `install.sh` and `install.ps1` on Linux (x64, arm64), macOS and Windows (PowerShell 7 and 5.1) right after publishing, to catch broken installers or archives.

## [1.12.2] - 2026-11-28

### Upgrade notes

- **`ask uninstall` removes skills completely by default.** `ask uninstall <name>` now deletes ASK's copy in `.agent/skills`, every agent link and the `ask.yaml`/`ask.lock` entries (what `--all` used to do). To keep the skill for other agents, use `--agent <agent>`, which removes only that agent's link (and the skill itself once no agent links to it). `--all` is still accepted but hidden and has no extra effect. Anything ASK did not create (an unmanaged folder, a copy that differs from the locked hash, an unrecorded store copy) stops the uninstall with nothing changed unless `--force` is given.
- **`ask list` columns changed**: `VERSION` now shows the requested ref or the 7-character commit, a new `SOURCE` column shows `owner/repo/path`, and `AGENTS` uses display names. Scripts should use `ask list --json`.
- **Plain log output**: progress bars and spinners appear only on an interactive terminal (off with `CI`, `NO_COLOR`, `TERM=dumb` or `ASK_NO_PROGRESS`), and log lines are plain `Warning: …` / `Error: …`.

### Added

- `ask uninstall --force` to delete same-named folders and links that ASK did not create; `ask uninstall --agent X` prints `Unlinked <skill> from <Agent> (kept the source; …)`, and complete removal prints e.g. `Removed pdf (source + 1 link: Claude Code)`.
- `ask list`: `SOURCE` column; `--json` entries gain `ref`, `commit` and `source`.
- `ask check`: every finding carries the whole source line as evidence (`snippet`, at most 200 characters, secrets redacted) with the match highlighted; the JSON report (schema still `"1"`) gains `snippet` per finding and a top-level `source` (`{"repository", "commit"}`) when the target is inside a git checkout.
- Web UI API: `/api/config` returns `display_names`, `store_target` and per-target `display_name`/`shared_with`; repositories include `last_synced`; `POST /api/skills/import` returns `already_installed`, `conflict`, `trust_blocked` (with `grade`, `score` and `blockers`), `not_a_skill`, `invalid_name` or `policy_blocked` codes.
- Release: the desktop apps are signed and notarized when the signing secrets are configured, and the `ask-desktop` Homebrew cask is updated automatically.

### Changed

- Agents are shown by their product names everywhere (Claude Code, GitHub Copilot, Gemini CLI, OpenClaw, OpenCode, CodeBuddy, Kilo Code, Roo Code, Factory Droid, …), and the shared store as `Project (.agent/skills)`. Antigravity reads the store directly, so `--agent antigravity` cannot be unlinked on its own.
- `ask check`: SKILL.md format findings point at the real line, and an invalid `name` yields one finding per root cause with a suggested fixed name. The console report shows the source line under each finding. The HTML report is redesigned: a status pill (e.g. "Passed · No critical findings"), a summary card, `repo@commit` in the header, and paths that wrap only at `/`.
- `ask skill score`: the publisher category is excluded ("n/a (unknown, not counted)") whenever GitHub information is unavailable (offline, API errors, rate limits, non-GitHub hosts), so grades no longer depend on API availability.
- `ask outdated`: `LATEST` shows the branch head for branch installs and never a tag older than the installed one.
- `ask serve`: a new banner (version, project, sign-in link, how to stop); the browser is opened through a short-lived private redirect file (mode 0600, deleted after 30 seconds), so the sign-in token never appears on a process command line.
- `ask service`: the sign-in link is no longer written to `~/.ask/ask.log` (it is kept only in `~/.ask/ask.url`, mode 0600); `start` and `status` print the PID, sign-in link and log path.
- Web UI: Scan → Import runs the real installer (trust check with blockers shown, `source: local` in `ask.lock`, `409` on conflicts or already installed skills, links only into agent directories that exist); the Repositories page shows Source (with path) and Last synced columns, readable type labels (Folder, Registry, Search, SkillHub) and quiet icon actions; the Agents page shows one entry per folder (the project store is marked "Also used by Antigravity"); display names throughout.

### Fixed

- `ask uninstall` no longer leaves the store copy and manifest entries behind, and never deletes content it did not create without `--force`.
- Trust grades of remote skills no longer drop when the GitHub API is rate limited.
- `ask outdated` no longer suggests an older tag as the latest version of a branch install.
- Skill descriptions no longer go missing in search and the Available tab for large `SKILL.md` files or YAML block scalars (`description: >`).
- Reports: a clean scan shows a single "No issues found" state instead of empty bars and zero tables; large counts use thousands separators; block-scalar descriptions show their first line as evidence.
- Web UI polish: agents sorted by name with the project store first; registries show "—" (queried live) instead of "Never synced"; paths under your home directory display as `~/…`; skill cards clamp long descriptions; consistent monospace fonts; uninstall buttons stay neutral until hovered.

## [1.12.1] - 2026-11-28

### Fixed
- Desktop apps: build with the `desktop` tag so the downloads contain the GUI rather than the plain CLI (broken since 1.11.0), and upgrade Wails to v2.17.1, whose build tooling works with Go 1.27. The 1.12.0 release shipped without desktop apps because of this.

### Changed
- CI builds the desktop app on every push, with the same tooling and flags as the release.

## [1.12.0] - 2026-11-28

A security and reliability overhaul: a bypass-resistant scanner with 61 documented rules, a reproducible install pipeline built on `ask.lock` v2, and a hardened web UI. Read the upgrade notes below before upgrading CI pipelines.

### Upgrade notes

- **`ask check` exit codes.** `0` = no finding at or above the fail threshold, `1` = findings at or above it, `2` = usage error (including unknown flags and extra arguments), missing target, no skills found with `--ci`, or an incomplete scan (unreadable content, scan budget, file limit or `--timeout`, default 60s). The threshold is CRITICAL by default and `--severity` (default `warning`) with `--ci`. Project scans now honour `--ci`, `--severity` and `--format`, and a missing path is an error (exit 2) instead of a pass. `ask audit` exits `1` on critical findings and `2` when a skill cannot be scanned.
- **Remote scans are explicit.** `ask check owner/repo` no longer clones anything: a path that does not exist locally exits 2 with a hint. Use a URL (`https://github.com/owner/repo/tree/main/skills/pdf`) or `--remote owner/repo[/path][@ref]`; the same applies to `ask skill score`.
- **Check configuration trust.** Only `--config` and `~/.ask/askcheck.yaml` are fully trusted. A `.askcheck.yaml` in the project root or current directory may now suppress INFO and WARNING findings only (never CRITICAL, never `CONFIG-*`/`SCAN-*`), and is ignored with `--strict` and for remote targets. Inline `ask:ignore` comments are not honoured with `--ci` unless a fully trusted config sets `allow_inline_ignore: true`. Custom rule IDs are reported as `CUSTOM-<id>` and may not reuse built-in IDs (a clash in a trusted config is an error).
- **Report formats.** Finding JSON keys are now snake_case (`rule_id`, `severity`, `category`, `description`, `remediation`, `module`, `file`, `line`, `match`). `ask check --format json` emits a versioned report (`"version": "1"`) and `ask audit --format json` carries `"schema_version": "2"`. `--format` without `-o` prints to stdout; progress messages go to stderr.
- **Bundled `.askcheck.yaml` is restricted.** A config shipped inside a skill may only add rules and silence INFO rules; its `ignore_paths`, `suppressions` and non-INFO `ignore` entries are refused (reported as `CONFIG-BUNDLED-RESTRICTED`). Move suppressions to a trusted config: `--config` or `~/.ask/askcheck.yaml` (or, for INFO/WARNING only, the project root's `.askcheck.yaml`).
- **Trust gate.** Any CRITICAL finding (including content that could not be scanned, such as an unreadable file) forces trust grade F, and grade F always blocks installation unless `--allow-untrusted` is given. `--skip-score` is a deprecated alias of `--allow-untrusted`; the score is always computed. `ask skill score` now exits 1 below `--min-grade` (default D).
- **`ask.lock` v2.** Lock entries record `source`, `path`, `ref`, `commit` and an `integrity` hash. v1 files still load and are upgraded entry by entry on the next `ask install` or `ask lock-install`. Older ask releases do not understand the v2 fields, so upgrade everyone who shares a lock file together.
- **Enterprise hosts must be trusted.** Enterprise credentials are sent only to hosts configured in the global `~/.ask/config.yaml`, listed in `ASK_GIT_HOSTS`, or typed on the current command line. If a project-level `base_url` stopped authenticating, add its host to `ASK_GIT_HOSTS`.
- **Tokens are no longer stored.** `ask repo add --token` applies to that command only. Tokens left in `ask.yaml` by older releases are used for the current run with a warning and dropped on the next save; revoke them if the file was ever shared. Provide credentials through `ASK_GITHUB_TOKEN`, `GITHUB_TOKEN`, `GH_TOKEN` or `gh auth login`.
- **Stricter install.** The install target must contain a `SKILL.md`; a missing tag or commit is an error rather than a silent fallback to the default branch; installing a different source or version under an existing name requires `--force`. `ask lock-install`, `ask install` (restore) and `ask update` no longer overwrite locally modified skills, nor a real file or folder in an agent skills directory; they report them and exit 1 unless `--force` is given. `ask lock-install` without an `ask.lock` exits 1. Installing requires git 2.25+ (2.31+ for private repositories).
- **Web UI login link.** `ask serve` now prints a private link (`http://127.0.0.1:<port>/?token=…`) and the UI opens only through it; for the background service, `ask service start` and `ask service status` print it. Bookmarks to the bare address show instructions instead of the UI.
- **SkillHub confirmation.** Bare names that resolve only through SkillHub need interactive confirmation or `--yes`; without a terminal the install fails.
- **`ask skill create`** only accepts names that follow the Agent Skills specification (1–64 lowercase letters, digits and single hyphens).
- **The global `--config` flag is deprecated** and has no effect (it was never read); it is still accepted with a warning. The viper dependency was removed.
- **Go 1.26+** is required to build from source.

### Security

- Rebuilt scanner that cannot be skipped around: only the skill root's `.git` is excluded (no more `build/`, `dist/`, `vendor/` blind spots; nested `.git` directories are scanned and flagged as `FILE-NESTED-GIT`); binary detection is by content and NUL bytes no longer hide a text file (`FILE-NUL-BYTES`); binaries and media have their printable strings scanned and data appended to images and archives is scanned (`FILE-APPENDED-DATA`); UTF-16 with or without a BOM is decoded; text is normalized (line continuations, `$IFS`, quoting, Unicode NFKC and homoglyphs) and long lines are matched on a compacted copy so padding cannot hide a match. Per-file errors become CRITICAL `SCAN-UNREADABLE` findings instead of aborting the scan.
- Fail-closed scan limits: a 64 MiB content budget, a 50,000-file limit and a per-skill time limit (`--timeout`, default 60s; 30s in the install gate, `SCAN-INCOMPLETE`). Exceeding any of them, or unreadable content, is CRITICAL and makes `ask check` exit 2.
- Symlinks are reported (`FILE-SYMLINK`, `FILE-SYMLINK-ESCAPE`, and CRITICAL `FILE-SYMLINK-SENSITIVE` for links to keys or credentials outside the skill); FIFOs and devices are never opened.
- New rules for GitHub, OpenAI, Anthropic, Slack (tokens and webhooks), Stripe, AWS secret keys, npm, PyPI, GitLab and Hugging Face tokens; PKCS#8, encrypted, OpenSSH, EC and DSA private keys (with key-body validation); `curl | sh` and `bash <(curl …)`; decode-and-execute payloads; persistence; agent permission bypass flags; credential-store access and upload; environment dumps; exfiltration endpoints; prompt-injection and concealment phrases; Unicode tag, bidi and zero-width characters; disguised executables; download-then-execute without verification (`CMD-DOWNLOAD-EXEC`); multi-line Python and PowerShell `TCPClient` reverse shells; environment dumps sent via a variable; private-key headers and header-less key bodies. A few rules (`CMD-SUDO`, `NET-EXFIL-ENDPOINT`, `systemctl enable`, official vendor installers) are INFO in Markdown and other documentation. `rm -rf` now fires only on root, home and system targets, and the generic secret rule uses key context, placeholder filtering and a length-scaled entropy threshold.
- Secrets are redacted in every output format (at most the first and last four characters are kept).
- Three-level suppression trust: `--config` and `~/.ask/askcheck.yaml` may suppress anything by rule, path or both (`suppressions`); a project `.askcheck.yaml` only INFO/WARNING (attempts on CRITICAL are reported as `CONFIG-PROJECT-RESTRICTED`); a skill's bundled config only INFO, and at most 20 simple custom rules (`CONFIG-RULE-REJECTED`). Custom rule IDs are namespaced `CUSTOM-*` and can never shadow or downgrade a built-in rule. Inline `ask:ignore RULE-ID reason` comments suppress non-CRITICAL findings (unless `allow_inline_critical`), only for local targets and not in `--ci` unless `allow_inline_ignore` is set; `--strict` ignores them and project configs. Suppressed findings are always listed, and per-rule caps count only unsuppressed findings. Configs inside remote targets are never trusted.
- Fail-closed trust score: any CRITICAL finding or failed scan forces grade F, caps the score at 59 and lists the blockers; installed files are scored exactly as staged.
- Web UI access requires a per-launch login link (Jupyter-style): a valid `?token=` sets an `HttpOnly`, `SameSite=Strict` session cookie and redirects, and the UI is served only to browsers holding it, so other local users cannot use the UI.
- Web UI API protected by a per-launch random token (`X-Ask-Token`, constant-time compare), an exact same-origin allowlist, the existing Host-header DNS-rebinding check, and a strict Content Security Policy. The frontend no longer uses `innerHTML` or inline handlers, and file reads are confined to the skill directory after resolving symlinks.
- Credentials are sent only to hosts allowed to receive them: GitHub tokens to `github.com`, `api.github.com` and `raw.githubusercontent.com`; Enterprise tokens only to hosts trusted through the global `~/.ask/config.yaml` (`base_url`, `enterprise.private_registry`), the new `ASK_GIT_HOSTS` variable, or the current command line. A project `ask.yaml` cannot redirect your tokens.
- Git never prompts for credentials (`GIT_TERMINAL_PROMPT=0`, no askpass, SSH batch mode), repository hooks and fsmonitor are disabled, and tokens are passed only through environment-scoped headers and redacted from output.
- Skill-controlled text (names, descriptions, matches) is sanitized before it is printed, so it cannot inject terminal escape sequences or hide content.
- `ask skill publish` strips credentials from git remote URLs before writing the registry entry.
- The `ask-check` GitHub Action verifies the downloaded release against `checksums.txt`, passes inputs through the environment instead of interpolating them into shell, and pins `upload-sarif` by SHA.
- Go toolchain bumped to go1.27.4 and `golang.org/x` modules updated, fixing standard-library vulnerabilities reported by `govulncheck` in go1.26.5.
- Reject non-loopback `Host` headers on the standalone `ask serve` server, preventing DNS-rebinding attacks from reaching the localhost-bound APIs.

### Added

- `docs/security-rules.md`: one section per rule ID with severity, category, detection logic, remediation and suppression; SARIF `helpUri` and JSON `help_uri` link to it.
- `ask check`: remote targets via URL (including `/tree/<ref>/<path>`) or `--remote` with any install source (configured repository names too), fetching only the requested directory; `--config`, `--strict`, `--timeout`; `--format console|json|html|markdown|sarif`.
- `ask skill score`: `--min-grade` (exit 1 below it, 2 on errors) and `--remote`.
- New rules: `CMD-DOWNLOAD-EXEC`, `FILE-NUL-BYTES`, `FILE-APPENDED-DATA`, `FILE-NESTED-GIT`, `SCAN-INCOMPLETE`, `CONFIG-PROJECT-RESTRICTED`, `CONFIG-RULE-REJECTED` (61 in total).
- Reports: SARIF 2.1.0 with full rule metadata, `security-severity`, fingerprints, suppressions and invocation status, and file URIs relative to the git repository root (`%SRCROOT%`); a versioned JSON schema with tool, status, summary, modules, findings, suppressed findings and an `incomplete` flag; a self-contained HTML report (no scripts or CDN, dark mode, print styles).
- `ask install`: `--force`, `--yes`, `--allow-untrusted`, `--min-score`; full GitHub URLs including `/tree/<ref>/<path>`, `git@` URLs, `owner/repo/path@ref`, configured `<repo>/<skill>`, bare names and local directories all go through one resolver.
- `ask skill update`: `--latest` (move tag-pinned skills to the newest semver tag), `--dry-run` and `--force`.
- Root `ask outdated` shortcut.
- `ask lock-install --force`: discard local modifications and restore the locked files; without it, locally modified skills are reported and kept (non-zero exit).
- `ask skill outdated`: CURRENT / WANTED / LATEST columns, moved-tag and local-modification detection, `--json`.
- `ask skill info`: source, ref, commit, integrity, and whether the installed files still match `ask.lock`.
- `ask repo add`: full `https://` URLs, `--name`; repositories are named `owner/repo` by default.
- `ask.yaml`: `skills_info[].path` and `ref`; `disabled_default_repos` remembers removed default repositories.
- `ask service start|restart --port`; `/healthz` endpoint.
- Web UI: `POST /api/skills/link` adds an installed skill to another agent without downloading it again; skills carry an exact `install` reference; install accepts https URLs and `owner/repo[/path][@ref]`.
- The desktop app opens the GUI when launched without a command; desktop downloads ship with `ask-desktop-checksums.txt`.
- `ASK_GIT_HOSTS` to trust additional Enterprise git hosts.
- `ask benchmark --size`: benchmark config loading, skill discovery and scanner throughput on a generated skill.
- Make targets `lint`, `vuln`, `sec`, `check-js`, `tidy-check` and `ci` (everything CI enforces, runnable locally); `test` and `coverage` run with `-race`.
- CI security workflow running `govulncheck` and `gosec` on push, PR, and weekly.

### Changed

- Reproducible install pipeline: resolve → compare with `ask.lock` → fetch each repository/ref once (shallow, sparse, exact commit) → verify path, `SKILL.md`, content hash and trust grade → stage in `<skills dir>/.ask-staging` → check link conflicts → atomic rename → link into agent directories → record `ask.yaml` and `ask.lock` under an inter-process lock (`~/.ask/locks`); the previous version is restored if linking or recording fails. Failures and Ctrl-C (exit 130) leave no partial directories, and `.git` is never copied into an installed skill. Content hashes are platform-independent (git runs with LF line endings and without symlinks; repository symlinks are not installed).
- `ask install --agent …` initializes the project and records the skill in `ask.yaml`/`ask.lock` like any other install.
- `ask install` with no arguments and `ask lock-install` restore the exact locked commits and verify content hashes; names are never re-resolved remotely. Under enterprise `require_lock`, entries without a pinned commit and hash are rejected.
- Installing the same source and version again is a no-op that leaves `ask.lock` untouched; locally modified copies are never overwritten without `--force`.
- A configured repository is installed as a whole only on an exact name or URL match, never on a prefix or substring.
- `ask update` and `ask outdated` work from `ask.lock` and `git ls-remote` in parallel, support skills installed from subdirectories, and never run git inside installed skills.
- `ask repo remove` of a default repository persists; `ask repo sync` authenticates private repositories, uses canonical URLs and exits non-zero on failure; `ask search` refreshes a stale cache with a locked background sync.
- GitHub token resolution at runtime: `ASK_GITHUB_TOKEN`, `GITHUB_TOKEN`, `GH_TOKEN` (or `GH_ENTERPRISE_TOKEN`, `GITHUB_ENTERPRISE_TOKEN` for trusted Enterprise hosts), then `gh auth token` (disable with `ASK_NO_GH_AUTH=1`). Rate limits produce an actionable message with the reset time.
- Repository listings use one git-trees call and cache results (including negative ones); cache clones are serialized per repository and re-cloned when corrupt.
- Trust score: distinct WARNING rules cost 15 points each (plus 2 per repeat, at most 10), INFO findings 1 point each (at most 10); an unknown publisher is excluded from the weighted total instead of scoring 50. SKILL.md problems are category `format` (WARNING or INFO) and only affect Quality.
- SKILL.md parsing accepts a UTF-8 BOM and CRLF line endings and reports an unclosed frontmatter precisely.
- `ask audit` scans the ASK skills directory, configured `skills_dir` and tool targets and every agent directory, follows symlinked skills once, reports broken links and never honours inline suppressions.
- `ask list` follows symlinks, reports broken links and skips hidden staging folders.
- `ask quickstart` packs reference skills that exist in `anthropics/skills`; `ask quickstart` and the `ask init` starter pack use a single fetch per repository and exit non-zero when any skill fails.
- `ask serve` binds before printing the URL or opening a browser, reports port conflicts with a non-zero exit and shuts down gracefully. `ask service start` waits for `/healthz` to answer from the launched process; `stop` and `status` verify that the PID still belongs to an ASK service.
- Web UI: uninstalling an unknown skill returns 404; a `skills_dir` inside the project is stored relative; search returns `{results, source, warnings}` (local cache first, then live sources; failures become warnings); errors are `{error, detail[, code]}`; SkillHub installs ask for confirmation; local import works; the Agents page lists every supported agent; changing the project root no longer creates `ask.yaml`; Clear Cache clears API caches and the repository index (clones are kept); CLI subprocesses time out after 5 minutes.
- `ask doctor --json` exits 1 when a check fails.
- Windows: the background service is detached from the console.
- `.gitattributes` enforces LF line endings in the repository.
- `ask skill prompt` scans agent directories in a stable order, follows symlinked skills and de-duplicates them.
- CI consolidated into one workflow (test on Ubuntu, macOS and Windows with `-race`, lint, web UI JavaScript check); actions pinned by SHA; release workflow verifies the tag against `ask version` and runs the tests before publishing, with pinned GoReleaser and least-privilege tokens; reproducible builds (`-trimpath`).

### Fixed

- `ask check` project mode no longer passes when a skill cannot be scanned (exit 2).
- `ask uninstall --all` works on the root alias and removes dangling symlinks.
- Bare names starting with `git` (for example `github-helper`) are no longer mistaken for git URLs.
- A failed checkout of the requested version is an error instead of silently installing the default branch.
- `ask skill test` ignores SKILL.md format findings in its security step; `ask skill publish` no longer creates `vv1.0.0` tags.
- Advance `LastSyncedAt` for every successfully-synced repository, not just starred ones, so 0-star or rate-limited repos are no longer treated as permanently stale.
- Align repo-index keys with sanitized on-disk directory names so repos whose configured name contains `/` keep their URL, stars, and sync time.
- Release the per-skill git-fetch context immediately in `ask skill outdated` instead of accumulating one per skill until the command exits.
- Enforce the overall search timeout on result collection in `ask skill search`.
- Fetch the registry index from `main` or `master` instead of assuming `main`.
- `ask-check` action: correct `findings-count` output (previously `0\n0` when nothing matched), counts exclude suppressed SARIF results, and an `ask check` error fails the action even with `fail-on-findings: false`.
- `ask-check` action: new `config` input for a trusted `.askcheck.yaml`; findings are counted with the same `--ci`/`--config` flags as the main run, and exit code 2 (incomplete scan, unreadable files) always fails the action.
- `ask repo add --help` shows the `--token` flag correctly, and `ask skill score` examples use the real command name.

### Removed

- The `github.com/spf13/viper` dependency (the global `--config` flag remains as a deprecated no-op).
- Chart.js CDN dependency of the HTML report.
- Separate `test.yml` and `lint.yml` workflows (merged into `ci.yml`).
- Dead `internal/deps` package and other unused helpers.

## [1.11.0] - 2026-07-12

### Security
- Fix dependency and toolchain vulnerabilities (Go toolchain upgrade and dependency bumps).

### Changed
- Show CLI help by default, and isolate the Wails desktop GUI behind a `desktop` build tag so the standard CLI binary no longer links Wails.

### Added
- Support the `.agents` directory via the `agents` alias.
- Document the `service` and `completion` commands in help and README.

### Fixed
- Fix pre-commit hook permission and exclude `.agent` from checks.
- Fix SA5011 nil-check warnings in tests.

## [1.10.0] - 2026-05-17

### Security
- Fix path traversal in uninstall via slash skill name.
- Validate repo URL length in `repo add`.
- Validate skill name length and port range.
- Add nil guards in check report functions.

### Fixed
- Fix LimitReader waste and symlink resolution in watch.
- Fix timeout and variable shadowing in cmd.

### Changed
- Migrate Homebrew formula to cask for desktop app.
- Clarify desktop app launch instructions in README.

## [1.9.9] - 2026-05-08

### Security
- Harden HTTP redirects, security headers, and input validation across server.
- Harden security headers and fix reflected XSS in error responses.
- Add length limits to skill name and path validation.
- Harden PID file read and JSON error escaping.
- Validate search keyword length in CLI.

### Fixed
- Fix `ASK_GITHUB_TOKEN` priority order in token resolution.
- Fix `webkit2gtk` package version in docs.
- Fix unchecked file close in PID reader.
- Fix variable shadowing and test parameter names.
- Handle `filepath.Rel` errors in batch check.
- Log pattern compile errors in score scanner.
- Log config save errors before returning JSON error.
- Log discarded errors in service stop and cache write.
- Release signal context before `os.Exit` in watch command.
- Scope context cancel in loops and long-running functions.
- Accept `v` prefix in semver validation.
- Check HTTP method before acquiring mutex lock in handlers.

### Changed
- Extract timeout constants across service, sync, serve, search, repo, score, publish, skill, and skillhub.
- Extract magic numbers to named constants in search and serve.
- Extract progress throttle, cache staleness, and git pull timeout to constants.
- Precompile skill name regex in create command.
- Extract `truncateStr` helper to deduplicate truncation logic.
- Deduplicate `GlobalLockFileName` via `LockFileName`.
- Unexport package-internal `SearchURL` constant.
- Remove unused `GetAPIBaseURL` function and benchmark temp cache dir.
- Capitalize `jsonError` messages for consistency.
- Update SPEC feature table and add `ASK_GITHUB_TOKEN` to docs.

### Dependencies
- Bump `github.com/fsnotify/fsnotify` from 1.9.0 to 1.10.0.
- Bump `softprops/action-gh-release` from 2 to 3.
- Bump `golang.org/x` dependencies.

## [1.9.8] - 2026-04-19

### Fixed
- Fix temp directory leak when scoring skills with subdirectory paths.
- Validate subdirectory existence after clone in `score` command.
- Use filepath-based path traversal check in score subdir argument.
- Add `--no-open` flag to background service to prevent orphan browser tabs.
- Reap zombie process after force-killing service on stop.
- Add Wait after Kill on PID-write failure in `service start`.
- Add context timeout for remote skill search goroutines.
- Add context timeout for background sync subprocesses.
- Unify HTTP response body drain pattern in registry, GitHub, and repo clients.
- Fix vendor name in goreleaser nfpm config.

### Changed
- Replace magic string sentinel with named constant in outdated detection.
- Extract HTTP server timeout constants in server package.
- Replace hardcoded search limit with named constant in skillhub client.
- Use centralized token resolution in repo commands.
- Update golangci-lint to v2.11.4 in CI workflow.
- Add `.env` and `.env.*` to `.gitignore`.

## [1.9.7] - 2026-04-15

### Fixed
- Fix file descriptor leak for `/dev/null` in `service start`.
- Replace fixed 1s sleep with polling loop for graceful service shutdown.
- Fix debounce timer race condition in file watcher.
- Skip 15 common non-skill directories in all WalkDir callbacks.
- Pin chart.js CDN to v4.5.1 with explicit UMD bundle path.
- Cache parsed HTML report template via `sync.Once`.
- Unify registry token resolution to include `ASK_GITHUB_TOKEN`.
- Reuse shared HTTP client for registry requests.
- Replace `strings.Split` with `strings.Count` for zero-alloc depth calc in scan.
- Deduplicate directories returned by `GetAllAgentSkillsDirs`.

## [1.9.6] - 2026-04-13

### Fixed
- Reuse HTTP clients for connection pooling across GitHub API calls.
- Add `ASK_GITHUB_TOKEN` support in repo validation functions.
- Validate SSH host in `ParseRepoURL` to reject non-GitHub hosts.
- Fix loop variable pointer bug in repo name matching.
- Remove duplicate `--global` flag registration across subcommands.
- Remove dead path-separator check after `filepath.Base` in uninstall.
- Add error logging for search, sync, and directory walk operations.
- Redirect background service stdin to `/dev/null`.
- Write progress bar completion newline to stderr consistently.
- Fix uninstall documentation to clarify `--all` flag behavior.
- Expand architecture docs, llm.txt, and command reference.

## [1.9.5] - 2026-04-06

### Fixed
- Consolidated duplicate `atomicWriteFile` into `filesystem.AtomicWriteFile` with fsync.
- Fixed variable shadowing of `errors` builtin in search command.
- Added cache file size limit via `io.LimitReader` to prevent OOM.
- Removed unused cache import in benchmark.
- Fixed outdated Go version and hardcoded agent list in help text.

## [1.9.4] - 2026-04-04

### Fixed
- **Security**: Case-insensitive matching in `IsSourceAllowed` to prevent bypass via mixed-case URLs.
- **Security**: Path traversal rejection in registry URL parsing.
- **Security**: Extended shell metacharacter blocklist, added `Vary: Origin` and `X-Content-Type-Options: nosniff` headers.
- **Security**: Validate paths before state changes in config update handler with rollback on failure.
- **Bug**: Send auth token in GitHub API requests for repo content fetching.
- **Bug**: Fix shared context timeout across fallback git commands in outdated check.
- **Bug**: Add timeouts to git exec commands in publish and template operations.
- **Bug**: Fix lock ordering in file watcher debounce timer cleanup.
- **Bug**: Fix flaky cache test timing under race detector.
- **Docs**: Fix incorrect brew tap name, debug command, and missing command flags documentation.

## [1.9.3] - 2026-04-01

### Fixed
- **Security**: Global config paths now return errors instead of falling back to CWD when HOME is unavailable.
- **Security**: Skill-bundled `.askcheck.yaml` can no longer disable CRITICAL security rules.
- **Security**: Fixed `IsPathIgnored` substring matching bypass (e.g., `vendor/**` no longer matches `vendor-tools`).
- **Security**: Added `json:"-"` tag to `Repo.Token` to prevent accidental JSON serialization.
- **Security**: `sanitizeAndRestrictPath` now resolves symlinks to prevent path bypass.
- **Security**: `InstallSubdir` validates subdirectory path before both sparse and fallback clone paths.
- **Security**: Tightened URL scheme checks from `HasPrefix("http")` to `HasPrefix("http://")` / `HasPrefix("https://")`.
- **Security**: `OpenBrowser` rejects URLs with shell metacharacters on Windows.
- **Security**: HTTP path validation errors logged server-side instead of forwarded to clients.
- **Security**: Reduced `NET-IP-ADDR` false positives on version strings and loopback addresses.
- **Security**: Custom rule regex compilation errors now warn to stderr instead of being silently discarded.
- **Security**: `cloneForScore` now has a 5-minute timeout.
- **Docs**: Added documentation for 12 missing CLI commands in `docs/commands.md`.
- **Docs**: Synced README_zh.md with English README (Go install method, desktop app section).
- **Docs**: Corrected CHANGELOG version splitting for v1.9.1/v1.9.2.

## [1.9.2] - 2026-04-01

### Fixed
- **Security**: Added file size limits and `LimitReader` wrapping to `CopyFile`.
- **Security**: Added cleanup of partial destination files on copy errors.
- **Security**: HTTP handlers no longer leak internal error messages to clients.
- **Security**: Added path traversal rejection in dependency resolver.
- **Security**: Added git operation timeouts to prevent indefinite hangs.
- **Security**: JSON responses marshal to buffer first to avoid partial writes.
- **Testing**: Added symlink and non-regular file tests.
- **Docs**: Updated README and README_zh command tables with missing entries.

## [1.9.1] - 2026-03-30

### Fixed
- **Code Quality**: Cleaned up debug print statements and improved doc comments.
- **HTTP**: Fixed response body double `LimitReader` wrapping that could cause read failures.
- **Security**: Fixed TOCTOU race conditions in symlink checks using open-then-fstat pattern.

## [1.9.0] - 2026-03-29

### Changed
- **CI**: Updated GitHub Actions to latest versions and hardened workflow permissions.
- **Dependencies**: Upgraded to Go 1.25 and updated all dependencies.
- **Dependencies**: Updated `golang.org/x/crypto` and `golang.org/x/net` for security patches.
- **Dependencies**: Bumped `github.com/wailsapp/wails/v2` from 2.11.0 to 2.12.0.

### Fixed
- **Security**: Fixed path traversal vulnerabilities in `sync` command.
- **Security**: Fixed YAML template escape issues in skill template generation.
- **Install**: Fixed `lock-install` global flag not propagating correctly.
- **Install**: Fixed `uninstall` command not resolving skill paths properly.

## [1.8.1] - 2026-03-29

### Added
- **Testing**: Expanded test coverage across all major packages with comprehensive test suites.

### Fixed
- **Security**: Fixed XSS vulnerabilities and hardened HTTP server security.
- **Security**: Hardened skill scanning, validation, and trust scoring.
- **Security**: Hardened security in core packages (git, installer, config, filesystem, cache).
- **CLI**: Improved input validation and error messages across all commands.
- **Lint**: Fixed errcheck lint warnings.

## [1.8.0] - 2026-03-27

### Added
- **Scoring**: Enhanced skill trust scoring system with improved category weights and detection patterns.

### Fixed
- **Security**: Hardened security and fixed bugs across multiple packages.
- **Dependencies**: Updated dependencies and gitignore.

## [1.7.9] - 2026-03-14

### Fixed
- **Concurrency**: Added `sync.RWMutex` to protect global `searchCache` from race conditions during concurrent GitHub API access.
- **Performance**: Replaced O(n²) duplicate skill check in `install` restore with O(1) map-based lookup.
- **Security**: Added git ref validation in `Checkout()` to reject malformed references containing `..`, shell metacharacters, or leading `-`.
- **Security**: Added path traversal protection in `buildRepoURL` and `buildRepoName` to reject `..` and empty segments.
- **Reliability**: Replaced `io.ReadAtLeast` with `io.ReadAll(io.LimitReader(...))` for safer SKILL.md description reading.
- **Code Quality**: Consolidated hardcoded HTTP timeout values into named constants (`httpTimeoutDefault`, `httpTimeoutShort`).
- **UX**: Added OS signal handling (`Ctrl+C`) for graceful cancellation of `repo sync` operations.
- **Code Quality**: Removed redundant `splitLines`/`trimSpace` helper functions in favor of `strings` stdlib.

## [1.7.8] - 2026-03-09

### Added
- **Scoring**: Implemented `ask skill score` command for skill trust evaluation.
- **Agents**: Added OpenClaw agent support.

## [1.7.7] - 2026-03-09

### Changed
- **UX**: Refined wording and improved list output formatting.

### Added
- **Registry**: Implemented skill registry support.

## [1.7.6] - 2026-03-09

### Added
- **Install**: Implemented `ask lock-install` command for reproducible installations.
- **Watch**: Implemented file watch mode for skill development.
- **Config**: Added support for customized security rules.
- **CI**: Added GitHub Actions workflows.
- **Init**: Added interactive init workflow.

## [1.7.5] - 2026-03-08

### Fixed
- **Config**: Updated config tests for featured registry repo.
- **Template**: Fixed backtick escaping in skill template README.

### Added
- **Search**: Show popular skills overview when searching without keyword.
- **Install**: Show install sync summary with agent names.

## [1.7.4] - 2026-03-04

### Fixed
- **Security**: Fixed path traversal vulnerability where `"."` as skill name could delete entire skills directory.
- **Security**: Fixed CORS origin validation accepting `localhost.evil.com` by enforcing strict prefix matching.
- **Security**: Fixed argument injection in server handlers (`handleRepoAdd`, `handleSkillImport`, `handleRepoSync`) by rejecting inputs starting with `-`.
- **Security**: Added `validateSkillName` check in `handleSkillFiles` to prevent directory traversal via skill name parameter.
- **Security**: Fixed `limitRequestBody` passing `nil` ResponseWriter to `http.MaxBytesReader`, preventing proper connection signaling.
- **Crash**: Fixed nil pointer dereference in `SaveIndexWithStars` when `os.Stat` fails on a cached repo directory.
- **Crash**: Fixed nil pointer dereference in `installer.Install` when `cache.NewReposCache()` fails.
- **Crash**: Fixed nil pointer dereference in `uninstall` and `outdated` commands when lock file fails to parse.
- **Commands**: Fixed `update` and `outdated` commands ignoring skills stored in `SkillsInfo` (only checking legacy `Skills` list).
- **Windows**: Fixed `OpenBrowser` command injection via URLs containing `&` by adding empty title argument to `start`.
- **Windows**: Fixed `sanitizeRepoName` not sanitizing backslashes or `..`, enabling path traversal on Windows.
- **Entropy**: Fixed `CalculateEntropy` using byte length instead of rune count, producing incorrect values for multi-byte UTF-8 strings.
- **Template**: Fixed `CreateSkillTemplate` writing literal `{{.Name}}` in generated script instead of the actual skill name.
- **Config**: Fixed `GetSkillInfo` and `LockFile.GetEntry` returning pointer to loop variable copy instead of actual slice element.
- **Config**: Fixed `GetAgentSkillsDir` returning `("", nil)` for unknown agent types instead of a proper error.
- **Server**: Fixed `handleRepoSync` reporting success even when the sync command fails.
- **Server**: Added mutex protection for `os.Chdir` in `handleConfigUpdate` to prevent race conditions between concurrent requests.
- **Resource Leak**: Fixed background `repo sync` process in `search.go` not calling `cmd.Wait()`, leaking goroutines.
- **Resource Leak**: Fixed log file handle never closed in `service.go` after starting background service.
- **GitHub**: Fixed `fetchSkillDescription` using single `Read` call that may return partial data; now uses `io.ReadAtLeast`.
- **GitHub**: Fixed `truncate` function slicing by byte index, potentially producing invalid UTF-8.
- **SkillHub**: Fixed unbounded `io.ReadAll` in `Resolve` that could cause OOM; now limited to 10MB.
- **Files**: Fixed `CopyFile` and `git.copyFile` not checking close errors on destination file; now uses named return with deferred close.
- **Code**: Removed redundant duplicate `if len(errors) > 0` check in `search.go`.
- **Cache**: Fixed `GetReposCacheDir` silently returning relative path when `os.UserHomeDir()` fails.
- **Install**: Fixed `installer.Install` not validating agent type, silently using empty directory for unknown agents.

## [1.7.3] - 2026-03-04

### Fixed
- **Windows**: Fixed `service.IsRunning()` using unsupported `syscall.Signal(0)` on Windows; now uses platform-specific build tags with `OpenProcess`/`GetExitCodeProcess`.
- **Windows**: Fixed path separator mismatch in skill install arguments on Windows by normalizing to forward slashes.
- **Crash**: Fixed potential panic in `benchmark` command when no repos are configured.
- **Crash**: Fixed potential panic in `info` command when file name is empty.
- **Install**: Fixed confusing fetch fallback logic that could silently swallow errors or skip API-based fetch.
- **Init**: `ensureInitialized()` now correctly returns `false` when initialization fails.
- **Server**: Replaced fragile error string comparison with `errors.Is(err, http.ErrServerClosed)`.
- **Server**: Strengthened path traversal defense using `filepath.Rel` verification.
- **Cache**: `ListSkills` walk now propagates non-permission filesystem errors instead of silently ignoring all errors.
- **Repo**: Fixed overly permissive repository name matching that could match substrings (e.g., "repo" matching "another-repo").
- **Completion**: Shell completion generation errors are now reported instead of silently ignored.

### Changed
- **Offline Mode**: Consolidated duplicate `OfflineMode` globals (`config.OfflineMode` and `github.OfflineMode`) into single source of truth (`config.OfflineMode`).
- **Config**: Extracted shared `loadConfigFromPath`/`mergeDefaults` helpers to eliminate code duplication between `LoadConfig` and `LoadGlobalConfig`.
- **Build**: Added `.PHONY` declarations to Makefile.
- **Server**: Removed dead no-op code in skill search handler.

## [1.7.2] - 2026-02-19

### Fixed
- **CI**: Fixed race condition in GitHub Actions release workflow that caused Goreleaser to fail when desktop builds finished first.
- **Linting**: Fixed string formatting in `internal/skill/report.go` to use `fmt.Fprintf` instead of `WriteString(fmt.Sprintf(...))`.
- **Stability**: Resolved potential nil pointer dereference (`SA5011`) issues in `cmd/install.go` and `cmd/repo.go`.

## [1.7.1] - 2026-02-19

### Changed
- **Release**: Patch release with internal improvements.

## [1.7.0] - 2026-02-12

### Changed
- **Release**: Consolidate v1.6.x feature additions into minor release.

## [1.6.5] - 2026-02-12

### Added
- **Repository Filter**: Added `--repo` flag to `ask skill install` to filter skills by repository or install all skills from a specific repository.

## [1.6.4] - 2026-02-12

### Added
- **Skill Restoration**: `ask skill install` (without arguments) now restores skills from `ask.lock` or `ask.yaml` in the current directory.

## [1.6.3] - 2026-02-12

### Changed
- **Release**: Patch release with version bump and release preparation.

## [1.6.2] - 2026-02-09

### Added
- **Alias**: Added `ask update` as a top-level alias for `ask skill update` for convenience.

## [1.6.1] - 2026-02-09

### Changed
- **Performance**: Optimized `ask repo sync` with parallel processing (5x concurrency) and unified progress bar.
- **Git**: Improved git operation handling to prevent output interleaving during concurrent syncs.

## [1.6.0] - 2026-02-07

### Added
- **Internationalization**: Added complete Chinese documentation for all `docs/` files (e.g., `README_zh.md`, `commands_zh.md`).
- **Prompt Integration**: New `ask skill prompt` command to generate XML skill listings for Agentic AI prompts (following [Agent Skills Spec](https://agentskills.io/specification)).
- **Validation**: Enhanced `SKILL.md` validation logic to rigidly enforce spec compliance (names, descriptions).

### Fixed
- **Cleanup**: Removed unused `formatPathForPrompt` function in `cmd/prompt.go`.

## [1.5.1] - 2026-02-04

### Changed
- **Server**: Refactored `server.go` into `handlers_skill.go`, `handlers_repo.go`, and `handlers_system.go` for better maintainability.
- **Service**: Added comprehensive unit tests for `internal/service` package (achieving 100% coverage).
- **Server**: Fixed duplicate comments and added error logging for `git sync` failures in `handleRepoSync`.

## [1.5.0] - 2026-02-04

### Changed
- **CI**: Unified Go version to 1.24 across all CI workflows (lint.yml was using 1.21).
- **Documentation**: Fixed CHANGELOG.md version links (added missing 1.4.2, 1.4.3 entries).
- **Maintenance**: Cleaned up `.gitignore` by removing redundant log file entries.

## [1.4.3] - 2026-02-03

### Added
- **Documentation**: Added Antigravity Awesome Skills to optional repositories.
- **Offline**: Improved offline mode to properly short-circuit network requests in SkillHub client.

### Changed
- **Serve**: Changed default port to `8125` to match documentation and prevent automation regressions.
- **Security**: Reduced false positives for HTTP links in security scanner (only warns for non-localhost/non-private IPs).

## [1.4.2] - 2026-02-03

### Fixed
- **Documentation**: Fixed incorrect release badge and download links in README.md and README_zh.md (was pointing to wrong repository).
- **CI**: Fixed Codecov upload condition in test.yml (go-version 1.22 → 1.24).
- **Documentation**: Fixed malformed YAML frontmatter example in SPEC.md.

## [1.4.1] - 2026-02-01

### Fixed
- **Config**: Corrected repository URLs and CI configuration.

## [1.4.0] - 2026-01-31

### Fixed
- **Monorepo Support**: Fixed `ask repo sync` failing to retrieve star counts for repositories configured with subpaths (e.g., `owner/repo/path/to/skills`).
- **URL Parsing**: Improved robustness of GitHub URL parsing for various formats.
- **Build**: Fixed compilation error in `server` package initialization.
- **Web UI**: Updated server initialization to include version information.

## [1.3.3] - 2026-01-30

### Fixed
- **Desktop**: Fixed "Failed to update project root" error in settings by properly handling configuration context switching.
- **Linting**: Fixed various lint errors in filesystem, installer, and completion packages.

## [1.3.2] - 2026-01-30

### Fixed
- **Build**: Updated GoReleaser config to use `brews` instead of `homebrew_casks` for correct Formula generation.
- **CI**: Updated `release.yml` to use `libwebkit2gtk-4.1-dev` for compatibility with Ubuntu 24.04 (Noble).

## [1.3.1] - 2026-01-30

### Fixed
- **Web UI**: Fixed missing icons in Repositories view by correctly prioritizing GitHub URLs for avatar generation.
- **Server**: Fixed unused variable lint error in server code.

## [1.3.0] - 2026-01-30

### Added
- **Desktop**: Added desktop app support with Wails framework.

### Fixed
- **Build**: Fixed GoReleaser v2 deprecation and independent desktop builds.
- **Windows**: Fixed cross-platform build for Windows (Setpgid/SIGTERM).

## [1.2.0] - 2026-01-29

### Added
- **Web UI**: Added web-based UI for skill management via `ask serve`.
- **Install**: Added installation support for Windows and Linux.
- **Agents**: Added CodeBuddy agent support.

## [1.1.3] - 2026-01-26

### Added
- **Security Report Improvements**:
    - **Report Completeness**: HTML reports now list all scanned modules, including "safe" ones, providing a complete audit trail.
    - **Enhanced Visualization**: Clean modules are styled with a light green background and "Safe" badge for quick identification.
    - **Optimized Sorting**: Modules are now sorted by risk level (Critical -> Warning -> Info -> Clean) to prioritize attention on issues.

## [1.1.2] - 2026-01-26

### Added
- **Repo Sync**: Added `--sync` flag to `ask repo add` command for immediate synchronization.
- **Fuzzy Matching**: Enhanced `ask repo list` to support fuzzy matching by URL or `owner/repo` pattern.

### Changed
- **Case Sensitivity**: Fixed an issue where `cmd_test.go` failed due to case sensitivity of agent names.
- **Documentation**: Updated `README.md` and `README_zh.md` to clarify repository sync behavior.

## [1.1.1] - 2026-01-26

### Fixed
- **Repo**: Improved repo list fuzzy matching.
- **Docs**: Updated documentation with correct Go version and synced with v1.1.0 changes.

## [1.1.0] - 2026-01-26

### Added
- **Enhanced Security Reports**: 
    - Generated HTML reports now include collapsible Module/Severity sections for better navigation.
    - Added comprehensive Overview dashboard with severity distribution charts.
    - Improved report header with "by ASK" attribution and precise timestamp.
    - Path display optimization: Reports now intelligently show paths (e.g., `~/Projects/...`) instead of just `.` or full absolute paths.
- **Batch Scanning**: Support for batch security scanning of multiple repositories.
- **Documentation**: Added "Security Reports" section to `README.md` and `README_zh.md` with links to live samples.

### Changed
- Refined HTML report CSS for better readability and interactivity.
- Defaulted findings groups to collapsed state for cleaner initial view.

## [1.0.0] - 2026-01-25

### Added
- **Security Checks**: New `ask check` command to scan skills for secrets, dangerous commands, and suspicious files.
- **Values Reports**: Generate detailed security reports in Markdown, HTML, or JSON with `ask check -o <file>`.
- **Entropy Analysis**: Smart secret detection using Shannon entropy to reduce false positives.

## [1.0.0-rc2] - 2026-01-25

### Added
- **Docker-Style Aliases**: New top-level commands `ask install`, `ask search`, `ask list` for faster access.
- **Install Aliases**: `ask add` (and `ask i`) supported as aliases for `install`.
- **Smart Sync**: `ask search` now automatically initializes the local cache if empty (Lazy Init) and updates it in the background if stale (> 3 days).
- **Auto-Caching on Install**: Installation of a skill from an uncached repository now triggers a background sync.
- **Local Install Optimization**: Installing a skill that exists in the local cache now performs a fast file copy instead of a git clone.
- **Testing**: Added comprehensive unit tests for CLI commands.

### Fixed
- **Panic on Single-Word Install**: Fixed critical panic when using `ask install <name>` with a single word argument.
- **Uninstall Alias**: Added missing top-level `ask uninstall` alias (previously only `ask skill uninstall` worked).
- **Documentation**: Removed invalid `skillhub/skills` repository example and clarified `mcp-builder` installation.
- **Input Validation**: Added input length limits and stricter validation to prevent empty skill name installations from malformed inputs.
- **Robustness**: Improved re-installation check safety.
- **Robust Installation**: Fixed issue where `ask skill install Source/Skill` would fail if the local cache was empty/missing.
- **Index Reliability**: Fixed a bug where repository URLs were not being persisted to `index.json`.

### Changed
- **Repository Naming**: Local cache directories now use the user-configured repository name (e.g. `anthropics`).
- **Improved UX**: Reduced verbosity of installation commands.
- **Search UI**: Removed `local:` prefix from search results.
- **Documentation**: Updated English and Chinese READMEs with new alias usage.

## [1.0.0-rc1] - 2026-01-24

### Added
- **Initial Release Candidate**: First RC for v1.0.0 with core functionality stabilized.
- **Skill Management**: `ask skill install`, `ask skill search`, `ask skill list` commands.
- **Repository System**: Multi-source repository configuration and caching.

## [0.9.0] - 2026-01-21

### Changed
- **Config Tests**: Fixed and updated `internal/config` tests to align with default repository configuration.
- **Code Quality**: Resolved linter warnings including `io/ioutil` deprecation and unhandled errors.
- **Stability**: general improvements and test coverage updates.

## [0.8.0] - 2026-01-19

### Added
- **SkillHub Integration**: Added support for searching and installing skills from [SkillHub.club](https://www.skillhub.club).
- **Slug Resolution**: intelligent resolution of SkillHub slugs to GitHub install URLs.

## [0.7.6] - 2026-01-19

### Changed
- **Skill Discovery**: Now uses `git clone` for skill discovery from configured repositories, eliminating the need for GitHub tokens for public repositories and avoiding API rate limits.

## [0.7.5] - 2026-01-19

### Added
- **Vercel Skills**: Added `vercel-labs/agent-skills` to default repositories
- **Documentation**: Added CLI demo screenshot, sorted skill sources alphabetically

## [0.7.4] - 2026-01-19

### Added
- **Composio Skills**: Added `ComposioHQ/awesome-claude-skills` to default repositories as `composio`
- **Documentation**: Updated skill sources documentation to include Composio

## [0.7.3] - 2026-01-19

### Added
- **Bulk Skill Installation**: `ask skill install <repo>` now installs all skills from the repository (e.g. `ask skill install superpowers`)
- **MATLAB Skills**: Added official `matlab` repository to default skill sources
- **Documentation**: Added detailed install path documentation for different agents (`.claude`, `.cursor`, etc.) in `README.md` and `README_zh.md`

### Fixed
- Fixed specific config URL handling in `ask skill install` matching logic

## [0.7.2] - 2026-01-17

### Added
- `ask skills` command alias
- GitHub token authentication support (`GITHUB_TOKEN` or `GH_TOKEN`) to avoid rate limit errors

## [0.7.1] - 2026-01-17

### Fixed
- Fixed GoReleaser config to place Homebrew formula in `Formula/` directory

## [0.7.0] - 2026-01-17

### Fixed
- Homebrew formula now uses pre-compiled binaries instead of source compilation
- Users no longer need Go installed to install via Homebrew

## [0.6.1] - 2026-01-16

### Fixed
- Fixed GitHub Actions release workflow to use `GH_PAT` for Homebrew tap updates

## [0.6.0] - 2026-01-16

### Added
- `ask repo list [name]` command to inspect repository skills
- Shell completion support for bash, zsh, fish, and powershell
- Comprehensive test coverage for `internal/git`, `internal/skill`, `internal/deps`, and `internal/ui` packages
- CI/CD quality gates: linting, test coverage reporting, and security scanning
- Documentation: troubleshooting guide and architecture diagrams
- Git author extraction from git config for `ask skill create` command

### Changed
- `ask repo list` now supports optional arguments to list skills in a specific repository
- Enhanced command help text with practical examples
- Improved error messages with actionable suggestions

## [0.5.0] - 2026-01-16

### Added
- **Multi-Tool Support** (`--agent` / `-a` flag)
  - Automatically detects and installs skills for: Claude Code, Cursor, OpenAI Codex, OpenCode
  - Supports installing to multiple agents simultaneously
- **Global Installation Support** (`--global` / `-g` flag)
  - Install skills globally to `~/.ask/skills/` for sharing across all projects
  - Global configuration stored in `~/.ask/config.yaml`
  - Global lock file at `~/.ask/ask.lock`
  - `ask skill list --all` to show both project and global skills
- All skill commands now support `--global` flag: `install`, `uninstall`, `list`, `update`, `outdated`, `info`

### Changed
- Skill commands now display installation scope (project/global) in output messages

## [0.4.0] - 2026-01-15

### Added
- Offline Mode (`--offline` flag)
- `ask benchmark` command
- Search caching for offline support

### Changed
- `install` and `outdated` commands respect offline mode

## [0.2.0] - 2026-01-15

### Added
- Skill commands moved to `ask skill` subcommand for better organization
- New default repositories: OpenAI, GitHub Copilot skills
- `ask skill outdated` command to check for available updates
- `ask skill update` command to update skills to latest versions
- `ask skill create` command to generate skill templates
- Version locking support with `ask.lock` file
- Git sparse checkout optimization for faster skill installation
- Search result caching for improved performance
- Progress bars for long-running operations
- Configurable skills directory (default: `.agent/skills/`)

### Changed
- CLI restructure: all skill operations now under `ask skill` parent command
- Skills installation path changed from `./skills/` to `.agent/skills/`
- Default repositories expanded to include community, Anthropic, MCP, Scientific, Superpowers, and OpenAI sources

### Fixed
- Uninstall command now properly removes skills from both filesystem and config
- Same-name skills from different sources are now properly distinguished
- Repository management commands (`ask repo add/list/remove`) now work correctly

## [0.1.0] - 2026-01-15

### Added
- Initial release of ASK (Agent Skills Kit)
- Basic skill management: search, install, uninstall, list, info
- Multi-source skill discovery (GitHub topics and directories)
- Project initialization with `ask init`
- Repository management with `ask repo` commands
- Configuration file support (`ask.yaml`)
- Default repositories: Community, Anthropic, MCP-Servers, Scientific, Superpowers

[Unreleased]: https://github.com/yeasy/ask/compare/v1.16.2...HEAD
[1.16.2]: https://github.com/yeasy/ask/compare/v1.16.1...v1.16.2
[1.16.1]: https://github.com/yeasy/ask/compare/v1.16.0...v1.16.1
[1.16.0]: https://github.com/yeasy/ask/compare/v1.15.0...v1.16.0
[1.15.0]: https://github.com/yeasy/ask/compare/v1.14.0...v1.15.0
[1.14.0]: https://github.com/yeasy/ask/compare/v1.13.0...v1.14.0
[1.13.0]: https://github.com/yeasy/ask/compare/v1.12.4...v1.13.0
[1.12.4]: https://github.com/yeasy/ask/compare/v1.12.3...v1.12.4
[1.12.3]: https://github.com/yeasy/ask/compare/v1.12.2...v1.12.3
[1.12.2]: https://github.com/yeasy/ask/compare/v1.12.1...v1.12.2
[1.12.1]: https://github.com/yeasy/ask/compare/v1.12.0...v1.12.1
[1.12.0]: https://github.com/yeasy/ask/compare/v1.11.0...v1.12.0
[1.11.0]: https://github.com/yeasy/ask/compare/v1.10.0...v1.11.0
[1.10.0]: https://github.com/yeasy/ask/compare/v1.9.9...v1.10.0
[1.9.9]: https://github.com/yeasy/ask/compare/v1.9.8...v1.9.9
[1.9.8]: https://github.com/yeasy/ask/compare/v1.9.7...v1.9.8
[1.9.7]: https://github.com/yeasy/ask/compare/v1.9.6...v1.9.7
[1.9.6]: https://github.com/yeasy/ask/compare/v1.9.5...v1.9.6
[1.9.5]: https://github.com/yeasy/ask/compare/v1.9.4...v1.9.5
[1.9.4]: https://github.com/yeasy/ask/compare/v1.9.3...v1.9.4
[1.9.3]: https://github.com/yeasy/ask/compare/v1.9.2...v1.9.3
[1.9.2]: https://github.com/yeasy/ask/compare/v1.9.1...v1.9.2
[1.9.1]: https://github.com/yeasy/ask/compare/v1.9.0...v1.9.1
[1.9.0]: https://github.com/yeasy/ask/compare/v1.8.1...v1.9.0
[1.8.1]: https://github.com/yeasy/ask/compare/v1.8.0...v1.8.1
[1.8.0]: https://github.com/yeasy/ask/compare/v1.7.9...v1.8.0
[1.7.9]: https://github.com/yeasy/ask/compare/v1.7.8...v1.7.9
[1.7.8]: https://github.com/yeasy/ask/compare/v1.7.7...v1.7.8
[1.7.7]: https://github.com/yeasy/ask/compare/v1.7.6...v1.7.7
[1.7.6]: https://github.com/yeasy/ask/compare/v1.7.5...v1.7.6
[1.7.5]: https://github.com/yeasy/ask/compare/v1.7.4...v1.7.5
[1.7.4]: https://github.com/yeasy/ask/compare/v1.7.3...v1.7.4
[1.7.3]: https://github.com/yeasy/ask/compare/v1.7.2...v1.7.3
[1.7.2]: https://github.com/yeasy/ask/compare/v1.7.1...v1.7.2
[1.7.1]: https://github.com/yeasy/ask/compare/v1.7.0...v1.7.1
[1.7.0]: https://github.com/yeasy/ask/compare/v1.6.5...v1.7.0
[1.6.5]: https://github.com/yeasy/ask/compare/v1.6.4...v1.6.5
[1.6.4]: https://github.com/yeasy/ask/compare/v1.6.3...v1.6.4
[1.6.3]: https://github.com/yeasy/ask/compare/v1.6.2...v1.6.3
[1.6.2]: https://github.com/yeasy/ask/compare/v1.6.1...v1.6.2
[1.6.1]: https://github.com/yeasy/ask/compare/v1.6.0...v1.6.1
[1.6.0]: https://github.com/yeasy/ask/compare/v1.5.1...v1.6.0
[1.5.1]: https://github.com/yeasy/ask/compare/v1.5.0...v1.5.1
[1.5.0]: https://github.com/yeasy/ask/compare/v1.4.3...v1.5.0
[1.4.3]: https://github.com/yeasy/ask/compare/v1.4.2...v1.4.3
[1.4.2]: https://github.com/yeasy/ask/compare/v1.4.1...v1.4.2
[1.4.1]: https://github.com/yeasy/ask/compare/v1.4.0...v1.4.1
[1.4.0]: https://github.com/yeasy/ask/compare/v1.3.3...v1.4.0
[1.3.3]: https://github.com/yeasy/ask/compare/v1.3.2...v1.3.3
[1.3.2]: https://github.com/yeasy/ask/compare/v1.3.1...v1.3.2
[1.3.1]: https://github.com/yeasy/ask/compare/v1.3.0...v1.3.1
[1.3.0]: https://github.com/yeasy/ask/compare/v1.2.0...v1.3.0
[1.2.0]: https://github.com/yeasy/ask/compare/v1.1.3...v1.2.0
[1.1.3]: https://github.com/yeasy/ask/compare/v1.1.2...v1.1.3
[1.1.2]: https://github.com/yeasy/ask/compare/v1.1.1...v1.1.2
[1.1.1]: https://github.com/yeasy/ask/compare/v1.1.0...v1.1.1
[1.1.0]: https://github.com/yeasy/ask/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/yeasy/ask/compare/v1.0.0-rc2...v1.0.0
[1.0.0-rc2]: https://github.com/yeasy/ask/compare/v1.0.0-rc1...v1.0.0-rc2
[1.0.0-rc1]: https://github.com/yeasy/ask/compare/v0.9.0...v1.0.0-rc1
[0.9.0]: https://github.com/yeasy/ask/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/yeasy/ask/compare/v0.7.6...v0.8.0
[0.7.6]: https://github.com/yeasy/ask/compare/v0.7.5...v0.7.6
[0.7.5]: https://github.com/yeasy/ask/compare/v0.7.4...v0.7.5
[0.7.4]: https://github.com/yeasy/ask/compare/v0.7.3...v0.7.4
[0.7.3]: https://github.com/yeasy/ask/compare/v0.7.2...v0.7.3
[0.7.2]: https://github.com/yeasy/ask/compare/v0.7.1...v0.7.2
[0.7.1]: https://github.com/yeasy/ask/compare/v0.7.0...v0.7.1
[0.7.0]: https://github.com/yeasy/ask/compare/v0.6.1...v0.7.0
[0.6.1]: https://github.com/yeasy/ask/compare/v0.6.0...v0.6.1
[0.6.0]: https://github.com/yeasy/ask/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/yeasy/ask/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/yeasy/ask/compare/v0.2.0...v0.4.0
[0.2.0]: https://github.com/yeasy/ask/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/yeasy/ask/releases/tag/v0.1.0
