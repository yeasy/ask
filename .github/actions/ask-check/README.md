# ASK Security Check Action

Scan agent skills for security issues using [ASK](https://github.com/yeasy/ask) in your GitHub Actions workflows.

Detects hardcoded secrets, dangerous commands, network activity, and other security risks in AI agent skill files. Results can be uploaded to GitHub Code Scanning for inline annotations on pull requests.

## Quick Start

```yaml
- uses: yeasy/ask/.github/actions/ask-check@main
```

This will scan the repository root, write `ask-check-results.sarif`, upload it to GitHub Code Scanning, and fail the job if any finding is at or above `warning` severity.

The action runs on Linux and macOS runners (x64 and ARM64). It downloads the ASK release archive for the runner's platform and verifies it against the release's `checksums.txt` before use.

## Usage Examples

### Basic — scan on every push

```yaml
name: Skill Security
on: [push, pull_request]

jobs:
  security:
    runs-on: ubuntu-latest
    permissions:
      security-events: write  # Required for Code Scanning upload
    steps:
      - uses: actions/checkout@v7
      - uses: yeasy/ask/.github/actions/ask-check@main
```

### Scan a specific directory

```yaml
- uses: yeasy/ask/.github/actions/ask-check@main
  with:
    path: './skills'
    severity: 'critical'
```

### JSON report without Code Scanning

```yaml
- uses: yeasy/ask/.github/actions/ask-check@main
  with:
    format: 'json'
    output: 'security-report.json'
    upload-sarif: 'false'
```

### Pin to a specific ASK version

```yaml
- uses: yeasy/ask/.github/actions/ask-check@main
  with:
    version: 'v1.15.0'
```

### Use findings count in later steps

```yaml
- uses: yeasy/ask/.github/actions/ask-check@main
  id: scan
  with:
    fail-on-findings: 'false'

- run: echo "Found ${{ steps.scan.outputs.findings-count }} issues"
```

## Show the Result in Your README

Put the scan in its own workflow file named `ASK Security Check`, for example `.github/workflows/ask-check.yml`:

```yaml
name: ASK Security Check
on:
  push:
    branches: [main]
  pull_request:

jobs:
  scan:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      security-events: write
    steps:
      - uses: actions/checkout@v7
      - uses: yeasy/ask/.github/actions/ask-check@main
```

Then add the badge, replacing `OWNER/REPO`. GitHub updates it after each run, so it shows "failing" when the scan finds a problem:

```markdown
[![ASK Security Check](https://github.com/OWNER/REPO/actions/workflows/ask-check.yml/badge.svg?branch=main)](https://github.com/OWNER/REPO/actions/workflows/ask-check.yml)
```

## Inputs

| Input | Description | Default |
|-------|-------------|---------|
| `path` | Path to skill or project directory | `.` |
| `severity` | Minimum severity: `info`, `warning`, `critical` | `warning` |
| `format` | Report format: `console`, `sarif`, `json`, `html`, `markdown` | `sarif` |
| `output` | Report file path (ignored for `console`, which prints to the job log) | `ask-check-results.<ext>` |
| `version` | ASK release to install, e.g. `v1.12.4` (needs v1.12.0 or newer) | `latest` |
| `upload-sarif` | Upload SARIF to GitHub Code Scanning (`sarif` format only) | `true` |
| `fail-on-findings` | Fail if any finding is at or above `severity` | `true` |
| `config` | Trusted `.askcheck.yaml` passed as `--config` (may suppress CRITICAL findings) | `""` |

## Outputs

| Output | Description |
|--------|-------------|
| `findings-count` | Number of unsuppressed findings at or above `severity` |
| `critical-count` | Number of unsuppressed critical findings |
| `report-path` | Path to the generated report (empty for `console`) |

The counts are always computed from a SARIF report, whatever `format` is chosen; suppressed results (listed in SARIF with a `suppressions` entry) are not counted. The action fails regardless of `fail-on-findings` if `ask check` itself errors, for example when `path` does not exist.

## Suppressions in CI

The action runs `ask check --ci`, so:

- a `.askcheck.yaml` in the scanned project root may suppress INFO and WARNING findings, never CRITICAL ones;
- inline `ask:ignore` comments are **not** honoured unless a fully trusted config enables them;
- to suppress CRITICAL findings or enable inline comments (`allow_inline_ignore: true`), pass a fully trusted config with the `config` input:

```yaml
- uses: yeasy/ask/.github/actions/ask-check@main
  with:
    config: '.github/askcheck.yaml'
```

Exit code 2 from `ask check` (unreadable files, an incomplete scan, a usage error) always fails the action, even with `fail-on-findings: false`.

See the [suppression model](../../../docs/security-rules.md#suppressing-findings) and the [rule reference](../../../docs/security-rules.md).

## Permissions

To upload SARIF results to GitHub Code Scanning, add:

```yaml
permissions:
  contents: read
  security-events: write
```

Pull requests from forks never receive `security-events: write`; the upload is then skipped with a warning, and the scan result is still enforced.

## License

Same as [ASK](https://github.com/yeasy/ask): MIT.
