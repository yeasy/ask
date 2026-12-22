# Skill Sources

ASK searches and installs skills from multiple sources. This document explains how sources work, how to configure them, and how an install argument is turned into an exact source.

---

## Default Sources

ASK comes with six pre-configured sources:

| Name | Type | URL | Description |
| :--- | :--- | :--- | :--- |
| `featured` | registry | `yeasy/awesome-agent-skills/registry/index.json` | Featured skills registry |
| `anthropics` | dir | `anthropics/skills/skills` | Official Anthropic skills |
| `openai` | dir | `openai/skills/skills` | OpenAI official skills |
| `composio` | dir | `ComposioHQ/awesome-claude-skills` | Awesome Claude Skills |
| `vercel` | dir | `vercel-labs/agent-skills` | Vercel AI SDK skills |
| `openclaw` | dir | `openclaw/openclaw/skills` | OpenClaw skills |

---

## Source Types

### Directory Sources (`dir`)

A path inside a Git repository. This is what `ask repo add` creates.

```yaml
repos:
  - name: anthropics
    type: dir
    url: anthropics/skills/skills   # owner/repo[/path]
```

- Cloned once into the local cache (`~/.ask/repos/`) by `ask repo sync`, then searched and resolved offline without API rate limits. Only `SKILL.md` files are downloaded (git 2.35 or later); installing fetches the complete skill
- Nested skills (any directory with a `SKILL.md`) are discovered
- Can be private (`private: true`) or hosted on GitHub Enterprise (`base_url`)

### Registry Sources (`registry`)

A JSON index file listing curated skills with metadata.

```yaml
repos:
  - name: featured
    type: registry
    url: yeasy/awesome-agent-skills/registry/index.json
```

The index is fetched from the repository's `main` or `master` branch.

### Topic Sources (`topic`)

A GitHub search for repositories with a topic tag.

```yaml
repos:
  - name: community
    type: topic
    url: "agent-skill OR topic:agent-skills"
```

Topic searches use the GitHub Search API, which has low rate limits (see [below](#github-api-rate-limits)); results vary in quality.

### SkillHub (`skillhub`)

A `skillhub` source searches [SkillHub](https://www.skillhub.club). Independently of configured sources, a bare skill name that is in neither the local index nor a configured registry may be resolved through SkillHub's API when installing; such installs require confirmation (an interactive prompt or `--yes`), because the name was matched remotely rather than chosen by you.

---

## Adding Custom Sources

```bash
ask repo add my-org/agent-skills                    # named "my-org/agent-skills"
ask repo add https://github.com/my-org/agent-skills # full URLs work too
ask repo add my-org/agent-skills/skills --name team # choose a shorter name
ask repo add my-org/private-skills --private --sync # private, sync now
```

Repositories are named `owner/repo` by default; install their skills with `ask install <name>/<skill>` (for example `ask install team/pdf`). `ask repo add` validates the repository, detects where its skills live and refuses duplicates. You can also edit `ask.yaml` directly:

```yaml
repos:
  - name: team
    type: dir
    url: my-org/agent-skills/skills
```

### Private repositories and GitHub Enterprise

ASK never stores tokens. Provide credentials at runtime:

```bash
export GITHUB_TOKEN=ghp_...        # or GH_TOKEN, ASK_GITHUB_TOKEN, or: gh auth login
ask repo add my-org/private-skills --private

export GH_ENTERPRISE_TOKEN=...     # or: gh auth login --hostname ghe.example.com
export ASK_GIT_HOSTS=ghe.example.com
ask repo add platform/skills --base-url https://ghe.example.com/api/v3
```

`--token` is accepted for a single command but is not saved. Enterprise credentials are sent only to hosts you trust explicitly: a `base_url` in your global `~/.ask/config.yaml`, `ASK_GIT_HOSTS`, or a host typed on the current command line. See [Configuration](configuration.md#environment-variables) for the full rules.

---

## How an Install Argument Is Resolved

Every argument to `ask install` is turned into a canonical source (clone URL, path inside the repository, ref) by one resolver, in this order:

1. **Local directory** — `./path`, `../path`, `~/path` or an absolute path; it must contain `SKILL.md`.
2. **URL** — `https://github.com/owner/repo[.git]`, `…/tree/<ref>/<path>`, `…/blob/<ref>/<path>/SKILL.md`, `git@github.com:owner/repo.git`, `github.com/owner/repo/path`, or another HTTPS Git host.
3. **Configured repository** — `<repo-name>/<skill>[@ref]`, for example `anthropics/pdf`. Repository names are matched exactly (longest name first, since names may contain `/`); the skill is located through the local index or the repository tree.
4. **GitHub path** — `owner/repo[/path][@ref]`.
5. **Bare name** — `<skill>[@ref]`: must match exactly one skill in the local index (`ask repo sync`). Ambiguous names list the candidates. A name missing from the index is looked up in the configured registries, then on SkillHub. A name found only on SkillHub needs confirmation.

A whole configured repository is installed only when the argument is exactly its name or URL (for example `ask install anthropics`), never on a prefix match. What was requested is recorded in `ask.yaml`; the resolved commit and content hash in `ask.lock` (see [Configuration](configuration.md#asklock)).

---

## Viewing and Removing Sources

```bash
ask repo list               # All configured sources
ask repo list <name>        # Skills available in a source
ask repo remove my-team     # Remove a source
```

Removing a built-in default source is remembered in `ask.yaml` (`disabled_default_repos`), so it stays removed. Adding it back under the same name re-enables it, e.g. `ask repo add anthropics/skills/skills --name anthropics`.

---

## Search Priority

`ask search` uses the local cache first (fast, offline) and falls back to querying the sources the cache does not cover live, up to 5 in parallel. If the same skill exists in several sources, each entry shows its source. Run `ask repo sync` to refresh the cache; a cache older than three days is refreshed in the background automatically.

---

## GitHub API Rate Limits

Topic searches use the GitHub Search API and directory listings use the Git Trees API. Unauthenticated requests are heavily rate limited. When a limit is hit, ASK reports it together with the reset time and suggests a fix. To avoid limits:

```bash
export GITHUB_TOKEN=your_token_here   # or: gh auth login
ask repo sync                         # search and resolve from the local cache
```

Results of API calls (including "not found") are cached in `~/.ask/cache/`.
