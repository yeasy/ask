package projectguide

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func project(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for path, body := range files {
		file := filepath.Join(dir, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
		require.NoError(t, os.WriteFile(file, []byte(body), 0o600))
	}
	return dir
}

func TestGuideFromProject(t *testing.T) {
	dir := project(t, map[string]string{
		"Makefile":    "test: prepare\n\t@echo private\n\tbuild:\n# lint:\n",
		"cmd/main.go": "", "internal/check.go": "", "go.mod": "module example.com/app\n",
	})
	got, err := Analyze(dir, "en")
	require.NoError(t, err)
	require.False(t, got.Exists)
	require.Equal(t, "AGENTS.md", got.Target)
	require.Contains(t, got.Markdown, "make test")
	require.NotContains(t, got.Markdown, "go test")
	require.NotContains(t, got.Markdown, "make build")
	require.NotContains(t, got.Markdown, "make lint")
	require.NotContains(t, got.Markdown, "private")
	require.Contains(t, got.Markdown, "cmd/")
	require.Contains(t, got.Markdown, "internal/")
	_, err = os.Stat(filepath.Join(dir, got.Target))
	require.ErrorIs(t, err, os.ErrNotExist)
	require.NoError(t, os.WriteFile(filepath.Join(dir, got.Target), []byte(got.Markdown), 0o600))
	again, err := Analyze(dir, "en")
	require.NoError(t, err)
	require.Empty(t, again.Markdown)
	require.Empty(t, again.Findings)
}

func TestExistingGuide(t *testing.T) {
	for _, name := range []string{"AGENTS.md", "AGENT.md", "CLAUDE.md", "GEMINI.md"} {
		t.Run(name, func(t *testing.T) {
			const original = "Use `src/` and run `pnpm test`.\r\n[private text](docs/gone.md#section)\r\n[valid](src/main.js)\r\n[website](https://example.org)\n"
			dir := project(t, map[string]string{
				name: original, "src/main.js": "", "pnpm-lock.yaml": "",
				"package.json": `{"scripts":{"test":"vitest","build":"echo private","deploy":"evil"}}`,
			})
			got, err := Analyze(dir, "zh")
			require.NoError(t, err)
			require.Equal(t, name, got.Target)
			require.True(t, got.Exists)
			require.Equal(t, original, string(got.Original))
			require.Contains(t, got.Markdown, "pnpm run build")
			require.NotContains(t, got.Markdown, "src/")
			require.NotContains(t, got.Markdown, "test")
			body, err := json.Marshal(got)
			require.NoError(t, err)
			require.Contains(t, string(body), "第 2 行")
			for _, secret := range []string{"private", "deploy", "gone.md", "vitest", "第 3 行", "第 4 行"} {
				require.NotContains(t, string(body), secret)
			}
		})
	}
}

func TestWorkspace(t *testing.T) {
	dir := project(t, map[string]string{
		"apps/admin/package.json": "{}", "packages/widget/package.json": "{}",
		"package.json":      `{"scripts":{"test":"test","build":"build"}}`,
		"package-lock.json": "", "yarn.lock": "",
		"AGENTS.md": "Project\n`old/path.md`\n", "CLAUDE.md": "other",
	})
	got, err := Analyze(dir, "en")
	require.NoError(t, err)
	require.Equal(t, "AGENTS.md", got.Target)
	require.Contains(t, got.Markdown, "apps/")
	require.Contains(t, got.Markdown, "packages/")
	require.NotContains(t, got.Markdown, "npm")
	body, err := json.Marshal(got.Findings)
	require.NoError(t, err)
	require.Contains(t, string(body), "line 2")
	require.Contains(t, string(body), "package-lock.json")
	require.Contains(t, string(body), "yarn.lock")
	require.Contains(t, string(body), "subprojects")
}

func TestUnsafeAndEmpty(t *testing.T) {
	for _, body := range []string{"\x00", "\xff", strings.Repeat("a", 256*1024+1)} {
		dir := project(t, map[string]string{"AGENTS.md": body, "CLAUDE.md": "other", "go.mod": "module example.com/app"})
		got, err := Analyze(dir, "en")
		require.NoError(t, err)
		require.True(t, got.Exists)
		require.Empty(t, got.Markdown)
		require.Empty(t, got.Original)
		require.NotEmpty(t, got.Findings)
	}
	got, err := Analyze(t.TempDir(), "zh")
	require.NoError(t, err)
	require.Empty(t, got.Markdown)
	require.NotEmpty(t, got.Findings)
}

func TestSymlink(t *testing.T) {
	dir := project(t, map[string]string{"src/app.go": ""})
	if err := os.Symlink(filepath.Join(project(t, map[string]string{"outside": "private"}), "outside"), filepath.Join(dir, "AGENTS.md")); err != nil {
		t.Skip(err)
	}
	got, err := Analyze(dir, "en")
	require.NoError(t, err)
	require.True(t, got.Exists)
	require.Empty(t, got.Markdown)
	require.Empty(t, got.Original)
	require.NotEmpty(t, got.Findings)
}

func TestInstructionsMismatch(t *testing.T) {
	dir := project(t, map[string]string{
		"AGENTS.md":    "## Existing rules\nRun `make test` and `npm run lint:fast`.\nRun `npm run build`.\nSee `org/repo`.\n",
		"Makefile":     "lint:\n\t@true\n",
		"package.json": `{"scripts":{"build":"build","test":"check"}}`,
	})
	got, err := Analyze(dir, "en")
	require.NoError(t, err)
	require.Len(t, got.Findings, 2)
	for _, f := range got.Findings {
		require.Contains(t, f.Title, "line 2")
		require.NotContains(t, f.Detail, "lint:fast")
	}
	require.True(t, strings.HasPrefix(got.Markdown, "## "))
	require.Contains(t, got.Markdown, "npm run test")
	require.Contains(t, got.Markdown, "make lint")
	require.NotContains(t, got.Markdown, "npm run build")
}

func TestSkipAmbiguousRules(t *testing.T) {
	for _, makefile := range []string{"include rules.mk\n", "$(CHECK):\n", "%:\n", "test := variable\n", "lint test:\n", "ifeq (x, x)\nbuild:\nendif\n"} {
		dir := project(t, map[string]string{
			"AGENTS.md": "`make test`\n`cd packages/web && npm run dev`",
			"Makefile":  makefile, "package.json": `{"scripts":{}}`,
		})
		got, err := Analyze(dir, "en")
		require.NoError(t, err)
		require.Empty(t, got.Findings)
	}
}

func TestFencedCode(t *testing.T) {
	for _, fence := range []string{"```", "~~~~"} {
		dir := project(t, map[string]string{
			"AGENTS.md": "## Rules\n" + fence + "sh\nGo here\n", "Makefile": "test:\n",
		})
		got, err := Analyze(dir, "zh")
		require.NoError(t, err)
		require.Empty(t, got.Markdown)
		require.NotEmpty(t, got.Findings)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(fence+"sh\nline\n"+fence+"\n"), 0o600))
		got, err = Analyze(dir, "en")
		require.NoError(t, err)
		require.Contains(t, got.Markdown, "make test")
	}
}

func TestKnownTools(t *testing.T) {
	for _, tc := range []struct {
		path, body, want string
	}{
		{"pyproject.toml", "[tool.pytest.ini_options]\ntestpaths = ['tests']\n", "pytest"},
		{"pyproject.toml", "[project]\nname='x'\n", ""},
		{"go.mod", "module example.com/proj\n", "go test ./..."},
		{"Makefile", "test := command\n", ""},
		{"Cargo.toml", "[package]\nname = 'app'\n", "cargo test"},
		{"Cargo.toml", "[dependencies]\n", ""},
	} {
		got, err := Analyze(project(t, map[string]string{tc.path: tc.body}), "en")
		require.NoError(t, err)
		if tc.want == "" {
			require.Empty(t, got.Markdown)
		} else {
			require.Contains(t, got.Markdown, tc.want)
			require.Empty(t, got.Findings)
		}
	}
}

func TestGuideScopeAndSize(t *testing.T) {
	dir := project(t, map[string]string{"AGENTS.md": strings.Repeat("a", maxBytes-10), "Makefile": "test:\n"})
	got, err := Analyze(dir, "en")
	require.NoError(t, err)
	require.Empty(t, got.Markdown)
	require.NotEmpty(t, got.Findings)
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	got, err = Analyze(dir, "zh")
	require.NoError(t, err)
	require.Empty(t, got.Original)
	require.Empty(t, got.Markdown)
	require.NotEmpty(t, got.Findings)
}

func TestSpecificChecksAndPaths(t *testing.T) {
	dir := project(t, map[string]string{
		"AGENTS.md": "Run `make test-fast` and `npm run build:site`.\nSee `./gone.md`.\n",
		"Makefile":  "test:\ntest-fast:\n", "package.json": `{"scripts":{"build":"build","build:site":"build"}}`,
	})
	got, err := Analyze(dir, "en")
	require.NoError(t, err)
	require.Contains(t, got.Markdown, "make test")
	require.Contains(t, got.Markdown, "npm run build")
	require.Len(t, got.Findings, 1)
	require.Contains(t, got.Findings[0].Title, "line 2")
}

func TestSubprojectChecks(t *testing.T) {
	dir := project(t, map[string]string{
		"frontend/package.json": `{"scripts":{"test":"private test script"}}`,
		"backend/go.mod":        "module local/backend\n", "test/a": "", "tests/b": "",
	})
	got, err := Analyze(dir, "zh")
	require.NoError(t, err)
	body, err := json.Marshal(got.Findings)
	require.NoError(t, err)
	require.Contains(t, string(body), `cd frontend \u0026\u0026 npm run test`)
	require.Contains(t, string(body), `cd backend \u0026\u0026 go test ./...`)
	require.Contains(t, string(body), "test/")
	require.Contains(t, string(body), "tests/")
	require.NotContains(t, got.Markdown, "cd ")
	require.NotContains(t, string(body), "private")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("Check `cd frontend && npm run test`."), 0o600))
	again, err := Analyze(dir, "en")
	require.NoError(t, err)
	require.NotContains(t, again.Findings[0].Detail, "cd frontend")
}
