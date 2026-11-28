BINARY_NAME := ask

# Pinned tool versions. CI runs these same targets, so bumping a version here
# updates local runs and CI together. GOLANGCI_LINT_VERSION must match the
# `version:` given to golangci-lint-action in .github/workflows/ci.yml.
GOLANGCI_LINT_VERSION := v2.15.0
GOVULNCHECK_VERSION   := v1.10.0
GOSEC_VERSION         := v2.30.0

# Keep in sync with the `builds` section of .goreleaser.yaml.
# The version string is the `Version` constant in cmd/root.go.
GO_BUILD_FLAGS := -trimpath
GO_LDFLAGS     := -s -w

# gosec rules excluded because they fire only on patterns already hardened and
# audited in this repo (keeping them would make the gate permanently red):
#   G204 - subprocess: argv form only, no shell, `--` separators, HTTPS/ref validation
#   G301 - MkdirAll 0755: conventional for a per-user CLI's config/skill dirs
#   G304 - file open from variable: guarded by sanitizeAndRestrictPath + symlink checks
#   G306 - WriteFile 0644/0755: intentionally readable scaffolding/example files
#   G703 - path taint: same path-sandboxing guards as G304
#   G706 - log of skillName: already newline-validated by validateSkillName
GOSEC_EXCLUDE := G204,G301,G304,G306,G703,G706

# JavaScript served by the web UI / desktop app; syntax-checked by `check-js`.
WEB_JS = $(shell find internal/server/web -name '*.js' -type f)

.PHONY: all build build-desktop install-wails check-wails test coverage \
	clean run deps fmt vet tidy-check lint vuln sec check-js ci install setup-hooks

all: test build

setup-hooks:
	git config core.hooksPath .githooks
	@echo "Git hooks installed from .githooks/"

build:
	go build $(GO_BUILD_FLAGS) -ldflags "$(GO_LDFLAGS)" -o $(BINARY_NAME) .

# The wails CLI is installed at the same version as the wails/v2 module in
# go.mod, so the CLI and the library it drives never drift apart.
WAILS_VERSION = $(shell go list -m -f '{{.Version}}' github.com/wailsapp/wails/v2)

build-desktop: check-wails
	@echo "Building desktop application..."
	wails build -tags desktop

install-wails:
	@echo "Installing Wails $(WAILS_VERSION)..."
	go install github.com/wailsapp/wails/v2/cmd/wails@$(WAILS_VERSION)

check-wails:
	@command -v wails > /dev/null || (echo "Wails not found. Please run 'make install-wails'" && exit 1)

test:
	go test -race ./...

coverage:
	go test -race -coverprofile=coverage.out -covermode=atomic ./...
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report generated: coverage.html"

clean:
	go clean
	rm -f $(BINARY_NAME)
	rm -f coverage.out coverage.html
	rm -rf build/bin/ dist/

run:
	go run .

deps:
	go mod download

fmt:
	go fmt ./...

vet:
	go vet ./...

tidy-check:
	go mod tidy -diff

lint:
	@command -v golangci-lint > /dev/null || (echo "golangci-lint not found. Install $(GOLANGCI_LINT_VERSION): https://golangci-lint.run/welcome/install/" && exit 1)
	golangci-lint run ./...

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

sec:
	go run github.com/securego/gosec/v2/cmd/gosec@$(GOSEC_VERSION) -exclude=$(GOSEC_EXCLUDE) -exclude-dir=.agent -exclude-dir=.claude ./...

check-js:
	@command -v node > /dev/null || (echo "node not found; it is required to syntax-check the web UI JavaScript" && exit 1)
	@status=0; for f in $(WEB_JS); do node --check "$$f" || status=1; done; \
	if [ $$status -eq 0 ]; then echo "JavaScript syntax OK ($(words $(WEB_JS)) files)"; fi; \
	exit $$status

# Everything CI checks, runnable locally before pushing.
ci: tidy-check lint test vuln check-js

install:
	go install
