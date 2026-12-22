# ASK Web UI 与桌面应用

ASK Web UI 是一个用于发现、安装和管理 Agent 技能及仓库的可视化界面。它既可以作为本地 **Web 服务器**（`ask serve`）运行，也可以作为基于 [Wails](https://wails.io) 构建的**原生桌面应用**运行。两者底层都调用同一个 CLI，因此每次安装都经过相同的解析器、信任门禁和 `ask.lock`。

![技能管理器](images/skills.png)

## 快速开始

### Web 服务器

```bash
ask serve                 # 管理当前目录中的项目
ask serve ./my-project    # 管理另一个项目
ask serve --port 3000     # 自定义端口（默认 8125）
ask service start         # 在后台运行（见 `ask service`）
```

服务器会先绑定 `127.0.0.1:8125`，成功后才对外公布；端口被占用时报错并以非零状态退出。随后它会打印包含项目和**私有登录链接**的横幅，并通过一个短期存在的私有跳转文件（权限 0600，30 秒后删除）在浏览器中打开该链接（除非指定 `--no-open`），因此令牌绝不会出现在进程命令行中：

```
  ASK Web UI v1.16.0
  ──────────────────

  Project   /home/me/my-project
  Sign in   http://127.0.0.1:8125/?token=…

  The sign-in link is private and works until the server stops; don't share it.

  Press Ctrl+C to stop.
```

打开该链接后，浏览器会通过会话 Cookie 完成登录，令牌也会从地址栏中移除。没有该链接时，页面只会说明如何获取链接，因此同一台机器上的其他用户无法使用这个 UI。链接在服务器停止前一直有效，请像对待密码一样保管它。以后台服务方式运行时，`ask service start` 和 `ask service status` 会打印该链接（它只保存在 `~/.ask/ask.url` 中，不会写入服务日志）。按 Ctrl+C 可优雅关闭服务器。

### 桌面应用

可以从 [Releases](https://github.com/yeasy/ask/releases) 下载预构建应用（macOS 上也可以运行 `brew install --cask yeasy/tap/ask-desktop`），或从源码构建：

```bash
make install-wails   # 安装与 go.mod 中版本一致的 Wails CLI
make build-desktop   # 产物位于 build/bin/
```

桌面应用在不带命令启动时（双击、程序坞或开始菜单）会直接打开图形界面，并重新打开上次使用的项目根目录。它在进程内与服务器通信，因此不需要登录链接。桌面版下载附带 `ask-desktop-checksums.txt`，可用于校验。

## 功能

### 1. 仪表盘
- 直接搜索技能，或点**安装技能**粘贴地址。新项目还可以点选示例，核对来源、当前项目和目标智能体后再安装。
- 换用 Cursor 时，如果看到 **Cursor 0/6**，表示项目共享目录里的 6 个技能在 Cursor 目录中都没有同名项。点**关联技能**，勾选需要的技能并确认即可。ASK 会使用本地副本，无需重新下载。遇到文件冲突，原文件会保留，对应行会显示原因，其余技能照常处理。
- 一览**已安装技能**、**已配置仓库**和**已同步仓库**的数量。
- **快捷操作：**扫描并导入本地技能、浏览技能、同步全部仓库、管理 Agent。
- **扫描 → 导入** 通过真正的安装器安装本地技能文件夹，效果与 `ask install ./folder` 完全相同：会运行信任检查（F 级会被阻止，并显示导致阻止的发现），技能以 `source: local` 记录到 `ask.lock`，并链接到已启用和自动检测到的智能体，跳过明确禁用的目标。已安装的技能或名称冲突会被报告，而不会覆盖任何内容。

![仪表盘](images/dashboard_zh.png)

**检查项目**会在本机对照项目配置和智能体指南，指出可能失效的路径、脚本及行号。前后端测试入口不同时，按改动范围选用。选择指南标签，核对预览后点**复制**、**创建**或**追加到**。已有文字保留，过期内容需自行核对和修改。项目或指南发生变化时，请重新预览。项目目录和脚本不会被自动移动或执行。

![项目结构与智能体指南](images/project-guide_zh.png)

### 2. 技能
- **搜索**：先查已同步的仓库缓存，再查已配置的来源；失败或超时的来源以警告形式显示，不会导致整个搜索失败。
- **安装**：从搜索结果安装，也可以粘贴 `https://` GitHub URL 或 `owner/repo[/path][@ref]`。仅能通过 SkillHub 找到的技能，安装前会请您确认。
- 名称完全一致的结果优先显示，每次展示 30 项。已安装的技能可直接查看详情。遇到来自其他仓库的同名项，可点**已存在同名技能**查看本地版本。
- 安装完成后，提示中会显示实际技能名、关联的智能体和可用的信任评级。点**查看详情**即可阅读技能说明。
- **卸载**：带确认对话框；与 `ask uninstall` 一样完全移除技能（存储副本、Agent 链接和清单记录）。
- **详情**：渲染后的 `SKILL.md`、技能文件列表，以及该技能已链接到哪些 Agent；还可以把已安装的技能链接到另一个已启用的 Agent，无需重新下载。符号链接形式的技能（Agent 目录链接到中心存储）同样可以列出和查看。
- **筛选**：按 Agent 筛选已安装技能。

详情顶部显示记录的技能来源，可直接打开锁定提交的 GitHub 原文。本地文件与 `ask.lock` 有差异时，更新前先保留需要的改动。没有可用哈希时显示无法核对。

![技能详情](images/skill-detail_zh.png)

### 3. 仓库
- 查看已配置的仓库，包括 **来源**（`owner/repo` 及路径）、易读的 **类型**（Folder、Registry、Search、SkillHub）以及 **上次同步时间**（注册表和搜索为实时查询，显示为“—”）。
- 通过 `owner/repo[/path]` 或完整的 GitHub URL 添加仓库，可同步单个或全部仓库，也可通过每行的图标操作移除仓库。

![仓库管理](images/repos.png)

### 4. Agent
- 以产品名称（Claude Code、GitHub Copilot、Gemini CLI 等）列出**所有受支持的 Agent**（19 个），可为当前项目逐个启用或停用。每个文件夹只对应一项：共享存储显示为 **Project store**（`.agents/skills`），排在最前。Codex、Cursor 等直接读取它的智能体标注为**直接读取项目存储目录**，无需开关；接着列出已启用的智能体，各组内按名称排序。启用 Agent 时会保留存储目标。

![为 Cursor 选择项目技能](images/link-skills_zh.png)

### 5. 设置

![设置](images/settings.png)

- **主题**（跟随系统、浅色、深色）、**语言**（English、中文）和**自动刷新间隔**。
- **项目根目录**：UI 所管理的 `ask.yaml` 与 Agent 目录所在的目录；位于主目录下的路径显示为 `~/…`，编辑时也可以使用 `~`。切换根目录不会在那里创建 `ask.yaml`；只有当您实际修改设置时才会写入，位于项目内的 `skills_dir` 会以相对路径保存。
- **清除缓存**：清除 GitHub API 与搜索结果缓存以及仓库索引。已克隆的仓库会保留；如需刷新请使用 **同步**。

键盘支持：`/` 聚焦搜索框，`Escape` 关闭对话框，对话框打开时焦点不会移出。

## 安全模型

服务器只监听回环地址。只有打开过登录链接的浏览器才能获得 UI，并且每个 API 调用都必须证明自己来自本进程提供的页面：

| 防护措施 | 说明 |
| :--- | :--- |
| 每次启动生成的登录链接 | `ask serve` 打印带有随机启动令牌的 `http://127.0.0.1:<port>/?token=…`。令牌有效时，服务器设置一个 `HttpOnly`、`SameSite=Strict` 的会话 Cookie（按端口命名）并重定向到 `/`，令牌不会留在历史记录或 `Referer` 头中。只有持有该 Cookie 的浏览器才能拿到 `index.html`。 |
| 每次启动生成的 API 令牌 | 另一个 32 字节随机令牌，嵌入 `index.html`。每个 `/api/` 请求都必须在 `X-Ask-Token` 头中携带它（常量时间比较）。其他本地网页无法读取该页面，因此拿不到令牌。 |
| 同源校验 | 若请求的 `Origin` 不是服务器自身的 `http://127.0.0.1:<port>`、`http://localhost:<port>` 或 `http://[::1]:<port>`（桌面应用中为 Wails 的源），请求会被拒绝。 |
| 防 DNS 重绑定 | `Host` 头不是回环名称或地址的请求会被拒绝。 |
| 严格的内容安全策略（CSP） | 脚本、样式和连接只允许来自 `'self'`；禁止内联脚本；`object-src 'none'`、`base-uri 'none'`、`frame-ancestors 'none'`。图片还可以来自 GitHub 头像。 |
| 安全渲染 | UI 使用 `textContent` 构建 DOM（不使用 `innerHTML`）；`SKILL.md` 由纯 DOM 的 Markdown 渲染器渲染，只允许 `http(s)` 链接。 |
| 受限的文件访问 | 读取文件时会解析符号链接，且路径必须位于技能目录之内。 |
| 有界的工作量 | 请求体限制为 1 MiB 且必须是 JSON；CLI 子进程在项目根目录中运行，5 分钟后会被终止。 |

`GET /healthz`（无需令牌）返回 `{"status": "ok", "service": "ask", "version": "…", "pid": …}`；`ask service start` 用它确认正在响应的正是自己启动的进程。

### API 约定

- 错误以 JSON 返回：`{"error": "…", "detail": "…"}`。`detail` 是经过清理、已隐去密钥的 CLI 输出摘要。
- 安装经 SkillHub 解析的名称时返回 `409` 且带 `"code": "confirmation_required"`；UI 会询问您，确认后再重试。
- `GET /api/project/guide?lang=zh` 预览，可加 `target=CLAUDE.md` 选择现有指南。向同一地址提交 `POST` 与预览的 `{"revision":"…"}` 应用建议。服务端重新生成内容，预览过期返回 `409`。
- `GET /api/skills/search` 返回 `{"results": [...], "source": "local" | "remote", "warnings": [...]}`；可安装的结果带有精确的 `install` 引用。若为空，请先同步来源。`GET /api/skills` 的每一项同样带有 `install` 引用。
- `POST /api/skills/install` 接受技能名称、`owner/repo[/path][@ref]` 或 `https://` URL；参数形式的输入和本地路径会被拒绝。单个技能安装成功时还会返回 `name`、`outcome` 和可选的 `grade`，以及至多三条安全警告 `warnings`（其余数量见 `more_warnings`）。
- `POST /api/skills/link` 携带 `{"name": "…", "agent": "…"}`，把已安装的技能链接到另一个已启用的 Agent，无需重新下载。若目标位置已有并非 ASK 创建的内容，返回 `409`；若技能未安装，返回 `404` 及 `"code": "not_installed"`。若提供了 `project_root` 和 `skills_dir`，目标与确认时不一致会返回 `409`。
- 卸载未安装的技能返回 `404`。
- `POST /api/skills/import` 通过安装器安装扫描到的本地文件夹，并像安装接口一样返回 `warnings`。失败时带有 `code`：`already_installed` 或 `conflict`（`409`），`trust_blocked`（`422`，附带 `grade`、`score` 和至多三条 `blockers`），`not_a_skill` 或 `invalid_name`（`422`），`policy_blocked`（`403`）。
- `GET /api/config` 包含 `display_names`（Agent 键名 → 产品名称）、`store_target`、`project_root` 及其以 `~` 缩写的 `project_root_display`，以及每个工具目标的 `display_name` 和 `shared_with`（例如存储目标与 `antigravity` 共享）。`GET /api/repos` 返回的仓库带有 `last_synced`。
