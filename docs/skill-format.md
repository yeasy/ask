# SKILL.md Format

Every skill is a directory with a `SKILL.md` file that describes its purpose. ASK follows the [Agent Skills specification](https://agentskills.io/specification): `ask install` refuses a target without `SKILL.md`, and `ask check` reports format problems.

---

## Basic Structure

A `SKILL.md` file has two parts:
1. **YAML frontmatter** – structured metadata between `---` lines
2. **Markdown body** – the instructions the agent reads

```markdown
---
name: my-skill
description: Extracts tables from PDF invoices and exports them as CSV. Use when the user asks to process invoices.
version: 1.0.0
---

# My Skill

Detailed instructions go here...
```

A UTF-8 byte-order mark and Windows (CRLF) line endings are accepted.

---

## Frontmatter Fields

### Required Fields

| Field | Rules |
| :--- | :--- |
| `name` | 1–64 characters: lowercase letters, digits and single hyphens; no leading or trailing hyphen. Should match the directory name. |
| `description` | 1–1024 characters. Say what the skill does **and when to use it**; agents use it to decide when to load the skill. |

### Optional Fields

| Field | Type | Description |
| :--- | :--- | :--- |
| `version` | string | Semantic version (`1.0.0`, `v1.2.3-rc.1`) |
| `author` | string | Skill author or organization |
| `license` | string | License identifier (e.g. `MIT`) |
| `tags` | list | Searchable tags |
| `compatibility` | string | Environment requirements, at most 500 characters |
| `allowed-tools` | string or list | Tools the skill expects the agent to use, e.g. `Read Grep Bash(git:*)` |
| `metadata` | map | Additional string key/value pairs (nested values are accepted and kept as JSON) |
| `dependencies` | list | Packages or tools the skill needs (informational; shown by `ask skill info`, not installed by ASK) |

---

## Complete Example

````markdown
---
name: browser-use
description: Automates web browsers with Playwright. Use when the user asks to open, read or interact with a web page.
version: 1.2.0
author: browser-use
license: MIT
compatibility: Requires Python 3.10+ and Playwright
tags:
  - browser
  - automation
dependencies:
  - playwright
---

# Browser Use

A skill that enables AI agents to interact with web browsers.

## Setup

```bash
pip install playwright
playwright install chromium
```

## Usage

Explain step by step how the agent should use the scripts in `scripts/`.
````

---

## Validation

`ask check` (and `ask skill test`) validate `SKILL.md`. Problems are reported with category `format`; they affect only the Quality part of the trust score and are never CRITICAL:

| Rule | Severity | When |
| :--- | :--- | :--- |
| [`SKILL-FORMAT-MISSING`](security-rules.md#skill-format-missing) | WARNING | No `SKILL.md`, or it is not a regular file |
| [`SKILL-FORMAT-FRONTMATTER`](security-rules.md#skill-format-frontmatter) | WARNING | Frontmatter missing, unclosed or invalid YAML |
| [`SKILL-FORMAT-NAME`](security-rules.md#skill-format-name) | WARNING / INFO | Name missing or invalid (WARNING); differs from the directory name (INFO) |
| [`SKILL-FORMAT-DESCRIPTION`](security-rules.md#skill-format-description) | WARNING | Description missing or longer than 1024 characters |
| [`SKILL-FORMAT-COMPATIBILITY`](security-rules.md#skill-format-compatibility) | INFO | `compatibility` longer than 500 characters |

The trust score also deducts Quality points for a description shorter than 40 characters, a near-empty body and a missing `version`.

---

## Creating a New Skill

```bash
ask skill create my-new-skill
```

The name must follow the rules above. This creates, in the current directory:

```
my-new-skill/
├── SKILL.md           # Metadata and instructions
├── README.md          # Human-facing documentation
├── prompts/           # Prompt templates (example.md)
├── scripts/           # Helper scripts (hello.sh)
├── references/        # Reference material (ref.md)
├── assets/            # Static assets
├── .env.example       # Environment variables the skill expects
└── .askcheck.yaml     # Bundled scanner config (may only add rules and silence INFO rules)
```

Then run `ask check my-new-skill/` and `ask skill test my-new-skill/`.

---

## Best Practices

1. **Write a useful description**: what the skill does and when to use it, in at least 40 characters.
2. **Use semantic versioning** and tag releases, so users can pin `source@v1.2.0`.
3. **Ship source, not binaries**: compiled files, archives and large blobs cannot be reviewed and are flagged by the scanner.
4. **Never commit secrets**: read credentials from the environment and document them in `.env.example`.
5. **Avoid risky patterns**: `curl | sh`, `sudo`, edits to shell profiles or instructions to skip agent permission prompts all lower the trust score. See [Security Rules](security-rules.md).
