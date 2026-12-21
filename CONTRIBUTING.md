# Contributing to ASK (Agent Skills Kit)

Thank you for your interest in contributing to ASK! This document provides guidelines and instructions for contributing.

## Table of Contents

- [Code of Conduct](#code-of-conduct)
- [Getting Started](#getting-started)
- [Development Setup](#development-setup)
- [Making Changes](#making-changes)
- [Testing](#testing)
- [Submitting Changes](#submitting-changes)
- [Style Guide](#style-guide)
- [Releasing](#releasing)

## Code of Conduct

By participating in this project, you agree to maintain a respectful and inclusive environment for all contributors.

## Getting Started

### Prerequisites

- Go 1.26 or higher (`go.mod` pins the go1.27.5 toolchain, which `go` downloads automatically)
- Git
- A GitHub account
- Optional, for the full local CI run: [golangci-lint](https://golangci-lint.run/welcome/install/) at the version in the `Makefile` (`GOLANGCI_LINT_VERSION`) and Node.js (for `make check-js`)

### Development Setup

1. **Fork the repository**
   ```bash
   # Fork on GitHub, then clone your fork
   git clone https://github.com/YOUR_USERNAME/ask.git
   cd ask
   ```

2. **Install dependencies**
   ```bash
   go mod download
   ```

3. **Install the git hooks**
   ```bash
   make setup-hooks   # git config core.hooksPath .githooks
   ```
   The pre-commit hook checks `gofmt` on tracked Go files, runs `go vet`, `golangci-lint` (if installed) and the tests.

4. **Build the project**
   ```bash
   make build
   ```

5. **Run tests**
   ```bash
   make test          # go test -race ./...
   ```

6. **Verify everything works**
   ```bash
   ./ask --help
   ```

### Make Targets

| Target | What it does |
| :--- | :--- |
| `make build` | Build `./ask` with `-trimpath -ldflags "-s -w"` (same flags as releases) |
| `make test` / `make coverage` | Tests with the race detector / plus an HTML coverage report |
| `make lint` | `golangci-lint` (pinned version, includes the gofmt formatter) |
| `make vuln` | `govulncheck` (pinned) |
| `make sec` | `gosec` (pinned, with the audited exclusions documented in the `Makefile`) |
| `make check-js` | `node --check` on the web UI JavaScript |
| `make tidy-check` | Fails if `go.mod`/`go.sum` are not tidy |
| `make ci` | Everything CI enforces: `tidy-check lint test vuln check-js` |
| `make build-desktop` | Desktop app (run `make install-wails` first) |

## Making Changes

### Branch Naming

Use descriptive branch names:
- `feature/add-xyz` - for new features
- `fix/issue-123` - for bug fixes
- `docs/update-readme` - for documentation
- `refactor/cleanup-xyz` - for refactoring

### Commit Messages

Follow the [Conventional Commits](https://www.conventionalcommits.org/) specification:

```
<type>(<scope>): <description>

[optional body]

[optional footer]
```

**Types:**
- `feat`: New feature
- `fix`: Bug fix
- `docs`: Documentation changes
- `test`: Adding or updating tests
- `refactor`: Code refactoring
- `chore`: Maintenance tasks
- `ci`: CI/CD changes

**Examples:**
```bash
feat(search): add regex support for skill search
fix(install): handle network timeout gracefully
docs: update installation guide for Windows
test: add integration tests for repo commands
```

## Testing

### Running Tests

```bash
# Run all tests (with the race detector, as CI does)
make test

# Run tests with coverage (writes coverage.html)
make coverage

# Run specific package tests
go test ./internal/config -v

# Run individual test
go test ./internal/config -run TestDefaultConfig -v
```

Each platform reports Go statement coverage in the GitHub Actions run summary. Download the `coverage` artifact within seven days to open the Ubuntu report (`coverage.html`) or inspect the raw profile (`coverage.out`).

### Writing Tests

- Place test files next to the code they test (`filename_test.go`)
- Use table-driven tests where appropriate
- Aim for at least 60% code coverage
- Test both success and error cases
- The repository enforces LF line endings (`.gitattributes`); tests must pass on Linux, macOS and Windows
- Never hit the network in unit tests: use `internal/git/gittest` for local git repositories and `httptest` servers for GitHub/SkillHub (live tests are opt-in via `ASK_LIVE_TESTS`)
- When adding or changing a scanner rule, add true- and false-positive cases to `internal/skill/rules_test.go` and update `docs/security-rules.md` and `docs/security-rules_zh.md`

**Example:**
```go
func TestSkillInstall(t *testing.T) {
    tests := []struct {
        name    string
        skill   string
        wantErr bool
    }{
        {"valid skill", "browser-use", false},
        {"invalid skill", "", true},
    }
    
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            err := installSkill(tt.skill)
            if (err != nil) != tt.wantErr {
                t.Errorf("installSkill() error = %v, wantErr %v", err, tt.wantErr)
            }
        })
    }
}
```

### Test Requirements

All PRs must:
- Include tests for new features
- Maintain or improve code coverage
- Pass `make ci` (CI also runs the tests on Ubuntu, macOS and Windows, plus `make vuln` and `make sec`)

## Submitting Changes

### Pull Request Process

1. **Update your fork**
   ```bash
   git checkout main
   git pull upstream main
   git push origin main
   ```

2. **Create a feature branch**
   ```bash
   git checkout -b feature/your-feature-name
   ```

3. **Make your changes**
   - Write clean, readable code
   - Add tests
   - Update documentation

4. **Commit your changes**
   ```bash
   git add .
   git commit -m "feat: your feature description"
   ```

5. **Push to your fork**
   ```bash
   git push origin feature/your-feature-name
   ```

6. **Create a Pull Request**
   - Go to the [ASK repository](https://github.com/yeasy/ask)
   - Click "New Pull Request"
   - Select your branch
   - Fill in the PR template
   - Link related issues

### PR Checklist

Before submitting, ensure:
- [ ] Code builds successfully (`make build`)
- [ ] `make ci` passes (tidy, lint, race tests, govulncheck, JavaScript check)
- [ ] Code is formatted (`make fmt`)
- [ ] Documentation is updated in both English and Chinese (`*_zh.md`) if needed
- [ ] CHANGELOG.md is updated (if applicable)
- [ ] Commit messages follow convention
- [ ] Branch is up-to-date with main

## Style Guide

### Go Code Style

Follow the official [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments).

**Key points:**
- Use `gofmt` for formatting
- Use meaningful variable names
- Add comments for exported functions
- Keep functions small and focused
- Handle errors explicitly
- Use early returns to reduce nesting

**Example:**
```go
// SearchSkills searches for skills matching the given keyword across all sources.
// Returns a slice of skills or an error if the search fails.
func SearchSkills(keyword string) ([]Skill, error) {
    if keyword == "" {
        return nil, fmt.Errorf("keyword cannot be empty")
    }
    
    // Search logic here...
    
    return skills, nil
}
```

### File Organization

```
ask/
├── cmd/                 # Command implementations
│   ├── root.go         # Root command
│   ├── skill.go        # Skill subcommand
│   └── *.go            # Other commands
├── internal/           # Private packages
│   ├── app/            # Wails desktop app glue (desktop build tag)
│   ├── cache/          # API cache and repository clone cache/index
│   ├── config/         # ask.yaml, ask.lock (v1/v2), agents, enterprise policy
│   ├── filesystem/     # Content hashing, file locks, atomic directory swaps
│   ├── git/            # Hardened git runner (exact-commit sparse fetches)
│   ├── github/         # Source spec parsing, GitHub API client, token resolution
│   ├── installer/      # Install pipeline and update checks
│   ├── repository/     # Source resolver, repository and registry fetching
│   ├── server/         # HTTP server and embedded web UI
│   ├── service/        # Background service process management
│   ├── skill/          # SKILL.md parsing, scanner rules, trust score, reports
│   ├── skillhub/       # SkillHub registry client
│   └── ui/             # Terminal UI helpers and output sanitization
├── docs/               # Documentation
└── main.go             # Entry point
```

### Documentation

- Update README.md and README_zh.md for user-facing changes
- Update docs/ for detailed guides, keeping each `*.md` and its `*_zh.md` translation in sync
- Add godoc comments for exported functions
- Include examples in documentation

## Releasing

Maintainers release by tagging `main`:

1. Update `Version` in `cmd/root.go` and add the `CHANGELOG.md` entry.
2. Run `make ci` locally, commit, and push to `main`.
3. `git tag -a vX.Y.Z -m "ASK vX.Y.Z" && git push origin vX.Y.Z`.

The release workflow verifies that the tag matches `Version` and runs the tests before anything is published. GoReleaser then publishes the CLI archives, Linux packages, `checksums.txt` and the `ask` Homebrew cask. The desktop apps are built for macOS, Linux and Windows, attached with `ask-desktop-checksums.txt`, and the `ask-desktop` cask is updated.

### Repository secrets

| Secret | Purpose |
|--------|---------|
| `GH_PAT` | Push access to `yeasy/homebrew-tap` (Homebrew casks) |
| `MACOS_CERT_P12`, `MACOS_CERT_PASSWORD`, `MACOS_SIGN_IDENTITY` | Optional, sign the macOS app with a Developer ID Application certificate (base64 `.p12`; identity like `Developer ID Application: Name (TEAMID)`) |
| `NOTARY_KEY`, `NOTARY_KEY_ID`, `NOTARY_ISSUER_ID` | Optional, notarize the signed macOS app (base64 App Store Connect API key `.p8`) |
| `WINDOWS_CERT_PFX`, `WINDOWS_CERT_PASSWORD` | Optional, sign the Windows app (base64 code-signing `.pfx`) |

Without the signing secrets the desktop apps ship unsigned, and the release run shows a notice saying so.

## Getting Help

- **Questions**: Open a [Discussion](https://github.com/yeasy/ask/discussions)
- **Bugs**: Open an [Issue](https://github.com/yeasy/ask/issues)
- **Security**: See [SECURITY.md](SECURITY.md)

## Recognition

Contributors will be acknowledged in:
- Release notes
- Contributors list
- Special mentions for significant contributions

Thank you for contributing to ASK! 🚀
