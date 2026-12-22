# Troubleshooting Guide

This guide helps you resolve common issues when using ASK (Agent Skills Kit). Most error messages name the fix; this page explains the ones you are likely to meet. Start with:

```bash
ask doctor                                   # Configuration, skills, cache, git, agents
ask --log-level debug <command>              # Detailed operational logs
```

## Installation Issues

### Homebrew Installation Fails

**Problem**: `brew install` fails or the command is not found.

```bash
brew tap yeasy/tap
brew update
brew install --cask yeasy/tap/ask
```

If it still fails, download a binary from [Releases](https://github.com/yeasy/ask/releases) or build from source (see [Installation](installation.md)).

### Build from Source Fails

**Problem**: `make build` or `go install` fails with a version error.

ASK requires **Go 1.26 or newer** (`go.mod` declares `go 1.26.0` and pins the go1.27.5 toolchain, which Go downloads automatically when `GOTOOLCHAIN` allows it).

```bash
go version
make clean && go mod download && make build
```

---

## Skill Installation Issues

### "not found in the local index"

**Problem**: `ask install <name>` reports that the skill is not in the local index.

Bare names are resolved from the synced repository cache. Refresh it, find the exact source, or install by explicit path:

```bash
ask repo sync
ask search <name>
ask install anthropics/skills/skills/<name>
```

If the message adds that **SkillHub could not be checked**, the SkillHub service is unavailable. Skills in the local index, configured registries and explicit sources still install normally.

### "skill name … is ambiguous"

The name exists in several repositories. Install one of the listed candidates, e.g. `ask install anthropics/pdf`.

### "was resolved via a remote registry … re-run with --yes"

The name was found only on SkillHub, so ASK asks before installing code you did not name explicitly. Confirm at the prompt, pass `--yes`, or install the printed explicit source instead. Without a terminal (CI), `--yes` is required.

### "… is not a skill: no SKILL.md found"

The target directory has no `SKILL.md`. If it contains skills in subdirectories, the error lists them; install one of those paths instead.

### "already installed" / "a different skill named … is already installed"

Installing the same source and version again is a no-op. A different source or version under the same name is refused so nothing is replaced by accident:

```bash
ask install anthropics/skills/skills/pdf@v2.0.0 --force   # replace it
ask update pdf                                            # or move to the latest version
ask uninstall pdf                                         # or remove it completely first
```

The same applies to a directory in `.agents/skills/` that ASK did not install (or whose `ask.lock` entry was lost).

### "… has local modifications"

The installed files differ from the hash in `ask.lock`, so ASK will not overwrite them: `ask install`, `ask lock-install` and `ask update` report the skill and exit 1 (other skills are still processed). Run `ask skill outdated` to see which skills were modified; use `--force` (`ask lock-install --force`, `ask update --force <skill>`) to discard the changes.

### "… already exists and is a directory …, not a link created by ask"

An agent skills directory (for example `.claude/skills/pdf`) already contains a real file or folder with the skill's name. ASK never replaces something it did not create: move it away, or pass `--force` to replace it with a link to ASK's copy.

### "git 2.25+ is required"

Installing needs git 2.25 or newer; private repositories need 2.31+ (tokens are passed through `GIT_CONFIG_COUNT`, never on the command line). With git older than 2.35 ASK checks out the whole commit instead of only the skill directory, which is correct but slower. Check with `git --version` and `ask doctor`.

### "refusing to uninstall …; nothing was changed"

`ask uninstall` only deletes what ASK created. A folder or link with the skill's name that ASK did not create, a copy whose contents differ from ASK's, or a store copy not recorded in `ask.lock` stops the uninstall before anything is removed. Move those away, or run `ask uninstall <name> --force` to delete them too. To remove only one agent's link, use `ask uninstall <name> --agent <agent>`; agents that read `.agents/skills` directly, such as Codex, have no link of their own, so remove the skill completely instead.

### "… is a symbolic link in the repository"

The requested path is (or is inside) a symlink in the source repository. ASK does not follow repository symlinks, because they could point outside the repository; install the link's target path instead.

### "refusing to install …: trust grade F"

The skill has at least one CRITICAL finding (for example a hard-coded secret or a reverse shell) and is blocked. The installer prints the blocking findings; review them with `ask check --remote owner/repo/path` (or a local path) and [Security Rules](security-rules.md). Only if you trust the code:

```bash
ask install <source> --allow-untrusted
```

A grade below `--min-score` (default D) is refused the same way; lower `--min-score` or pass `--allow-untrusted`. `--skip-score` is a deprecated alias of `--allow-untrusted`.

### A version or tag is not found

ASK fetches exactly the requested tag, branch or commit; a missing ref is an error rather than a silent fallback to the default branch. Check the tag on GitHub and use its exact name: `ask install owner/repo/path@v1.0.0`.

### "integrity check failed"

The files ASK fetched at the locked commit do not match the `integrity` hash in `ask.lock` (for example the upstream history was rewritten). ASK refuses to install. Inspect the source, then re-pin deliberately with `ask install <source> --force`.

### Repository does not exist or is private

```
could not access …: the repository does not exist or is private
```

Check the spelling, then provide credentials for private repositories (ASK never prompts for them):

```bash
gh auth login                     # or: export GITHUB_TOKEN=...
ask install my-org/private-skills/skills/tool
```

### Installation interrupted

Ctrl-C cancels cleanly (exit code 130) and leaves no partial directories. Staging folders left by a killed process (`.agents/skills/.ask-staging`) are cleaned up automatically on a later install.

### "Waiting for another ask process to finish"

Commands that modify `ask.yaml`/`ask.lock` take an inter-process lock under `~/.ask/locks/`. Another ASK command is still running; the command waits up to two minutes. If no other ASK process exists, delete the lock file named in the message.

---

## Lock File Issues

### Restore a project exactly

```bash
ask lock-install          # Fetch the locked commits and verify hashes
ask skill outdated        # See what differs ("modified locally", "missing")
ask lock-install --force  # Discard local modifications and restore the locked files
```

Locally modified skills are reported and kept by a plain `ask lock-install` (it exits non-zero), so edits are never discarded by accident.

### "ask.lock uses the legacy v1 format"

Lock files from releases before v1.12.0 are upgraded automatically: `ask lock-install` (or `ask install`) re-resolves each entry locally and records its commit and integrity hash. Commit the updated `ask.lock`.

### "enterprise policy require_lock …"

The project's `enterprise.require_lock` requires every restored entry to have a pinned `commit` and `integrity`. Reinstall the named skill (`ask install <name> --force`) and commit the updated `ask.lock`. If `ask.lock` is missing entirely, install skills explicitly so they are recorded.

### "parse lock file …" / "uses lock format version …: upgrade ask"

A corrupt lock file is reported, never silently replaced: fix or delete it, then run `ask install`. A lock file from a newer ASK needs an upgraded `ask`.

---

## Search and Repository Issues

### No Results Found

```bash
ask repo list            # Check configured sources
ask repo sync            # Refresh the local cache
ask search <keyword> --remote
```

Every word must appear in the name or description, so try fewer words.

### The Cache Uses Too Much Disk Space

Releases up to 1.14.0 kept full copies of every source in `~/.ask/repos`, over 1 GB with the defaults. Run `ask repo sync` once to replace them with an index of `SKILL.md` files. This needs git 2.35 or later.

A source you removed with `ask repo remove` stays removed (`disabled_default_repos` in `ask.yaml`).

### GitHub API Rate Limit Exceeded

ASK reports the limit together with its reset time. Authenticate, or use the local cache:

```bash
gh auth login            # or: export GITHUB_TOKEN=ghp_...
ask repo sync            # search and resolve offline afterwards
```

Set `ASK_NO_GH_AUTH=1` if you do not want ASK to ask the GitHub CLI for a token.

### "ASK sends credentials only to github.com and to hosts you trust explicitly"

A GitHub Enterprise or other git host needs your token, but it is not trusted. Add it to `ASK_GIT_HOSTS` (e.g. `export ASK_GIT_HOSTS=ghe.example.com`) or configure a repository with that `base_url` in `~/.ask/config.yaml`. Hosts from a project's `ask.yaml` are deliberately not trusted on their own.

### "contains a plaintext access token"

An `ask.yaml` written by an older release still contains a repository `token:`. It is used for this run only and removed the next time ASK saves the file. Revoke the token if the file was ever shared, and use `GITHUB_TOKEN` or `gh auth login` instead.

### Adding a Repository

`ask repo add` accepts `owner/repo`, `owner/repo/path` and full `https://` URLs; the repository is named `owner/repo` unless you pass `--name`. `@version` suffixes are rejected because repositories track their default branch.

---

## Security Check Issues

### `ask check` fails CI unexpectedly

Exit codes: `0` clean, `1` findings at or above the fail threshold, `2` usage error, missing path, no skills found with `--ci`, or an incomplete scan (unreadable content, scan budget, file limit or `--timeout`). Without `--ci` only CRITICAL findings fail; with `--ci`, anything at or above `--severity` (default `warning`) fails. In `--ci`, inline `ask:ignore` comments are ignored unless a fully trusted config sets `allow_inline_ignore: true`, so findings you silenced locally can reappear.

```bash
ask check . --ci --severity critical    # fail only on criticals
ask check . --severity info             # show everything
```

### "no such file or directory … To scan a remote repository, use a URL or --remote"

`ask check` and `ask skill score` never clone a path that does not exist locally. Scan a remote skill explicitly:

```bash
ask check https://github.com/anthropics/skills/tree/main/skills/pdf
ask check --remote anthropics/skills/skills/pdf
```

### Suppressing a false positive

For WARNING and INFO findings, use a `.askcheck.yaml` in the project root or an inline comment (local runs, or `--ci` with `allow_inline_ignore`). CRITICAL findings can only be suppressed by a fully trusted config: `--config <file>` or `~/.ask/askcheck.yaml`. A project config that tries is reported as `CONFIG-PROJECT-RESTRICTED`.

```yaml
# .askcheck.yaml
suppressions:
  - rule: SECRET-GENERIC-TOKEN
    path: "skills/demo/examples/*.py"
    reason: documented dummy credentials
```

```bash
curl -fsSL http://mirror.acme.io/tool.tgz -o tool.tgz   # ask:ignore NET-HTTP mirror without TLS
```

Suppressed findings are still listed. A `.askcheck.yaml` **inside a skill** cannot hide WARNING or CRITICAL findings (`CONFIG-BUNDLED-RESTRICTED`). Custom rule IDs are reported as `CUSTOM-<id>`; a custom rule that reuses a built-in ID is an error in your config (exit 2) and is rejected in a bundled one (`CONFIG-RULE-REJECTED`). See [Security Rules](security-rules.md#suppressing-findings).

### `SCAN-*` findings and exit code 2

`SCAN-UNREADABLE`, `SCAN-BUDGET-EXCEEDED` (more than 64 MiB), `SCAN-FILE-LIMIT` (more than 50,000 files) and `SCAN-INCOMPLETE` (time limit) mean part of the skill could not be reviewed, so the scan fails closed with a CRITICAL finding and exit 2. Make files readable, remove generated files, vendored dependencies or large data, or raise the limit with `--timeout 5m` (`0` disables it). Only a fully trusted config can suppress `SCAN-*` findings.

---

## Web UI and Service Issues

### The browser shows "Open the link printed by ASK"

The web UI only opens through the private login link printed when the server started (`http://127.0.0.1:8125/?token=…`). Copy it from the `ask serve` output, or run `ask service status` for the background service. After a restart the old link is no longer valid; use the new one.

### "Missing or invalid API token. Reload the page to continue."

Each `ask serve` launch generates a new API token. After restarting the server, reload the page. Scripts and other web pages cannot call the API; use the CLI for automation.

### "Invalid Host header"

The UI must be opened through `127.0.0.1`, `localhost` or `[::1]`. Custom host names pointing at the server are rejected to prevent DNS-rebinding attacks.

### Port already in use

`ask serve` exits with an error if the port is taken. Choose another one: `ask serve --port 3000` or `ask service start --port 3000`.

### `ask service start` fails

The service is considered started only when `/healthz` answers from the launched process within 10 seconds. On failure ASK prints the end of `~/.ask/ask.log`; the full log is in that file.

---

## Permission Issues

### Cannot Create .agents Directory

```bash
ls -la .
mkdir -p .agents/skills
```

Avoid running `ask` with `sudo`.

### Cannot Execute Script Files

```bash
chmod +x .agents/skills/<skill>/scripts/*.sh
```

---

## Getting Help

1. **Check existing issues**: https://github.com/yeasy/ask/issues
2. **Search discussions**: https://github.com/yeasy/ask/discussions
3. **Open a new issue** with:
   - ASK version (`ask version`)
   - Operating system
   - Git version (`git --version`)
   - `ask doctor --json` output
   - The complete error message and steps to reproduce

Report security vulnerabilities privately, see [SECURITY.md](../SECURITY.md).

---

## Quick Reference

### Reset a Project

```bash
# Careful: removes installed skills and configuration
rm -rf .agents/skills ask.yaml ask.lock
ask init
```

### Common Workflow

```bash
ask init                          # 1. Initialize
ask search <keyword>              # 2. Find skills
ask check --remote owner/repo/path # 3. Review before installing
ask install <source>              # 4. Install (pinned in ask.lock)
ask list                          # 5. Verify
ask skill outdated && ask update  # 6. Keep up to date
```
