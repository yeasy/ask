# 配置指南

每个项目使用两个文件：`ask.yaml` 记录您想要什么（来源与设置），`ask.lock` 记录实际安装了什么（提交与内容哈希）。两者都应提交到版本库。第三个可选文件 `.askcheck.yaml` 用于配置安全扫描器。

| 范围 | 配置 | 锁文件 | 技能目录 |
| :--- | :--- | :--- | :--- |
| 项目 | `./ask.yaml` | `./ask.lock` | `./.agents/skills/`（并链接到各 Agent 目录） |
| 全局（`--global`） | `~/.ask/config.yaml` | `~/.ask/ask.lock` | `~/.ask/skills/` |

---

## ask.yaml

项目配置文件，由 `ask init` 创建（或在首个需要它的命令执行时自动创建）。

### 完整示例

```yaml
version: "1.2"

# 为哪些 Agent 安装。"agent" 是存放全部技能的项目存储目录。
tool_targets:
  - name: agent
    skills_dir: .agents/skills
    enabled: true
  - name: claude
    skills_dir: .claude/skills
    enabled: true

# 已安装的技能：每个技能请求时使用的来源
skills_info:
  - name: pdf
    description: Comprehensive PDF manipulation toolkit
    url: https://github.com/anthropics/skills.git
    path: skills/pdf
    ref: v1.0.0          # 省略时跟踪默认分支
  - name: my-skill
    url: /home/me/skills/my-skill   # 本地目录

# 技能来源
repos:
  - name: featured
    type: registry
    url: yeasy/awesome-agent-skills/registry/index.json
  - name: anthropics
    type: dir
    url: anthropics/skills/skills
  - name: my-org/agent-skills          # 通过 `ask repo add` 添加的仓库默认命名为 owner/repo
    type: dir
    url: my-org/agent-skills/skills
    private: true                      # 从第一个请求起就认证
  - name: corp
    type: dir
    url: platform/skills
    base_url: https://ghe.example.com/api/v3   # GitHub Enterprise

# 通过 `ask repo remove` 移除的默认仓库（加载时不会再被加回）
disabled_default_repos:
  - composio

# 可选：组织策略
enterprise:
  allowed_sources:
    - "anthropics/*"
    - "my-org/*"
  require_lock: true
  require_check: true
```

### 字段说明

| 字段 | 说明 |
| :--- | :--- |
| `version` | 配置文件格式版本 |
| `skills_dir` | 技能中心目录（默认 `.agents/skills`） |
| `tool_targets` | 已安装技能要链接到的 Agent 目录（`name`、`skills_dir`、`enabled`） |
| `skills_info` | 已安装技能，含 `name`、`description`、`url`（规范的克隆 URL 或本地目录）、`path`（仓库内的技能目录）和 `ref`（请求的标签、分支或提交） |
| `skills` | 已安装技能名称的简单列表，为兼容而保留；没有对应 `skills_info` 条目的名称在恢复时会在本地重新解析 |
| `repos` | 技能来源（`name`、`type`、`url`，可选 `private`、`base_url`），见[技能来源](skill-sources_zh.md) |
| `disabled_default_repos` | 您已移除的内置默认仓库 |
| `enterprise` | 组织策略，见[下文](#企业策略) |

除非列在 `disabled_default_repos` 中，内置默认仓库在每次加载时都会被合并进来。

**令牌永远不会保存在 `ask.yaml` 中。** 旧版本会为私有仓库写入 `token:` 字段。这类令牌在本次运行中仍会使用（并给出警告），在 ASK 下次保存该文件时被删除；如果该文件曾被分享，请吊销这些令牌，并改为通过[环境变量](#环境变量)提供凭据。

## 支持的 Agent

技能只会安装一次到项目存储目录 `.agents/skills`。根据各厂商文档（2026 年 12 月核对），大多数 Agent 会直接读取它（Kiro CLI 需要 3.7.1 或更高版本）；对于其他 Agent，ASK 会把技能链接到其自有目录。命令接受键名（或 `claude-code`、`github-copilot`、`gemini-cli` 等别名）；输出中使用显示名称。

| 键名（`--agent`） | 显示名称 | 读取 `.agents/skills` | 自有项目目录 | 全局目录 |
| :--- | :--- | :---: | :--- | :--- |
| `claude` | Claude Code | – | `.claude/skills` | `~/.claude/skills` |
| `cursor` | Cursor | 是 | `.cursor/skills` | `~/.cursor/skills` |
| `codex` | Codex | 是 | `.codex/skills` | `~/.codex/skills` |
| `opencode` | OpenCode | 是 | `.opencode/skills` | `~/.config/opencode/skills` |
| `antigravity` | Antigravity | 是 | `.agent/skills` | `~/.gemini/antigravity/skills` |
| `gemini` | Gemini CLI | 是 | `.gemini/skills` | `~/.gemini/skills` |
| `copilot` | GitHub Copilot | 是 | `.github/skills` | `~/.copilot/skills` |
| `windsurf` | Windsurf | 是 | `.windsurf/skills` | `~/.codeium/windsurf/skills` |
| `amp` | Amp | 是 | `.agents/skills` | `~/.config/agents/skills` |
| `goose` | Goose | 是 | `.goose/skills` | `~/.config/goose/skills` |
| `kilo` | Kilo Code | 是 | `.kilocode/skills` | `~/.kilocode/skills` |
| `kiro` | Kiro | 是 | `.kiro/skills` | `~/.kiro/skills` |
| `roo` | Roo Code | 是 | `.roo/skills` | `~/.roo/skills` |
| `trae` | Trae | – | `.trae/skills` | `~/.trae/skills` |
| `droid` | Factory Droid | 是 | `.factory/skills` | `~/.factory/skills` |
| `clawdbot` | Clawdbot | – | `skills` | `~/.clawdbot/skills` |
| `neovate` | Neovate | – | `.neovate/skills` | `~/.neovate/skills` |
| `codebuddy` | CodeBuddy | – | `.codebuddy/skills` | `~/.codebuddy/skills` |
| `openclaw` | OpenClaw | 是 | `.openclaw/skills` | `~/.openclaw/workspace/skills` |

直接读取存储目录的 Agent 没有自己的链接，因此 `ask uninstall <skill> --agent codex` 会报错，请改为完全卸载该技能。您自行放在某个 Agent 自有目录中的技能不受影响。

ASK 1.15 之前创建的项目仍使用 `.agent/skills` 作为存储目录，除 Antigravity 外的 Agent 都需要链接。运行 [`ask migrate`](commands_zh.md#ask-migrate) 可以迁移。

---

## ask.lock

锁文件让安装可复现、可校验。**请勿手动编辑**；ASK 会在进程间锁保护下写入它。

### 格式（版本 2）

```yaml
version: 2
skills:
    - name: pdf
      source: git
      url: https://github.com/anthropics/skills.git
      path: skills/pdf
      ref: v1.0.0
      commit: 3f2a9c4e8b1d7a6f5e4c3b2a1908f7e6d5c4b3a2
      integrity: h1:yQ8fJ0b1mBf2b3Vv5m2a3J0eK9wXcB1y2Z3dE4fG5hI=
      installed_at: 2026-11-28T08:00:00Z
    - name: my-skill
      source: local
      url: /home/me/skills/my-skill
      integrity: h1:faVIjsIqRHO5GtP2VyF8FRcTW29Ggnaa/BoxHZmcjRQ=
      installed_at: 2026-11-28T08:05:00Z
```

### 字段说明

| 字段 | 说明 |
| :--- | :--- |
| `name` | 安装后的目录名 |
| `source` | `git` 或 `local`（没有此字段的条目视为 git 来源） |
| `url` | 规范的克隆 URL（`https://github.com/owner/repo.git`），本地来源则为绝对路径 |
| `path` | 技能在仓库中的目录（位于仓库根目录时省略） |
| `ref` | 请求的标签、分支或提交（省略表示默认分支） |
| `commit` | 实际安装的完整提交 SHA |
| `integrity` | 已安装文件的内容哈希（`h1:` 加 base64 编码的 SHA-256，与 Go 的 `dirhash` 格式相同）；不包括 `.git`、符号链接和根目录下的 `.env`。哈希与平台无关：技能检出时统一使用 LF 换行，且不检出仓库中的符号链接 |
| `installed_at` | 安装时间（RFC 3339） |

### 用途

- **恢复：** `ask install`（不带参数）和 `ask lock-install` 会按锁定的提交抓取每个技能并校验完整性哈希，不一致即报错；被本地修改过的技能会被保留（退出码 1），除非指定 `--force`。
- **重复安装不做改动：** 以相同来源和版本再次安装技能时，锁文件保持不变。
- **更新：** `ask skill outdated` 将锁定的提交与远程比较；`ask skill update` 会重新锁定条目。
- **篡改检测：** `ask skill info` 和 `ask skill outdated` 会报告与哈希不一致的已安装文件；`ask lock-install --force` 可将其恢复。

### 版本 1 兼容

v1.12.0 之前写入的锁文件（`version: 1`，只有 `url`、`commit` 和 `version`）仍可读取。其中的 `version` 被视为 `ref`，每个条目会在下次 `ask install` 或 `ask lock-install` 时于本地重新解析并升级为 v2 格式；在所有条目升级完之前，文件保持 `version: 1`。来自更新版本 ASK 的锁文件会被拒绝并提示升级；损坏的锁文件会被报告，而不会被悄悄覆盖。

---

## 企业策略

`ask.yaml` 中的 `enterprise` 段可让组织约束安装行为。

| 键 | 作用 |
| :--- | :--- |
| `allowed_sources` | 通配模式（不区分大小写），与 `owner/repo[/path]`（非 GitHub 主机为 `host/owner/repo[/path]`）匹配。不匹配的来源以及本地目录都会被拒绝。`org/*` 和 `org/**` 匹配 `org` 下的一切。 |
| `require_lock` | 恢复操作（不带参数的 `ask install`、`ask lock-install`）必须有 `ask.lock`，且每个 git 条目都必须有固定的 `commit` 和 `integrity`。 |
| `require_check` | `ask lock-install` 会对每个已安装技能运行安全检查，发现严重问题即失败。 |
| `private_registry` | GitHub Enterprise API 基础 URL。在全局 `~/.ask/config.yaml` 中设置时，其主机被信任，可以接收 Enterprise 凭据。 |

与策略无关，每次安装都受信任评分门禁约束：评级 F（存在任何 CRITICAL 发现）始终被阻止，除非传入 `--allow-untrusted`。

---

## .askcheck.yaml

配置 `ask check` 和 `ask audit`：抑制规则与自定义规则。文件所在位置决定了它的可信程度：

| 位置 | 可信度 | 允许的键 |
| :--- | :--- | :--- |
| `--config <file>`；否则为 `~/.ask/askcheck.yaml` | 完全受信任 | `ignore`、`ignore_paths`、`suppressions`、`allow_inline_ignore`、`allow_inline_critical`、`rules`；可抑制任意发现（未知键视为错误） |
| 项目根目录或当前目录下的 `.askcheck.yaml` | 项目配置 | 键相同，但抑制只对 INFO 和 WARNING 发现生效（不能抑制 CRITICAL 或 `CONFIG-*`/`SCAN-*`），`allow_inline_*` 被忽略；使用 `--config`、`--strict` 或扫描远程目标时不加载 |
| 技能目录内（由技能作者附带） | 不受信任 | 最多 20 条简单的 `rules`，以及仅针对 INFO 规则的 `ignore` |

自定义规则的 ID 会带上 `CUSTOM-` 前缀报告，且不得重用内置规则的 ID。

```yaml
ignore: [NET-HTTP]
ignore_paths: ["tests/fixtures/**"]
suppressions:
  - rule: SECRET-GENERIC-TOKEN
    path: "examples/*.py"
    reason: 文档中的示例凭据
allow_inline_ignore: false     # 在 --ci 下也采纳 ask:ignore 注释（仅限完全受信任的配置）
allow_inline_critical: false   # 允许 ask:ignore 注释屏蔽 CRITICAL（仅限完全受信任的配置）
rules:
  - id: INTERNAL-HOST           # 报告为 CUSTOM-INTERNAL-HOST
    pattern: 'internal\.example\.corp'
    severity: warning
    description: Reference to an internal host
```

被抑制的发现始终会单独报告。完整模型与全部规则 ID 见[安全规则](security-rules_zh.md#抑制发现)。

---

## 环境变量

| 变量 | 说明 |
| :--- | :--- |
| `ASK_GITHUB_TOKEN` | ASK 专用的 GitHub 令牌，优先于 `GITHUB_TOKEN` 和 `GH_TOKEN` |
| `GITHUB_TOKEN` / `GH_TOKEN` | GitHub 令牌（提高 API 限额、访问私有仓库） |
| `GH_ENTERPRISE_TOKEN` / `GITHUB_ENTERPRISE_TOKEN` | 用于受信任 GitHub Enterprise 主机的令牌 |
| `ASK_GIT_HOSTS` | 额外受信任的 Enterprise / git 主机（`host[:port]`，以逗号或空格分隔），这些主机可以接收 Enterprise 凭据 |
| `ASK_NO_GH_AUTH` | 设为任意值后，ASK 不再向 GitHub CLI（`gh auth token`）获取令牌 |

**哪个主机拿到哪个令牌。** 凭据在运行时解析，并且只会发送给允许接收它的主机：

- `github.com`、`api.github.com` 和 `raw.githubusercontent.com` 依次使用 `ASK_GITHUB_TOKEN`、`GITHUB_TOKEN`、`GH_TOKEN`，最后是 `gh auth token --hostname github.com`。
- **受信任的** Enterprise 主机依次使用 `GH_ENTERPRISE_TOKEN`、`GITHUB_ENTERPRISE_TOKEN`，最后是 `gh auth token --hostname <host>`。满足以下任一条件的主机才受信任：它是**全局** `~/.ask/config.yaml` 中某个 `base_url` 或 `enterprise.private_registry` 的主机；它列在 `ASK_GIT_HOSTS` 中；或者是在当前命令行中输入的（`ask repo add --base-url …`、`--token`）。
- 其他主机一律拿不到任何凭据。项目的 `ask.yaml`（可能来自克隆下来的仓库）无法把您的令牌引向它指定的主机。

令牌传给 git 时只通过限定在环境中的 HTTP 头；git 永远不会弹出凭据提示，错误输出中的令牌也会被隐去。

```bash
export GITHUB_TOKEN=ghp_xxxxxxxxxxxx   # 或者：gh auth login
ask search browser
```

---

## 默认来源

除非您将其移除，ASK 会自动包含以下来源：

| 名称 | 类型 | URL |
| :--- | :--- | :--- |
| `featured` | registry | `yeasy/awesome-agent-skills/registry/index.json` |
| `anthropics` | dir | `anthropics/skills/skills` |
| `openai` | dir | `openai/skills/skills` |
| `composio` | dir | `ComposioHQ/awesome-claude-skills` |
| `vercel` | dir | `vercel-labs/agent-skills` |
| `openclaw` | dir | `openclaw/openclaw/skills` |

添加自定义来源请参见[技能来源](skill-sources_zh.md)。

---

## ~/.ask 下的文件

| 路径 | 用途 |
| :--- | :--- |
| `~/.ask/config.yaml`、`~/.ask/ask.lock`、`~/.ask/skills/` | 全局范围 |
| `~/.ask/repos/` | 搜索索引，包含各来源的 `SKILL.md` 文件（`ask repo sync`）；每个仓库的锁位于 `~/.ask/repos/.locks/` |
| `~/.ask/use/` | `ask use` 下载的技能，一周未使用即删除 |
| `~/.ask/cache/` | GitHub API 与搜索缓存 |
| `~/.ask/locks/` | 更新 `ask.yaml` / `ask.lock` 及后台同步时使用的进程间锁 |
| `~/.ask/askcheck.yaml` | 个人的受信任扫描器配置 |
| `~/.ask/ask.pid`、`~/.ask/ask.log`、`~/.ask/ask.url` | 后台服务（`ask service`）：PID、日志、私有登录链接 |

---

## 最佳实践

1. **提交两个文件**：把 `ask.yaml` 和 `ask.lock` 纳入版本控制，并在 CI 中用 `ask lock-install` 恢复。
2. **不要编辑 `ask.lock`**：交给 ASK 管理。
3. **先审查再更新**：在 `ask skill update` 之前先运行 `ask skill outdated`。
4. **固定版本**：关键技能使用 `source@tag`；需要升级时用 `ask skill update --latest` 主动升级。
5. **令牌不进文件**：使用 `GITHUB_TOKEN` 或 `gh auth login`。
