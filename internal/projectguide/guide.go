// Package projectguide suggests small, evidence-based project instructions.
package projectguide

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Report contains only generated text and line numbers in its public output.
type Report struct {
	Target   string    `json:"target"`
	Guides   []string  `json:"guides,omitempty"`
	Exists   bool      `json:"exists"`
	Findings []Finding `json:"findings"`
	Markdown string    `json:"markdown"`
	Original []byte    `json:"-"` // For comparing the local file before applying changes.
}

// Finding explains one observation and what to do about it.
type Finding struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

type analysis struct {
	Report
	root *os.Root
	zh   bool
	body string
}

func (a *analysis) text(en, zh string) string {
	if a.zh {
		return zh
	}
	return en
}

func (a *analysis) add(title, detail string) {
	a.Findings = append(a.Findings, Finding{title, detail})
}

// Analyze inspects a fixed set of local project files. It never executes project code.
func Analyze(root, lang string) (Report, error) {
	return AnalyzeFile(root, lang, "")
}

// AnalyzeFile reviews one of the recognized guides in the project root.
// An empty selection prefers AGENTS.md, then the first existing guide.
func AnalyzeFile(root, lang, target string) (Report, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Report{}, err
	}
	defer func() { _ = dir.Close() }()
	a := analysis{Report: Report{Target: "AGENTS.md", Findings: []Finding{}}, root: dir, zh: strings.HasPrefix(lang, "zh")}
	if home, err := os.UserHomeDir(); err == nil {
		h, _ := os.Stat(home)
		current, _ := dir.Stat(".")
		if h != nil && current != nil && os.SameFile(h, current) {
			a.add(a.text("Choose a project", "请选择项目"), a.text("Open a project folder instead of your home directory.", "当前是用户主目录，请切换到具体项目再检查。"))
			return a.Report, nil
		}
	}

	for _, name := range []string{"AGENTS.md", "AGENT.md", "CLAUDE.md", "GEMINI.md"} {
		if _, err := dir.Lstat(name); os.IsNotExist(err) {
			continue
		}
		a.Guides = append(a.Guides, name)
	}
	if target != "" && !slices.Contains(a.Guides, target) && (len(a.Guides) > 0 || target != "AGENTS.md") {
		return Report{}, fmt.Errorf("select an existing project guide: AGENTS.md, AGENT.md, CLAUDE.md or GEMINI.md")
	}
	if len(a.Guides) > 0 {
		name := a.Guides[0]
		if target != "" {
			name = target
		}
		a.Target, a.Exists = name, true
		a.Original = a.read(name)
		if a.Original == nil {
			a.add(name, a.text("Check that this is a readable UTF-8 file up to 256 KiB, not a link.", "请确认这是可读的 UTF-8 普通文件，不是链接，且不超过 256 KiB。"))
			return a.Report, nil
		}
		a.body = strings.TrimPrefix(string(a.Original), "\uFEFF")
		if a.unclosedFence() {
			a.add(name, a.text("Close the unfinished code block before adding instructions.", "请先补上代码块的结束标记，避免后续规则被当成代码。"))
			return a.Report, nil
		}
		a.checkPaths()
	}

	lines := append(a.commands(), a.layout()...)
	if len(lines) > 0 {
		a.Markdown = a.text("## Project reference", "## 项目速查") + "\n\n"
		if strings.TrimSpace(a.body) == "" {
			a.Markdown = a.text("# Project guide", "# 项目指南") + "\n\n"
		}
		a.Markdown += "- " + strings.Join(lines, "\n- ") + "\n"
		// Keep the updated guide readable on the next review, including CRLF separators.
		if len(a.Original)+len(a.Markdown)+strings.Count(a.Markdown, "\n")+4 > maxBytes {
			a.Markdown = ""
			a.add(a.Target, a.text("Shorten the guide before adding more instructions. The result would exceed 256 KiB.", "追加后文件可能超过 256 KiB，请先精简现有指南。"))
		}
	} else if strings.TrimSpace(a.body) == "" && len(a.Findings) == 0 {
		a.add(a.text("No project entry points detected", "未识别出项目入口"), a.text("Open the project root or document the source directory and test command manually.", "请确认已打开项目根目录，或手动标明源码目录和测试命令。"))
	}
	return a.Report, nil
}

const maxBytes = 256 << 10

// read accepts only short, plain text files. Never expose input content as a suggestion.
func (a *analysis) read(path string) []byte {
	info, err := a.root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return nil
	}
	f, err := a.root.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	if current, err := f.Stat(); err != nil || !os.SameFile(info, current) {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(b) > maxBytes || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil
	}
	return b
}

var fenceStart = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")

func (a *analysis) unclosedFence() bool {
	var fence string
	for line := range strings.Lines(a.body) {
		m := fenceStart.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if fence == "" {
			fence = m[1]
		} else if strings.HasPrefix(m[1], fence) && strings.TrimSpace(line) == m[1] {
			fence = ""
		}
	}
	return fence != ""
}

func (a *analysis) at(index int) string {
	return fmt.Sprintf(a.text("%s line %d", "%s 第 %d 行"), a.Target, strings.Count(a.body[:index], "\n")+1)
}

var paths = regexp.MustCompile("\\]\\(((?:\\./)?[a-zA-Z0-9_/-][a-zA-Z0-9_./-]{0,200})(?:#[^)]*)?\\)|`((?:\\./|[a-zA-Z0-9_-]+/)[a-zA-Z0-9_./-]{0,200})`")

func (a *analysis) checkPaths() {
	missing := 0
	for _, match := range paths.FindAllStringSubmatchIndex(a.body, 48) {
		start, end := match[2], match[3]
		if start < 0 {
			start, end = match[4], match[5]
			// Bare owner/repo references are common in skill instructions.
			if ref := a.body[start:end]; !strings.HasSuffix(ref, "/") && !strings.Contains(ref, ".") {
				continue
			}
		}
		path := strings.TrimPrefix(a.body[start:end], "./")
		if strings.HasPrefix(path, "/") || strings.Contains(path, "..") {
			continue
		}
		if _, err := a.root.Lstat(strings.TrimSuffix(path, "/")); os.IsNotExist(err) {
			a.add(a.at(start),
				a.text("A local path was not found. Check for a moved file or a generated path.", "本地路径不存在，请检查文件是否已移动，或注明路径如何生成。"))
			missing++
			if missing == 3 {
				break
			}
		}
	}
}

func (a *analysis) regular(path string) bool {
	info, err := a.root.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func (a *analysis) layout() []string {
	var dirs []string
	var subprojects, checks []string
	testDirs := 0
	for _, d := range []struct{ name, en, zh string }{
		{"cmd", "Commands", "命令入口"}, {"internal", "Internal packages", "内部模块"},
		{"src", "Source", "源码"}, {"app", "Application", "应用代码"}, {"lib", "Libraries", "库代码"},
		{"frontend", "Frontend", "前端"}, {"backend", "Backend", "后端"},
		{"apps", "Applications", "应用"}, {"packages", "Packages", "子包"}, {"services", "Services", "服务"},
		{"test", "Tests", "测试"}, {"tests", "Tests", "测试"},
		{"scripts", "Scripts", "脚本"}, {"docs", "Documentation", "文档"},
	} {
		info, err := a.root.Lstat(d.name)
		if err != nil || !info.IsDir() {
			continue
		}
		mentioned := strings.Contains(a.body, d.name+"/") || strings.Contains(a.body, "`"+d.name+"`")
		if !mentioned {
			dirs = append(dirs, a.text(d.en, d.zh)+" `"+d.name+"/`")
		}
		switch d.name {
		case "test", "tests":
			testDirs++
		case "frontend", "backend":
			if cmd := a.childTest(d.name); cmd != "" {
				if !a.hasCommand(cmd) {
					checks = append(checks, "`"+cmd+"`")
				}
			} else if !mentioned && a.hasManifest(d.name) {
				subprojects = append(subprojects, d.name+"/")
			}
		case "apps", "packages", "services":
			if !mentioned && (a.hasManifest(d.name) || a.hasPackages(d.name)) {
				subprojects = append(subprojects, d.name+"/")
			}
		}
	}
	if len(checks) > 0 {
		a.add(a.text("Document separate test entry points", "为子项目分别标注测试入口"),
			a.text("From the project root, check the part you changed. ", "根据改动范围，从根目录分别运行对应的检查。")+strings.Join(checks, " · "))
	}
	if testDirs == 2 {
		a.add(a.text("Clarify test placement", "明确测试目录分工"), a.text(
			"Both test/ and tests/ exist. Document which tests belong in each and confirm that the test runner collects both.",
			"同时存在 test/ 和 tests/。请注明各自存放哪类测试，并确认测试工具会收集两个目录中的用例。"))
	}
	if len(subprojects) > 0 {
		a.add(a.text("Scope checks to subprojects", "按子项目分别验证"), strings.Join(subprojects, ", ")+
			a.text(" — Keep shared rules at the root and document different test commands inside each subproject.", " 下检测到独立项目配置。共用规则留在根目录，测试命令有差异时，在各子项目内分别说明。"))
	}
	return dirs
}

func (a *analysis) childTest(path string) string {
	dir, err := a.root.OpenRoot(path)
	if err != nil {
		return ""
	}
	defer func() { _ = dir.Close() }()
	child := analysis{root: dir}
	if cmd := child.detectCommands()["test"]; cmd != "" {
		return "cd " + path + " && " + cmd
	}
	return ""
}

func (a *analysis) hasManifest(path string) bool {
	for _, file := range []string{"package.json", "go.mod", "pyproject.toml", "Cargo.toml"} {
		if a.regular(path + "/" + file) {
			return true
		}
	}
	return false
}

// Only inspect one level under known workspace folders. Do not disclose child names.
func (a *analysis) hasPackages(path string) bool {
	dir, err := a.root.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = dir.Close() }()
	entries, _ := dir.ReadDir(64)
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && e.Name() != "node_modules" && a.hasManifest(path+"/"+e.Name()) {
			return true
		}
	}
	return false
}

var (
	makeTarget    = regexp.MustCompile(`(?m)^(test|lint|build)[ \t]*:(?:[^=:]|$)`)
	dynamicMake   = regexp.MustCompile(`(?m)^(?:[^\t#\r\n]*[$%\\]| *(?:-?include|sinclude|define|ifeq|ifneq|ifdef|ifndef)\b)`)
	goModule      = regexp.MustCompile(`(?m)^module[ \t]+\S`)
	cargo         = regexp.MustCompile(`(?m)^\[(package|workspace)\][ \t\r]*(?:#.*)?$`)
	pytest        = regexp.MustCompile(`(?m)^\[tool\.pytest(\.ini_options)?\][ \t\r]*(?:#.*)?$`)
	inlineCommand = regexp.MustCompile("`(make (?:test|lint|build)|(?:npm|pnpm|yarn|bun) run [A-Za-z0-9_:-]{1,64})`")
)

// Only flag plain references to an absent root target. Includes, computed rules
// and inline shell expressions can resolve in another file or working directory.
func (a *analysis) checkCommands(makefile []byte, scripts map[string]string) {
	simple := len(makefile) > 0 && !dynamicMake.Match(makefile) && !a.regular("GNUmakefile")
	for _, idx := range inlineCommand.FindAllStringSubmatchIndex(a.body, 24) {
		cmd := a.body[idx[2]:idx[3]]
		key := cmd[strings.LastIndexByte(cmd, ' ')+1:]
		if strings.HasPrefix(cmd, "make ") {
			if simple && !bytes.Contains(makefile, []byte(key)) {
				a.add(a.at(idx[0]), a.text("No matching target in the root Makefile. Check the target name or specify the working directory.", "根目录的 Makefile 未找到对应目标，请核对名称或注明执行目录。"))
			}
		} else if _, ok := scripts[key]; scripts != nil && !ok {
			a.add(a.at(idx[0]), a.text("No matching script in the root package.json. Check the script name or specify its package.", "根目录的 package.json 未找到对应脚本，请核对名称或注明所属子项目。"))
		}
	}
}

func (a *analysis) detectCommands() map[string]string {
	cmds := make(map[string]string)
	makefile := a.read("Makefile")
	for _, m := range makeTarget.FindAllSubmatch(makefile, -1) {
		cmds[string(m[1])] = "make " + string(m[1])
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
		Manager string            `json:"packageManager"`
	}
	pkg.Scripts = map[string]string{}
	if json.Unmarshal(a.read("package.json"), &pkg) == nil {
		if pm := a.manager(pkg.Manager); pm != "" {
			for _, key := range []string{"test", "lint", "build"} {
				script := strings.TrimSpace(pkg.Scripts[key])
				if cmds[key] == "" && script != "" && !strings.Contains(script, "no test specified") {
					cmds[key] = pm + " run " + key
				}
			}
		}
	} else {
		pkg.Scripts = nil
	}
	a.checkCommands(makefile, pkg.Scripts)
	if cmds["test"] == "" {
		switch {
		case goModule.Match(a.read("go.mod")):
			cmds["test"] = "go test ./..."
		case pytest.Match(a.read("pyproject.toml")):
			cmds["test"] = "pytest"
		case cargo.Match(a.read("Cargo.toml")):
			cmds["test"] = "cargo test"
		}
	}
	return cmds
}

func (a *analysis) commands() []string {
	cmds := a.detectCommands()
	var lines []string
	for _, op := range []struct{ key, label, zh string }{
		{"test", "Test", "测试"}, {"lint", "Lint", "静态检查"}, {"build", "Build", "构建"},
	} {
		if c := cmds[op.key]; c != "" && !a.hasCommand(c) {
			lines = append(lines, a.text(op.label, op.zh)+" `"+c+"`")
		}
	}
	return lines
}

func (a *analysis) hasCommand(cmd string) bool {
	// A narrower command such as test:ui is distinct from test.
	pattern := strings.Replace(regexp.QuoteMeta(cmd), " run ", " (?:run )?", 1)
	if cmd == "go test ./..." {
		pattern = `go test (?:-\S+ )*\./\.\.\.`
	}
	return regexp.MustCompile(`\b` + pattern + `(?:$|[^\w:.-])`).MatchString(a.body)
}

func (a *analysis) manager(field string) string {
	var files []string
	pm, _, _ := strings.Cut(field, "@")
	for _, lock := range []struct{ file, tool string }{
		{"package-lock.json", "npm"}, {"yarn.lock", "yarn"}, {"pnpm-lock.yaml", "pnpm"}, {"bun.lock", "bun"}, {"bun.lockb", "bun"},
	} {
		if a.regular(lock.file) {
			files = append(files, lock.file)
			if pm != "" && pm != lock.tool {
				a.add(a.text("Conflicting package managers", "包管理器不一致"), "package.json, "+strings.Join(files, ", ")+
					a.text(" — Check which manager CI uses before documenting commands.", " 请先核对持续集成使用的包管理器，再统一项目命令。"))
				return ""
			}
			pm = lock.tool
		}
	}
	switch pm {
	case "":
		return "npm"
	case "npm", "yarn", "pnpm", "bun":
		return pm
	}
	return ""
}
