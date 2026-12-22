# ASK 架构

本文介绍 ASK（Agent Skills Kit，AI Agent 技能包管理器）的技术架构。

## 系统概览

ASK 是一个单一的 Go 二进制程序：它从 Git 仓库和注册表解析技能，校验后以原子方式安装到项目（或 `~/.ask`）中，再链接到每个 Agent 的技能目录。Web UI 和桌面应用调用的也是同一个 CLI。

```mermaid
graph LR
    subgraph "User Interface"
        direction TB
        CLI[Terminal / CLI]
        GUI[Web UI / Desktop]
    end

    subgraph "ASK Core"
        direction TB
        Res[Source Resolver]
        Inst[Install Pipeline]
        Sec[Scanner & Trust Score]
        Config[ask.yaml]
        Lock[ask.lock v2]
    end

    subgraph "Sources"
        GitHub[GitHub / Git hosts]
        Registry[Registries & SkillHub]
    end

    subgraph "Agent Environment"
        direction TB
        Project[.agents/skills/]
        Global[~/.ask/skills/]
        Agents{19 Agents}
    end

    CLI --> Res
    GUI -->|subprocess| CLI
    Res <-->|index, trees API| GitHub
    Res <-->|JSON API| Registry
    Res --> Inst
    Inst -->|exact commit| GitHub
    Inst -->|gate| Sec
    Inst <-->|read/write| Config
    Inst <-->|pin & verify| Lock
    Inst -->|atomic rename| Project
    Inst -->|atomic rename| Global
    Project -.->|symlinks| Agents
    Global -.->|symlinks| Agents

    style Inst fill:#4a9eff,color:white
    style Sec fill:#ff6b6b,color:white
    style Agents fill:#90ee90,color:black
```

## 核心组件

### 1. 命令行层（`cmd/`）

命令基于 [Cobra](https://github.com/spf13/cobra) 构建，每个文件对应一个命令。`ask install`、`list`、`search`、`info`、`uninstall`、`update`、`check` 和 `sync` 是 `ask skill …` / `ask repo sync` 在根级别的快捷方式。

```
cmd/
├── root.go              # 根命令、全局参数（--global、--offline、--log-level）、帮助
├── skill.go, repo.go    # 父命令
├── install.go           # 安装 / 恢复（调用 internal/installer）
├── lock_install.go      # 严格按锁文件恢复（类似 npm ci）
├── update.go, outdated.go
├── uninstall.go, list.go, info.go, search.go, sync.go
├── check.go             # 安全扫描、报告、退出码
├── audit.go             # 已安装技能的审计
├── score.go             # 信任评分
├── create.go, test.go, prompt.go, publish.go
├── init.go, quickstart.go, doctor.go, benchmark.go
├── serve.go, service*.go, gui*.go   # Web 服务器、后台服务、桌面版
├── completion.go, version.go
└── utils.go             # 信号处理（退出码 130）、交互确认、信任门禁参数
```

### 2. 内部包（`internal/`）

| 包 | 职责 |
| :--- | :--- |
| `repository` | **来源解析器**：把任意输入转换为规范的 `Source`；仓库列举以及注册表 / SkillHub 抓取 |
| `installer` | **安装流水线**：锁文件比对、抓取计划、校验、暂存、原子替换、链接、记录；更新检查 |
| `git` | 统一的加固 git 执行器：精确提交的稀疏抓取、`ls-remote`、路径限制、凭据注入 |
| `github` | 来源描述解析、GitHub API 客户端（trees、仓库信息、限流）、运行时令牌解析 |
| `config` | `ask.yaml`、`ask.lock`（v1 与 v2）、Agent 定义、企业策略、`~/.ask/locks` |
| `filesystem` | 内容哈希（`h1:`）、进程间文件锁、原子目录替换、安全复制（绝不复制 `.git`） |
| `skill` | SKILL.md 解析与校验、扫描器及其规则、抑制机制、信任评分、JSON/SARIF/HTML/Markdown 报告 |
| `cache` | 支持按条目 TTL 的 API 响应缓存；仓库克隆缓存与索引（`~/.ask/repos`） |
| `skillhub` | SkillHub 搜索与查询客户端 |
| `server` | Web UI 与桌面应用使用的 HTTP 服务器 |
| `service` | 后台服务的 PID 管理与进程校验 |
| `app` | Wails 桌面应用的胶水代码（仅桌面构建） |
| `ui` | 进度条、日志，以及用于打印不可信文本的 `Sanitize` |

## 来源解析

所有指定技能的方式都经过 `repository.Resolver.Resolve`，产出一个 `Source`：类型（`git` 或 `local`）、规范克隆 URL、主机/所有者/仓库、仓库内路径、ref，以及该名称是否经远程解析。

```mermaid
graph TD
    In[Input] --> L{Local path?}
    L -->|./, ../, ~/, /| Local[Local directory<br/>must contain SKILL.md]
    L -->|no| U{URL?}
    U -->|https://, git@, github.com/| Spec[Parse URL<br/>tree/blob ref and path]
    U -->|no| S{Contains '/'?}
    S -->|yes| C{Configured repo name?}
    C -->|exact, longest match| Repo[Locate skill via index or trees API]
    C -->|no| GH[owner/repo/path@ref]
    S -->|no| B{Exactly one match<br/>in local index?}
    B -->|yes| Repo
    B -->|several| Amb[Error: list candidates]
    B -->|none| Reg{Listed in a<br/>configured registry?}
    Reg -->|yes| GH
    Reg -->|no| Hub[SkillHub lookup<br/>Remote = needs confirmation]
```

它取代了早期版本中几处各自拼接 URL 的代码，那些代码可能记录下无法克隆、甚至可被攻击者抢注的 URL。只有当输入与已配置仓库的名称或 URL 完全一致时，才会安装整个仓库。缓存中过期（超过 24 小时）的仓库在使用前会通过共享的缓存克隆刷新。

## 安装流水线

```mermaid
sequenceDiagram
    participant U as User
    participant R as Resolver
    participant P as Installer
    participant G as Git
    participant S as Scanner
    participant FS as File System
    participant L as ask.yaml / ask.lock

    U->>R: ask install anthropics/pdf
    R-->>P: Source{url, path, ref}
    P->>L: Compare with lock (no-op / conflict / pin)
    P->>P: Enterprise policy, SkillHub confirmation
    P->>G: Fetch once per (repo, ref): shallow, sparse, exact commit
    G-->>P: Checkout at commit
    P->>P: Verify path containment, SKILL.md, integrity vs lock
    P->>FS: Copy into staging dir (.ask-staging, no .git)
    P->>S: Trust score of the staged files
    S-->>P: Grade (F always blocks)
    P->>FS: Atomic rename into .agents/skills/<name>
    P->>FS: Link into agent directories
    P->>L: Record source and pin commit + h1 hash (under ~/.ask/locks)
    P-->>U: Installed (exit 0) / failed (exit 1) / interrupted (exit 130)
```

关键特性：

- **可复现。** `ask.lock` v2 锁定克隆 URL、路径、ref、完整提交以及 `h1:` 内容哈希。恢复操作（不带参数的 `ask install`、`ask lock-install`）会抓取锁定的提交并校验哈希；名称永远不会被重新远程解析。
- **精确。** ref 不存在即报错，绝不回退到 `HEAD`。抓取会按仓库/ref 分组，即使安装很多技能，每个仓库/ref 也只抓取一次。
- **原子。** 文件先暂存在技能目录内隐藏的 `.ask-staging` 文件夹中（同一文件系统），再重命名到位；旧版本会被移到一旁，任何步骤失败都会恢复。失败或 Ctrl-C 不会留下残缺目录；过期的暂存目录会在之后被清理。
- **幂等。** 相同来源和版本的重复安装不做任何改动，`ask.lock` 保持不变；同名但来源或版本不同时需要 `--force`。
- **串行化。** 更新 `ask.yaml` / `ask.lock` 时会在 `~/.ask/locks` 下获取进程间锁（Unix 上使用 flock，其他平台使用独占锁文件）。仓库缓存克隆也有各自的锁。

`ask update` 和 `ask outdated` 读取 `ask.lock`，并行使用 `git ls-remote` 查询远程（无需克隆，也不在已安装技能中运行 git），再通过同一条流水线安装更新。

### Git 加固

所有 git 命令都经由同一个执行器：不弹出终端提示（`GIT_TERMINAL_PROMPT=0`、`GCM_INTERACTIVE=never`、不使用 askpass、SSH 批处理模式），禁用仓库钩子和 fsmonitor，不做 CRLF 转换，并把 stderr 整理成可操作的错误信息。令牌只通过限定在环境中的 `http.<host>.extraHeader`（`GIT_CONFIG_COUNT`）传递，并从输出中隐去。`git@` 和 `ssh://` 输入会被规范化为 `https://` 克隆 URL；`file://` 远程地址只在测试中接受。检出时使用 `core.eol=lf` 和 `core.symlinks=false`，并且不加载全局属性，因此内容哈希在所有平台上完全一致。ASK 安装需要 git 2.25+（私有仓库需要 2.31+；稀疏检出需要 2.35+，更旧的版本会检出整个提交）。

### 凭据

令牌在运行时解析，绝不写入磁盘。由一条规则决定哪个主机可以拿到哪种凭据：GitHub 令牌（`ASK_GITHUB_TOKEN`、`GITHUB_TOKEN`、`GH_TOKEN`、`gh auth token`）只发送给 `github.com`、`api.github.com` 和 `raw.githubusercontent.com`；Enterprise 令牌（`GH_ENTERPRISE_TOKEN`、`GITHUB_ENTERPRISE_TOKEN`、`gh auth token --hostname`）只发送给通过全局 `~/.ask/config.yaml`、`ASK_GIT_HOSTS` 或当前命令行明确信任的主机；其他主机一律拿不到任何凭据。主机按精确匹配（含端口），仿冒的主机名拿不到任何东西。旧版 `ask.yaml` 中的令牌只在本次运行中使用，并在下次保存时删除。

## 安全扫描器与信任评分

```mermaid
graph LR
    D[Skill dir] --> W[Walk: skip only root .git<br/>nested .git flagged]
    W --> T{Entry type}
    T -->|symlink| SL[FILE-SYMLINK*]
    T -->|FIFO/device| SP[FILE-SPECIAL, never opened]
    T -->|regular| K[Sniff content]
    K -->|text / UTF-16 / NUL tricks| N[Normalize:<br/>NFKC, homoglyphs, continuations]
    N --> R[Line rules + multi-line<br/>state machines]
    K -->|executable / binary| EX[FILE-EXECUTABLE-BINARY<br/>printable strings scanned]
    K -->|image / archive| AR[Printable strings +<br/>appended data scanned]
    R --> SUP[Suppressions:<br/>trusted, project, bundled INFO, inline]
    SUP --> RES[CheckResult: findings + suppressed]
    RES --> REP[console / JSON / SARIF / HTML / Markdown]
    RES --> SC[Trust score]
```

- `ask check`、`ask audit`、`ask skill score` 和安装门禁共用同一个扫描器。每条规则都有 ID、级别、分类、说明和修复建议，见[安全规则](security-rules_zh.md)。
- 防绕过：按内容分类文件（NUL 字节无法伪装文本；二进制与媒体文件扫描可打印字符串；附加在图片和压缩包末尾的数据会被扫描）；只跳过根目录的 `.git`；规范化文本（续行、`$IFS`、引号拼接、NFKC、形近字）；超长行在压缩后的副本上匹配；并用逐文件的状态机识别先下载后执行、多行反弹 Shell 和环境变量外泄。`dataflow.go` 沿赋值跟踪 Python 与 JavaScript 中的值，识别“执行下载的代码”和“发送凭据”。针对文字指令的规则（`rules_prose.go`）在规范化后的文本上匹配。实测结果见[检测效果](detection_zh.md)。
- 失败即关闭：无法读取的内容、64 MiB / 50,000 个文件的扫描预算以及每个技能的时限（`--timeout`，默认 60 秒，安装门禁为 30 秒）都会产生 CRITICAL 级别的 `SCAN-*` 发现，退出码为 2。
- 配置的信任模型：`--config` 和 `~/.ask/askcheck.yaml` 完全受信任；项目根目录或工作目录下的 `.askcheck.yaml` 只能抑制 INFO/WARNING，并在 `--strict` 和远程目标下被忽略；技能目录内的 `.askcheck.yaml` 最多添加 20 条简单规则，且只能屏蔽 INFO。`CONFIG-*`/`SCAN-*` 发现只能由完全受信任的配置抑制，自定义规则 ID 一律带 `CUSTOM-` 前缀，行内注释只在本地、非 CI 的扫描中生效（除非设置了 `allow_inline_ignore`）。被抑制的发现始终会报告。信任评分忽略一切抑制。
- 信任评分 = 安全（45%）、透明度（20%）、质量（20%）和发布者（15%，未知时跳过）的加权平均。任何 CRITICAL 发现或扫描失败都会强制评级为 F，总分封顶 59；WARNING 使评级最高为 B，提示词注入和外泄类最高为 C。除非使用 `--allow-untrusted`，评级 F 始终阻止安装。
- 密钥在扫描时即被脱敏，每个报告渲染器还会再次脱敏。

## Web UI 服务器

`ask serve`（以及桌面应用）内嵌了 Web UI。浏览器本身不执行任何 CLI 逻辑：API 处理器在项目根目录中以子进程方式调用 `ask`，因此 Web UI 同样经过解析器、信任门禁和锁文件处理。

```mermaid
graph LR
    L[Login link ?token=] -->|session cookie| B[Browser page<br/>served by this process]
    B -->|X-Ask-Token + same Origin| M[Middleware]
    M --> H[Host check<br/>loopback only]
    H --> O[Origin allowlist]
    O --> T[API token<br/>constant-time]
    T --> API[/api/* handlers/]
    API -->|subprocess, 5 min timeout| CLI[ask CLI]
```

| 层 | 作用 |
| :--- | :--- |
| 仅绑定回环地址 | 只监听 `127.0.0.1`；先绑定成功再公布 URL |
| 登录链接 | `/?token=<启动令牌>` 设置 `HttpOnly`、`SameSite=Strict` 的会话 Cookie；只有带该 Cookie 的请求才能拿到携带 API 令牌的 `index.html` |
| Host 校验 | 拒绝非回环的 `Host` 头（防 DNS 重绑定） |
| Origin 白名单 | 只允许本服务器自身（或 Wails WebView）的源，其他一律拒绝 |
| API 令牌 | 每次启动生成 32 字节随机令牌，嵌入 `index.html`，每个 `/api/` 调用都必须在 `X-Ask-Token` 中携带 |
| 安全响应头 | 严格的 CSP（仅 `'self'`，禁止内联脚本）、`frame-ancestors 'none'`、`nosniff`、COOP/CORP 同源 |
| 处理器 | 只接受不超过 1 MiB 的 JSON 请求体；路径限制会解析符号链接；错误 `detail` 经过清理和脱敏 |

项目根目录是服务器状态（不做进程级 `chdir`）；在 UI 中切换根目录不会创建 `ask.yaml`。`GET /healthz` 返回 `status`、`version` 和 `pid`，`ask service start` 据此确认正在监听端口的正是自己启动的进程；`ask service stop/status` 在发送信号前会确认该 PID 仍属于 ASK 服务。

## 技能来源

```mermaid
graph TB
    Sources[Skill Sources]
    Sources --> Registry[registry: JSON index]
    Sources --> Dir[dir: path in a Git repo]
    Sources --> Topic[topic: GitHub search]
    Sources --> Hub[skillhub: SkillHub API]

    Registry --> R1[featured]
    Dir --> D1[anthropics]
    Dir --> D2[openai]
    Dir --> D3[composio]
    Dir --> D4[vercel]
    Dir --> D5[openclaw]

    style Registry fill:#ffd93d
    style Dir fill:#90ee90
```

`dir` 类型仓库会被克隆一次到 `~/.ask/repos`（先克隆到临时目录再重命名到位，每个仓库单独加锁，损坏时重新克隆），并建立索引用于离线搜索和名称解析。远程列举只需一次 Git Trees API 调用，再并行抓取原始 `SKILL.md`；API 响应（包括“未找到”）按明确的 TTL 缓存。注册表索引从 `main` 或 `master` 分支获取。

## 文件结构

### 项目布局

```
my-agent-project/
├── ask.yaml              # 您请求的内容（来源）
├── ask.lock              # 实际安装的内容（提交 + 哈希）
├── .askcheck.yaml        # 可选的受信任扫描配置
├── .agents/
│   └── skills/           # 已安装技能的中心副本
│       ├── pdf/
│       └── mcp-builder/
└── .claude/skills/pdf -> ../../.agents/skills/pdf   # 仅用于不读取 .agents/skills 的 Agent
```

ASK 1.15 之前创建的项目以 `.agent/skills` 作为存储目录（记录在 `ask.yaml` 的 `agent` 目标中），并为每个 Agent 建立链接。可用 `ask migrate` 迁移。

不支持符号链接时，技能会被复制到各 Agent 目录。

### 用户目录

```
~/.ask/
├── config.yaml, ask.lock, skills/   # 全局范围（--global）
├── repos/                           # 仓库缓存与索引（内含 .locks/）
├── use/                             # ask use 下载的技能，一周未使用即删除
├── cache/                           # GitHub API / 搜索缓存
├── locks/                           # 进程间锁
├── askcheck.yaml                    # 个人的受信任扫描配置（可选）
└── ask.pid, ask.log                 # 后台服务
```

## 构建、测试与发布

- **工具链：** `go.mod` 声明 `go 1.26.0` 并固定 `toolchain go1.27.5`；CI 从 `go.mod` 读取 Go 版本。
- **Make 目标：** `build`（`-trimpath -ldflags "-s -w"`）、`test` 与 `coverage`（带 `-race`）、`lint`（固定版本的 golangci-lint）、`vuln`（govulncheck）、`sec`（gosec，排除项均经过审计）、`check-js`（对 Web UI 执行 `node --check`）、`tidy-check`，以及汇总 CI 全部检查的 `ci`。
- **CI（`ci.yml`）：** 在 Ubuntu、macOS 和 Windows 上带 `-race` 运行测试；lint（`go mod tidy -diff`、golangci-lint）；Web UI JavaScript 检查。`security.yml` 在推送、拉取请求和每周定时运行 `make vuln` 和 `make sec`。所有第三方 Action 都按提交 SHA 固定。
- **发布（`release.yml`）：** 先由 verify 任务检查标签与 `ask version` 一致并运行测试，再由固定版本的 GoReleaser 发布二进制文件、`.deb`/`.rpm` 软件包、校验和以及 Homebrew cask。桌面应用分别为 Linux、Windows 和 macOS（通用二进制）构建，并在发布任何内容之前完成，随附各自的 `ask-desktop-checksums.txt`。工作流默认无任何权限，每个任务只申请所需权限。
- **GitHub Action：** `.github/actions/ask-check` 为当前 runner（Linux/macOS，x64/ARM64）下载发布包，用 `checksums.txt` 校验，运行 `ask check --ci`，根据 SARIF 报告中未被抑制的结果得出输出，并可上传到 Code Scanning。

## 技术决策

### 为什么选择 Go？

1. **单一二进制**：分发简单，除 git 外无运行时依赖
2. **快速**：编译型语言，用 goroutine 并行抓取、搜索和检查更新
3. **跨平台**：一套代码支持 macOS、Linux 和 Windows
4. **优先使用标准库**：哈希、加锁和 HTTP 安全都无需额外依赖

### 为什么选择 Git（以及 GitHub）？

1. **普及**：绝大多数技能已经托管在 Git 仓库中
2. **版本精确**：提交是不可变的标识，可以锁定和校验
3. **高效**：浅克隆、稀疏、不下载多余 blob 的抓取只下载技能目录

### 为什么选择 SKILL.md？

1. **可读**：安装前便于审查
2. **标准化**：遵循 Agent Skills 规范
3. **结构化**：YAML frontmatter 存放元数据，Markdown 存放说明

---

更多细节请参阅：
- [配置指南](configuration_zh.md)
- [安全规则](security-rules_zh.md)
- [SKILL.md 格式](skill-format_zh.md)
- [开发指南](../CONTRIBUTING.md)
