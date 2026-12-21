# ASK (Agent Skills Kit) - 产品规格说明书

## 项目概述

ASK 是一个用于管理 AI Agent 技能的命令行工具，类似于 Homebrew 管理 macOS 软件包。

### 核心价值
- 让 AI Agent 开发者能够快速发现、安装和管理技能
- 提供标准化的技能格式和元数据规范
- 支持多数据源的技能搜索

---

## 功能需求

### 已实现功能 ✅

| 命令 | 功能 | 状态 |
|------|------|------|
| `ask` | 显示常用操作，有锁定技能时提示恢复和检查更新。`ask --help` 列出完整命令 | ✅ |
| `ask init` | 可选的交互式初始化，选择智能体和入门技能包，记录对已检测智能体的取消勾选 | ✅ |
| **技能管理 (ask skill)** | | |
| `ask skill search [keyword]` | 按相关性搜索，区分同名技能来源，标记已安装项。默认显示前 20 项，`--limit` 可调整。`--json` 提供可选的 `install_ref` | ✅ |
| `ask skill install <skill>` | 首次安装自动初始化项目，将技能记录到 `ask.lock` | ✅ |
| `ask skill install owner/repo/path@v1.0` | 版本锁定安装 | ✅ |
| `ask skill uninstall <skill>` | 完全卸载技能（`--agent` 只取消某个 Agent 的链接，`--force` 删除非 ASK 创建的同名内容） | ✅ |
| `ask skill list` | 列出技能和关联智能体，不初始化项目。清单缺失或未列出技能时查看所选范围的默认技能目录 | ✅ |
| `ask skill info <skill>` | 显示技能详情（根命令别名 `ask info`） | ✅ |
| `ask skill update [skill]` | 更新技能到最新版本 | ✅ |
| `ask skill outdated` | 检查可更新的技能（根命令别名 `ask outdated`） | ✅ |
| `ask skill create <name>` | 创建技能模板 | ✅ |
| `ask skill check [path\|URL]`、`--remote owner/repo[/path]` | 检查技能安全问题（61 条规则，退出码 0/1/2，SARIF/JSON/HTML/Markdown 报告） | ✅ |
| `ask skill score <path\|URL>` | 计算技能信任评分（`--min-grade`，低于该等级时退出码 1） | ✅ |
| `ask skill test [skill-path]` | 运行技能验证检查 | ✅ |
| `ask skill prompt [paths...]` | 生成 XML 技能列表供 Agent 使用 | ✅ |
| `ask skill publish [skill-path]` | 验证并准备技能发布 | ✅ |
| **仓库管理 (ask repo)** | | |
| `ask repo add <owner/repo[/path]\|URL>` | 添加技能仓库来源（默认命名为 owner/repo，可用 `--name` 指定） | ✅ |
| `ask repo list` | 列出所有来源 | ✅ |
| `ask repo remove <name>` | 移除来源 | ✅ |
| `ask repo sync [repo-name]` | 同步仓库到本地缓存 | ✅ |
| **系统命令** | | |
| `ask doctor --project` | 本地检查指南与项目结构，网页和桌面版可预览后创建或追加 | ✅ |
| `ask doctor` | 诊断并报告 ASK 健康状态 | ✅ |
| `ask serve [path]` | 启动 Web UI 服务器 | ✅ |
| `ask gui` | 启动桌面 UI（仅 desktop 构建） | ✅ |
| `ask service {start\|stop\|status\|restart}` | 在后台运行 Web UI 服务器 | ✅ |
| `ask audit` | 生成已安装技能的安全审计报告 | ✅ |
| `ask benchmark` | 运行性能基准测试 | ✅ |
| `ask lock-install` | 从 ask.lock 安装并校验精确版本 | ✅ |
| `ask quickstart [pack-name]` | 安装推荐技能包 | ✅ |
| `ask version` | 显示版本号 | ✅ |
| `ask completion <shell>` | 生成 shell 补全脚本 | ✅ |

### 待实现功能 ⏳

v0.4.0 已实现:
- [x] 性能基准测试 (`ask benchmark`)
- [x] 离线模式 (`--offline`)

v0.5.0 已实现:
- [x] 全局安装支持 (`--global` / `-g`)
  - 全局技能目录: `~/.ask/skills/`
  - 全局配置文件: `~/.ask/config.yaml`
  - 全局锁定文件: `~/.ask/ask.lock`
- [x] 多 Agent 支持 (`--agent` / `-a`)
  - 项目默认链接到显式启用和新检测到的智能体，跳过显式禁用项。`--agent` 指定本次安装的目标
  - 支持的 Agent: Amp, Antigravity, Claude, ClawdBot, CodeBuddy, Codex, Copilot, Cursor, Droid, Gemini, Goose, Kilo, Kiro, Neovate, OpenClaw, OpenCode, Roo, Trae, Windsurf
  - 示例: `ask skill install anthropics/pdf --agent claude --agent cursor`

### v0.6.0 已实现:
- [x] 仓库详情查看 (`ask repo list [name]`)
- [x] 完整的测试覆盖和 CI/CD 流程
- [x] `GH_PAT` 支持发布到 Homebrew Tap
- [x] 自动提取 Git 作者信息

### v1.0.0 已实现:
- [x] 安全检查 (`ask check`)
- [x] 熵值分析
- [x] 详细安全报告 (HTML/JSON)

### v1.1.0 已实现:
- [x] 批量扫描
- [x] 增强的 HTML 报告
- [x] 仓库同步优化

### v1.3.0 已实现:
- [x] Web UI 和桌面应用
- [x] Wails 集成
- [x] 可视化仪表盘

### v1.12.0 已实现:
- [x] 统一的来源解析器（owner/repo[/path][@ref]、GitHub URL、已配置仓库名、本地索引名、本地目录）
- [x] ask.lock v2：锁定克隆 URL、路径、ref、提交与 `h1:` 内容哈希；兼容并自动升级 v1
- [x] 原子安装、精确提交抓取、Ctrl-C 不留残缺目录；同源重复安装为空操作，替换需 `--force`
- [x] 防绕过扫描器（61 条规则）、三级配置信任模型（完全受信任 / 项目 / 技能自带）、失败即关闭的扫描（超时、无法读取即退出码 2）、密钥脱敏
- [x] 信任评分失败即关闭（任何 CRITICAL 发现强制 F 级并阻止安装）
- [x] Web UI 安全加固：每次启动的 API 令牌、同源校验、防 DNS 重绑定、严格 CSP
- [x] 令牌不再写入配置文件；运行时从环境变量或 `gh auth token` 获取

### 建议功能:
- [ ] 插件系统


---

## 技能来源规范

### 支持的来源类型

| 类型 | 说明 | 示例 |
|------|------|------|
| `topic` | GitHub 主题搜索 | `agent-skill` |
| `dir` | GitHub 仓库目录 | `anthropics/skills/skills` |
| `registry` | JSON 注册表索引 | `yeasy/awesome-agent-skills/registry/index.json` |

### 默认来源

```yaml
repos:
  - name: featured
    type: registry
    url: yeasy/awesome-agent-skills/registry/index.json
  - name: anthropics
    type: dir
    url: anthropics/skills/skills
  - name: openai
    type: dir
    url: openai/skills/skills
  - name: composio
    type: dir
    url: ComposioHQ/awesome-claude-skills
  - name: vercel
    type: dir
    url: vercel-labs/agent-skills
  - name: openclaw
    type: dir
    url: openclaw/openclaw/skills
```

### 可选来源

```yaml
repos:
  - name: community
    type: topic
    url: "agent-skill OR topic:agent-skills"
```

---

## SKILL.md 规范

每个技能必须包含 `SKILL.md` 文件，遵循 [Agent Skills 规范](https://agentskills.io/specification)：

```yaml
---
name: browser-use            # 必填：1–64 个小写字母、数字和单个连字符
description: Browser automation for AI agents. Use when the user asks to browse the web.  # 必填：≤ 1024 字符
version: 1.0.0               # 可选：语义化版本
author: browser-use
license: MIT
compatibility: Requires Python 3.10+   # 可选：≤ 500 字符
dependencies:
  - playwright
tags:
  - browser
  - automation
---

# Browser Use

技能的详细说明...
```

格式问题以 `format` 分类报告（WARNING / INFO），只影响信任评分中的质量维度。详见 [docs/skill-format_zh.md](docs/skill-format_zh.md)。

---

## ask.yaml 规范

项目配置文件格式：

```yaml
version: "1.2"
skills:
  - pdf              # 已安装技能名称（兼容保留）
skills_info:         # 每个技能请求时使用的来源
  - name: pdf
    description: PDF toolkit
    url: https://github.com/anthropics/skills.git   # 规范克隆 URL（或本地目录）
    path: skills/pdf                                # 仓库内路径
    ref: v1.0.0                                     # 请求的标签/分支/提交（省略为默认分支）
repos:               # 可选：自定义来源（永不保存令牌）
  - name: owner/repo
    type: dir
    url: owner/repo/path
disabled_default_repos: [composio]   # 已移除的默认仓库
enterprise:                          # 可选：组织策略
  allowed_sources: ["anthropics/*"]
  require_lock: true
  require_check: true
```

---

## ask.lock 规范

版本锁定文件（格式版本 2），确保安装可复现、可校验：

```yaml
version: 2
skills:
  - name: pdf
    source: git                                     # git 或 local
    url: https://github.com/anthropics/skills.git
    path: skills/pdf
    ref: v1.0.0
    commit: 3f2a9c4e8b1d7a6f5e4c3b2a1908f7e6d5c4b3a2  # 完整提交 SHA
    integrity: h1:yQ8fJ0b1mBf2b3Vv5m2a3J0eK9wXcB1y2Z3dE4fG5hI=   # 内容哈希
    installed_at: 2026-11-28T08:00:00Z
```

v1 格式（只有 `url`、`commit`、`version`）仍可读取，并在下次 `ask install` / `ask lock-install` 时逐条升级。详见 [docs/configuration_zh.md](docs/configuration_zh.md)。

---

## 技术架构

### 目录结构

```
ask/
├── cmd/                  # 命令实现
│   ├── root.go           # 根命令与帮助
│   ├── skill.go          # 技能父命令（install/uninstall/update/list/info/
│   │                     #   create/search/outdated/publish/score/check）
│   ├── repo.go           # 仓库父命令（list/add/remove/sync）
│   ├── serve.go          # Web UI 服务
│   ├── service.go        # 后台服务管理
│   ├── gui.go            # 桌面 UI（仅 desktop 构建，见 gui_desktop.go）
│   ├── doctor.go         # 健康诊断
│   ├── audit.go          # 安全审计报告
│   └── ...               # init/quickstart/lock_install/completion/version/benchmark 等
├── internal/
│   ├── app/              # Wails 桌面应用绑定（desktop 构建）
│   ├── config/           # 配置管理（ask.yaml、ask.lock v1/v2、agents、企业策略）
│   ├── github/           # 来源描述解析、GitHub API 客户端、令牌解析
│   ├── git/              # 加固的 git 执行器（精确提交的稀疏抓取）
│   ├── skill/            # SKILL.md 解析、安全扫描规则、信任评分、报告
│   ├── installer/        # 安装流水线（锁比对、抓取、校验、原子替换、链接）
│   ├── repository/       # 来源解析器、仓库与注册表抓取
│   ├── skillhub/         # SkillHub 来源客户端
│   ├── cache/            # API 缓存、仓库缓存与索引
│   ├── filesystem/       # 内容哈希、进程间锁、原子目录替换
│   ├── server/           # HTTP 服务器（Web UI）
│   ├── service/          # 后台服务进程管理
│   └── ui/               # 终端 UI（进度条、输出清理）
├── assets/               # 静态资源（logo等）
├── .github/workflows/    # CI/CD（ci.yml、security.yml、release.yml）
├── .github/actions/ask-check/  # ask check 的 GitHub Action
├── Makefile
├── README.md
└── README_zh.md
```

### 性能优化

1. **并行搜索与更新检查**: 使用 goroutines 并行查询多个来源，`git ls-remote` 并行检查更新
2. **精确的稀疏抓取**: 每个仓库/ref 只做一次浅克隆、稀疏、不下载多余 blob 的抓取
3. **本地缓存与搜索**。`ask repo sync` 在 `~/.ask/repos` 建立索引，只检出 `SKILL.md`（git 2.35+）。搜索默认优先查缓存，`--local` 或 `--offline` 不触发同步或远程查询。查询按词匹配且不限顺序。结果按名称完全匹配、前缀、包含短语、包含全部词、包含部分词、仅描述匹配排序，组内按星标数降序。搜索和列表的 JSON 空结果均为 `[]`。
4. **默认来源合并**: 加载配置时自动合并默认来源（`disabled_default_repos` 中的除外）

---

## 发布规范

### 版本号
遵循 [Semantic Versioning](https://semver.org/):
- MAJOR: 不兼容的 API 变更
- MINOR: 向后兼容的功能新增
- PATCH: 向后兼容的问题修复

### 发布流程
1. 更新 CHANGELOG.md，并把 `cmd/root.go` 中的 `Version` 改为新版本号
2. 创建 tag: `git tag v1.12.0`
3. 推送: `git push --tags`
4. GitHub Actions 先运行 verify 任务（校验 tag 与 `ask version` 一致并运行测试），再由固定版本的 GoReleaser 发布

### Homebrew 安装
需要创建 `yeasy/homebrew-tap` 仓库，goreleaser 会自动生成 formula。

---

## 代码规范

### Go 代码风格
- 使用 `gofmt` 格式化，`make lint`（golangci-lint）检查
- 公共函数需要注释
- 构建需要 Go 1.26+（`go.mod` 固定 go1.27.5 工具链）

### 测试要求
- 所有 internal 包需要测试文件
- 测试命令: `make test`（带 `-race`）；提交前运行 `make ci`
- CI 在 Ubuntu、macOS 和 Windows 上运行测试，并运行 lint、govulncheck、gosec 和 Web UI JavaScript 检查

### 提交规范
```
<type>: <description>

[optional body]
```

类型: feat, fix, docs, refactor, test, chore

---

## 待办事项

### 高优先级 (P1)
- [x] `ask update` 命令
- [x] 版本锁定 (`skill@v1.0`)
- [x] Shell 补全支持
- [x] Homebrew tap 仓库验证

### 中优先级 (P2)
- [x] Git sparse checkout 优化
- [x] 搜索结果缓存
- [x] 进度条显示
- [x] `ask create` 命令
- [x] 完整的测试覆盖

### 低优先级 (P3)
- [ ] 插件系统
- [ ] 自定义注册表 API

---

## 更新日志

| 日期 | 版本 | 变更 |
|------|------|------|
| 2026-11-28 | 1.12.0 | 防绕过扫描器与信任门禁、ask.lock v2 与可复现原子安装、统一来源解析、Web UI 安全加固（详见 CHANGELOG.md） |
| 2026-01-16 | 0.6.1 | 修复发布工作流权限问题 |
| 2026-01-16 | 0.6.0 | 新增仓库详情查看 (`ask repo list [name]`)，完善测试和 CI/CD |
| 2026-01-16 | 0.5.0 | 新增多 Agent 支持 (`--agent`), 全局安装 (`--global`), 以及智能目录检测 |
| 2026-01-16 | 0.4.0 | 新增离线模式 (`--offline`) 和性能基准测试 (`ask benchmark`) |
| 2026-01-15 | 0.2.0 | CLI 重构：技能命令移至 `ask skill` 子命令；技能安装路径改为 `.agent/skills/`；新增 OpenAI 等默认仓库 |
| 2026-01-15 | 0.1.0 | 初始版本，基本功能实现 |
