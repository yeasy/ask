# ASK: Agent Skills Kit

<p align="center">
  <img src="assets/logo.png" alt="ASK Logo" width="150"/>
</p>

<h3 align="center">一条命令，所有智能体。</h3>

<p align="center">
  安装一次 — 自动同步到 Claude、Cursor、Codex、Copilot、Windsurf、Gemini、OpenClaw 等 19 个智能体。
</p>

<p align="center">
  <a href="https://github.com/yeasy/ask/releases"><img src="https://img.shields.io/github/v/release/yeasy/ask?style=flat-square&color=blue" alt="Release"></a>
  <a href="https://github.com/yeasy/ask/blob/main/LICENSE"><img src="https://img.shields.io/github/license/yeasy/ask?style=flat-square" alt="License"></a>
  <a href="https://github.com/yeasy/ask/stargazers"><img src="https://img.shields.io/github/stars/yeasy/ask?style=flat-square" alt="Stars"></a>
  <a href="https://goreportcard.com/report/github.com/yeasy/ask"><img src="https://goreportcard.com/badge/github.com/yeasy/ask?style=flat-square" alt="Go Report Card"></a>
  <img src="https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go" alt="Go Version">
</p>

<p align="center">
  <a href="README.md">English</a> | <a href="README_zh.md">中文</a>
</p>

---

<p align="center">
  <a href="#-为什么选择-ask">💡 为什么选择 ASK</a> •
  <a href="#-快速开始">🚀 快速开始</a> •
  <a href="#-核心特性">✨ 核心特性</a> •
  <a href="#️-安全">🛡️ 安全</a> •
  <a href="#-命令参考">📋 命令参考</a> •
  <a href="docs/README_zh.md">📚 文档</a>
</p>

---

<p align="center">
  <img src="docs/images/demo.svg" alt="搜索并安装 PDF 技能，查看可用的智能体，以及 ASK 拒绝安装含反弹 Shell 的技能" width="800"/>
</p>

## 💡 为什么选择 ASK

你在 Claude 上找到一个好用的 Skill，但你也用 Cursor。
你在 Cursor 上配置了规则，但团队有人用 Copilot。
你想审计第三方技能，但没有标准工具。

**同一个项目，多个智能体共用一份技能。** ASK 安装前会扫描文件，并把提交版本和内容哈希保存在 `ask.lock` 里。在项目目录运行下面两条命令，试试 PDF 技能。

```bash
ask install anthropics/pdf --agent claude
ask list
```

在 `pdf` 这一行，`AGENTS` 列会显示 `Shared, Claude Code`。`Shared` 表示 Codex、Cursor、GitHub Copilot、Gemini CLI 等 14 个智能体会直接读取 `.agents/skills`；Claude Code 不读取该目录，由 ASK 为它建立链接。

**让智能体了解当前项目。** 在项目根目录运行 `ask doctor --project`，找出指南里已经失效的路径和命令。也可以打开 `ask serve`，点「检查项目」，核对建议后复制或追加到指定指南。无需先安装技能。

[查看项目检查示例](docs/images/project-guide_zh.png) · [查看技能来源与本地改动](docs/images/skill-detail_zh.png)

## ✨ 核心特性

| 特性 | 说明 |
| :--- | :--- |
| **🤖 19 个智能体，一个 CLI** | 一次安装，自动同步到 Claude、Cursor、Codex、Copilot、Windsurf、Gemini CLI、OpenClaw 等 19 个智能体。不绑定厂商。 |
| **📦 可复现安装** | `ask.lock` 锁定每个技能的精确 commit 和内容哈希。`ask lock-install` 类似 `npm ci`，恢复并校验它们。安装是原子的：失败或按下 Ctrl-C 都不会留下装了一半的技能。 |
| **🛡️ 安全扫描** | [69 条有文档的规则](docs/security-rules_zh.md)，覆盖密钥泄漏、反弹 Shell、`curl \| sh`、数据外泄、提示词注入、隐藏 Unicode、伪装的二进制文件等。支持 SARIF 2.1.0、JSON、HTML 和 Markdown 报告，退出码明确，可作为可靠的 CI 门禁。 |
| **🚦 信任门禁** | 每次安装都会针对即将安装的文件给出 A–F 评级。任何严重问题都意味着 F 级，而 F 级会被阻止。 |
| **🔍 精选注册表** | 搜索 [官方注册表](https://github.com/yeasy/awesome-agent-skills)、GitHub 仓库和社区源。 |
| **⚡ 极速体验** | 纯 Go 编写，每个仓库只做一次浅克隆、稀疏抓取，默认来源的本地搜索索引约 18 MB，并行检查更新，除 git 外无运行时依赖。 |
| **🔌 离线与企业** | 离线模式、私有仓库与 GitHub Enterprise（令牌绝不落盘）、来源白名单、`require_lock` 以及审计报告。 |
| **🌎 全局与本地** | 项目级 (`.agents/skills`) 和用户级 (`~/.ask/skills`) 隔离管理。 |
| **🖥️ 桌面与 Web** | 精美 UI，支持 `ask serve` Web 服务器或 [Wails](https://wails.io) 原生桌面应用。 |

## 🖥️ Web UI & 桌面应用

<p align="center">
  <img src="docs/images/dashboard_zh.png" alt="ASK 项目技能与智能体" width="800"/>
</p>

在网页或桌面端打开项目，就能看到每个智能体已有多少个项目技能。换用 Cursor 时，点**关联技能**，勾选在 Claude Code 或 Codex 里常用的技能即可，无需重新下载。

| 功能 | 说明 |
| :--- | :--- |
| **📊 仪表盘** | 总览已安装技能、仓库和系统状态 |
| **🔍 技能浏览器** | 搜索、筛选并一键安装技能 |
| **📦 仓库管理** | 从 GitHub 添加并同步技能源 |
| **🛡️ 默认安全** | 仅监听本机、每次启动生成私有登录链接与 API 令牌、同源校验与防 DNS 重绑定、严格 CSP |

### 启动
```bash
# Web 服务器 (所有平台)
ask serve

# 桌面应用 (macOS)：通过 Homebrew Cask 安装后（见下方快速开始）
open -a "ASK Desktop"

# 桌面应用 (源码构建 — 仅限贡献者)
make install-wails && make build-desktop && ./build/bin/ask-desktop
```

📖 [Web UI 文档 →](docs/web-ui_zh.md)

## 🚀 快速开始

### 1. 安装

**安装脚本（macOS/Linux）：**
```bash
curl -fsSL https://raw.githubusercontent.com/yeasy/ask/main/install.sh | sh
```

**Windows（PowerShell）：**
```powershell
irm https://raw.githubusercontent.com/yeasy/ask/main/install.ps1 | iex
```

**Homebrew（macOS/Linux）：**
```bash
brew install --cask yeasy/tap/ask          # 命令行
brew install --cask yeasy/tap/ask-desktop  # 桌面应用（仅 macOS）
```

安装脚本会校验发布包的 checksum，不需要 `sudo` 或管理员权限。通过脚本、Homebrew 或 `go install` 安装都不会弹出安全提示；只有在浏览器中下载的文件才会触发 macOS Gatekeeper 或 Windows SmartScreen，处理方法见[安装文档](docs/installation_zh.md#下载文件的安全提示)。

**Go Install（需要 Go 1.26+）:**
```bash
go install github.com/yeasy/ask@latest
```

**源码安装:**
```bash
git clone https://github.com/yeasy/ask.git
cd ask
make build && mv ask /usr/local/bin/
make build-desktop # 构建桌面应用（需要 Wails）
```

**手动下载：** 压缩包、`.deb`/`.rpm` 安装包和桌面应用都在 [Releases](https://github.com/yeasy/ask/releases) 页面，附带 `checksums.txt`。

### 2. 安装并验证第一个技能

进入你的项目目录，运行下面两条命令。使用 Claude Code 时，请加上 `--agent claude`。

```bash
ask install anthropics/pdf
ask list
```

`pdf` 这一行的 `AGENTS` 列显示 `Shared`，表示 Codex、Cursor、GitHub Copilot、Gemini CLI 以及表格下方列出的其他智能体都能使用它。首次安装会自动创建 `ask.yaml` 和 `ask.lock`。想先选好多个智能体，可以在首次安装前运行 `ask init`。偏好图形界面，可以运行 `ask serve` 在浏览器里搜索和安装技能。

### 3. 发现更多技能，检查更新

```bash
ask search mcp         # 按相关性查看结果
ask search mcp --local # 只查本地缓存
ask outdated           # 检查更新和本地改动
ask update --dry-run   # 预览更新
```

同名技能可通过 `SOURCE` 列区分。看到完整的 `github.com/…` 路径时，先核对来源，再把路径复制到 `ask install` 后面。单独使用技能名时，请先确认本地索引中只有一个匹配项。脚本可读取 `ask search mcp --json` 中的可选字段 `install_ref`。多个关键词不限顺序，默认显示前 20 项，加 `--limit 0` 显示全部。

不指定 `--agent` 时，项目安装还会为已启用和新检测到、但不读取 `.agents/skills` 的智能体建立链接，跳过明确禁用的目标。ASK 1.15 之前创建的项目会继续使用 `.agent/skills`，直到运行 [`ask migrate`](docs/commands_zh.md#ask-migrate)。换了电脑或加入已有项目后，运行 `ask install` 可按 `ask.lock` 恢复。运行 `ask update` 应用更新。

更多用法见[安装前检查](docs/commands_zh.md#ask-skill-check)和[指定版本与批量安装](docs/commands_zh.md#ask-skill-install)。直接运行 `ask` 可以查看当前项目的常用操作。

## 🛡️ 安全

技能是智能体会照着执行的代码和指令，因此在被证明可信之前，ASK 都把它们当作不可信内容。

```bash
ask check ./my-skill                              # 单个技能
ask check .                                       # 项目中的所有技能
ask check --remote anthropics/skills/skills/pdf   # GitHub 上的技能（只抓取该目录）
ask check . --ci --format sarif -o ask.sarif      # CI 门禁 + GitHub Code Scanning
ask audit                                         # 本项目已安装的全部技能
```

- **69 条规则**：覆盖密钥、危险执行、混淆、数据外泄、提示词注入（英文与中文）、隐藏 Unicode、网络与文件检查。每条规则都有[文档化的 ID](docs/security-rules_zh.md) 和修复建议。
- **效果公开可查**：在[固定的公开数据](docs/detection_zh.md)上，扫描器能提示 7,505 份恶意技能文本中的 32%，对 3,160 个热门技能的误报为 2%。它识别的是已知手法，扫描通过不能代替阅读技能内容。
- **难以绕过**：按内容识别文件类型；匹配前规范化文本（Unicode 形近字、续行、填充）；能发现 NUL 字节、附加在文件末尾的载荷以及嵌套的 `.git` 目录；指向技能之外的符号链接会被标记；任何无法完整扫描的内容都按失败处理。
- **可靠的退出码**：`0` 无问题，`1` 存在达到阈值的发现（默认 CRITICAL；使用 `--ci` 时为 `--severity`），`2` 用法错误、目标不存在或扫描不完整。
- **诚实的抑制机制**：只有您自己的配置（`--config` 或 `~/.ask/askcheck.yaml`）才能抑制严重问题；仓库中的 `.askcheck.yaml` 最多只能屏蔽警告，技能自带的配置只能屏蔽 INFO，`--ci` 下不采纳行内注释。被抑制的发现始终会显示出来。
- **信任门禁**：安装、更新和恢复都会对即将安装的文件评分；F 级会被阻止，除非您传入 `--allow-untrusted`。

**GitHub Actions** —— 在每个拉取请求中扫描技能，并把结果上传到 Code Scanning：

```yaml
jobs:
  skills:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      security-events: write
    steps:
      - uses: actions/checkout@v7
      - uses: yeasy/ask/.github/actions/ask-check@main
        with:
          path: .
          severity: warning   # 出现警告或严重问题即失败
```

该 Action 支持 Linux 和 macOS（x64/ARM64），会用 `checksums.txt` 校验下载的发布包，并提供 `findings-count`、`critical-count` 和 `report-path` 输出。详见[其 README](.github/actions/ask-check/README.md)，其中也说明了如何在您自己的技能仓库里添加徽章，显示最近一次扫描结果。

## 📋 命令参考

### Skill 管理
| 命令 | 说明 |
| :--- | :--- |
| `ask skill search [keyword]` | 优先搜索本地索引，显示匹配的技能来源（`--limit`、`--min-stars`） |
| `ask skill install <source>` | 安装 Skill（别名：`add`、`i`）；不带参数时按 `ask.lock` 恢复 |
| `ask use <skill> [task]` | 免安装试用技能（`--agent claude` 直接启动智能体） |
| `ask skill list` | 列出已安装的 Skill 及其版本、来源和 Agent |
| `ask skill uninstall <name>` | 完全卸载 Skill（`--agent` 只取消某个 Agent 的链接） |
| `ask skill update` | 更新 Skill（`--latest` 升级到更新的标签，`--dry-run` 预览） |
| `ask skill outdated` | 显示 CURRENT / WANTED / LATEST 以及被本地修改的 Skill |
| `ask skill info <name>` | （别名 `ask info`）显示 Skill 元数据、来源与完整性状态 |
| `ask skill check <target>` | 安全扫描 + SKILL.md 格式验证（本地路径、项目或 `owner/repo[/path]`） |
| `ask skill score <path>` | 计算 Skill 信任评分 |
| `ask skill test <path>` | 运行 Skill 验证检查 |
| `ask skill prompt [paths]` | 生成 XML 格式供 Agent 系统提示使用 |
| `ask skill create <name>` | 从模板创建新 Skill |
| `ask skill publish <path>` | 验证并准备发布 Skill |

### 仓库管理
| 命令 | 说明 |
| :--- | :--- |
| `ask repo list` | 显示已配置的仓库 |
| `ask repo add <owner/repo\|URL>` | 添加自定义 Skill 源（`--name`、`--private`、`--sync`） |
| `ask repo remove <name>` | 移除仓库 |
| `ask repo sync` | 下载或更新本地搜索索引（`~/.ask/repos`，只含 `SKILL.md`） |

### 系统命令
| 命令 | 说明 |
| :--- | :--- |
| `ask doctor --project` | 在本地检查智能体指南和项目结构，预览建议 |
| `ask doctor` | 诊断并报告 ASK 健康状态（配置、技能、缓存、系统） |
| `ask serve` | 启动 Web 管理界面 |
| `ask gui` | 启动桌面 UI（仅 desktop 构建；其余情况请用 `ask serve`） |
| `ask audit` | 生成已安装 Skill 的安全审计报告 |
| `ask lock-install` | 从 `ask.lock` 安装并校验精确版本（类似 `npm ci`） |
| `ask init` | 可选设置智能体和入门技能包 |
| `ask benchmark` | 测试配置加载、技能发现和扫描器吞吐量的性能 |
| `ask quickstart` | 安装推荐技能包 |
| `ask service {start\|stop\|status\|restart}` | 在后台运行 Web UI 服务器 |
| `ask completion <shell>` | 生成 Shell 补全脚本（bash/zsh/fish/powershell） |
| `ask version` | 显示当前版本 |

## 🌐 技能来源

ASK 默认从以下来源查找技能。更新前可以用 `ask skill info pdf` 核对来源，并检查本地文件与锁定版本是否一致。

| 来源 | 说明 |
| :--- | :--- |
| **Featured** | 精选注册表 [yeasy/awesome-agent-skills](https://github.com/yeasy/awesome-agent-skills) |
| **Anthropic** | 官方库 [anthropics/skills](https://github.com/anthropics/skills) |
| **Composio** | 精选集 [ComposioHQ/awesome-claude-skills](https://github.com/ComposioHQ/awesome-claude-skills) |
| **OpenAI** | 官方库 [openai/skills](https://github.com/openai/skills) |
| **Vercel** | AI SDK [vercel-labs/agent-skills](https://github.com/vercel-labs/agent-skills) |
| **OpenClaw** | [openclaw/openclaw](https://github.com/openclaw/openclaw/tree/main/skills) OpenClaw 内置技能 |

### 可选技能仓库

如有特定需求，您可以添加以下额外来源：

| 仓库 | 添加命令 | 说明 |
| :--- | :--- | :--- |
| **Community** | `ask repo add yeasy/awesome-agent-skills` | GitHub 社区高分技能 (`agent-skill` topics) |
| **Scientific** | `ask repo add K-Dense-AI/claude-scientific-skills` | 数据科学与研究技能 |
| **MATLAB** | `ask repo add matlab/skills` | 官方 MATLAB 集成 |
| **Superpowers** | `ask repo add obra/superpowers` | 全链路开发工作流 |
| **Planning** | `ask repo add OthmanAdi/planning-with-files` | 文件持久化规划 |
| **UI/UX Pro** | `ask repo add nextlevelbuilder/ui-ux-pro-max-skill` | 57种UI风格，95种配色 |
| **NotebookLM** | `ask repo add PleasePrompto/notebooklm-skill` | 自动上传到NotebookLM |
| **AI DrawIO** | `ask repo add GBSOSS/ai-drawio` | 流程图自动生成 |
| **PPT Skills** | `ask repo add op7418/NanoBanana-PPT-Skills` | 动态PPT生成 |
| **Antigravity** | `ask repo add sickn33/antigravity-awesome-skills` | 600+ 个 Claude Code & Cursor 智能体技能合集 |


## 🏗️ 架构与布局

详细的架构图和安装布局说明，请参阅 [架构设计指南](docs/architecture_zh.md)。

## 🐞 调试

要查看详细的操作日志（如扫描、更新、搜索），请使用 `--log-level debug`：

```bash
ask --log-level debug skill install anthropics/pdf
```

## ⌨️ Shell 自动补全

ASK 支持智能 Tab 补全，可补全技能名称、仓库名称和 agent 参数。

**设置 (一次性):**
```bash
# Bash
ask completion bash > $(brew --prefix)/etc/bash_completion.d/ask

# Zsh
ask completion zsh > "${fpath[1]}/_ask"

# Fish
ask completion fish > ~/.config/fish/completions/ask.fish
```

**支持功能:**
- `ask skill install <TAB>` - 从缓存中补全技能名
- `ask skill uninstall <TAB>` - 从已安装技能中补全
- `ask repo sync <TAB>` - 从已配置仓库中补全
- `ask install --agent <TAB>` - 补全 agent 名称 (claude, cursor, codex 等)

## 📊 安全审计报告

<img src="reports/anthropics.png" width="300">
<img src="reports/openai.png" width="300">
<img src="reports/composio.png" width="300">
<img src="reports/vercel.png" width="300">
<img src="reports/superpowers.png" width="300">

以下是用 ASK 1.12 扫描热门技能仓库生成的示例报告（`ask check <repo> --severity info --format html -o report.html`）。每份报告都是单个自包含的 HTML 文件，不加载任何外部资源：

- [🛡️ Anthropic Skills](reports/anthropics.html)（`anthropics/skills`）
- [🛡️ OpenAI Skills](reports/openai.html)（`openai/skills`）
- [🛡️ Composio Awesome Claude Skills](reports/composio.html)（`ComposioHQ/awesome-claude-skills`）
- [🛡️ Vercel Agent Skills](reports/vercel.html)（`vercel-labs/agent-skills`）
- [🛡️ Superpowers](reports/superpowers.html)（`obra/superpowers`）

## 🆚 对比

[`skills`](https://github.com/vercel-labs/skills) 是 Vercel Labs 推出的命令行工具，与 skills.sh 配套。它和 ASK 都把技能装到 `.agents/skills`，都锁定提交和内容哈希，也都能免安装试用技能。区别如下：

|  | ASK | `skills` 1.12.1 |
| :--- | :--- | :--- |
| **运行环境** | 单个可执行文件和 git | Node.js 22.20+ 和 git |
| **智能体数量** | 19 | 78 |
| **安全检查** | 在本机扫描即将安装的文件，私有仓库和本地技能同样适用，离线可用 | 查询 skills.sh 的审计结果，仅限 GitHub 公开仓库 |
| **扫描自己的技能** | `ask check`，可输出 SARIF、JSON、HTML 和 Markdown 报告，并提供 GitHub Action | 文档未提及 |
| **来源白名单** | ✅ `allowed_sources` | 文档未提及 |
| **图形界面** | Web UI 和桌面应用 | 文档未提及 |
| **遥测** | 无 | 匿名上报，可关闭 |
| **查找技能** | 已配置仓库的本地索引，以及注册表 | skills.sh 目录 |
| **npm 包自带的技能** | ❌ | ✅ `skills sync` |

以上依据 2026-12-21 的 `skills` 官方文档整理，如有出入欢迎指正。

## 🤝 贡献参与
欢迎提交 PR 或 Issue！详见 [CONTRIBUTING.md](CONTRIBUTING.md)。

## 📄 许可证
MIT License. 详见 [LICENSE](LICENSE) 文件。
