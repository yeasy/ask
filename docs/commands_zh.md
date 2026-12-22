# 命令参考

所有 ASK 命令的完整参考手册。以 `ask <command> --help` 输出的参数列表为准。

**快捷命令。** `ask install`（别名 `ask add`、`ask i`）、`ask list`、`ask search`、`ask info`、`ask uninstall`、`ask update`、`ask outdated` 和 `ask check` 分别是对应 `ask skill …` 命令的快捷方式；`ask sync` 是 `ask repo sync` 的快捷方式。`ask skills` 是 `ask skill` 的别名。

在项目目录运行 `ask install anthropics/pdf`，再运行 `ask list`。`pdf` 行的 `AGENTS` 列显示 `Shared`，表示 Codex、Cursor 等读取 `.agents/skills` 的智能体都能使用它。使用 Claude Code 时，请加上 `--agent claude`。首次安装会自动初始化项目。也可以用 `ask serve` 打开图形界面。直接运行 `ask` 可查看常用操作，有锁定技能时会提示如何恢复和检查更新。用 `ask --help` 查看全部命令。

---

## ask init

首次安装前可运行此命令，选择一个或多个智能体和可选的入门技能包。

```bash
ask init        # 交互式设置
ask init --yes  # 非交互式，使用默认值
```

**参数：**
- `--yes, -y`：非交互式模式，使用默认值

**功能说明：**
- 引导您选择所用的 AI Agent；项目中已存在的 Agent 目录会被自动检测并预先勾选
- 在当前目录创建 `ask.yaml` 和 `.agents/skills/` 目录（若 `ask.yaml` 已存在则不做任何事）
- 可选安装入门技能包（`essentials` 或 `developer`，见 [`ask quickstart`](#ask-quickstart)）；技能包中任一技能安装失败时以非零状态退出

取消勾选已检测到的智能体，ASK 会在 `ask.yaml` 中将其标为禁用。即使智能体目录还不存在，也可以提前选中。使用 `--yes` 会跳过选择，保留自动检测。

---

## ask migrate

ASK 1.15 之前创建的项目把技能存放在 `.agent/skills`，几乎每个 Agent 都需要链接。此命令把它们移到大多数 Agent 会直接读取的 `.agents/skills`。

```bash
ask migrate --dry-run   # 预览改动
ask migrate
```

- 只移动 `ask.yaml` 或 `ask.lock` 中记录的技能，其余内容原样保留并列出
- 移除不再需要的链接，更新其余链接（如 Claude Code 的链接），并在 `ask.yaml` 中记录新的存储目录
- 有文件冲突时不做任何改动；任一步骤失败都会恢复原状

旧版 ASK 不认识新的存储目录，因此项目成员应先升级。不迁移的话，现有项目仍照常工作。

---

## 技能管理命令

```mermaid
stateDiagram-v2
    [*] --> Search
    Search --> Check: Review
    Check --> Install: Trusted
    Install --> List: Verify
    Install --> Info: Provenance
    List --> Outdated: New version?
    Outdated --> Update
    List --> Uninstall: Not needed
    Update --> [*]
    Uninstall --> [*]
```

所有技能相关命令都在 `ask skill` 下：

### ask skill search

```bash
ask search                       # 浏览前 20 项
ask search mcp                   # 优先查本地索引
ask search pdf --local           # 只查本地缓存
ask search pdf --remote          # 查询配置的远程来源
ask search mcp --min-stars 100 --json
ask search react testing         # 须包含每个词，顺序不限
ask search automation --limit 0  # 显示全部结果，默认只显示前 20 项
```

本地搜索和安装补全只使用当前配置的来源及其指定目录。缺少来源记录时可以查看缓存，先同步对应仓库再从结果安装。手动按裸名安装仍会查询共享索引，需要指定来源时请使用完整地址。

默认先查本地缓存，首次使用且没有索引时会运行 `ask repo sync`。没有匹配时，再联网查询缓存未覆盖的来源（注册表、Topic 以及一天内未同步的仓库），最多并行查询 5 个。缓存超过三天时，ASK 会在后台刷新。`--local` 或 `--offline` 只读缓存，即使缓存为空或已过期也不会联网。需要刷新时，在联网后运行 `ask repo sync`。`--remote` 不能与这两个选项同时使用。

在终端中，搜索结果带有编号。输入一个或多个编号（`1` 或 `1 3`）即可安装对应技能，信任门禁照常生效；直接按回车则跳过。通过管道输出或使用 `--json` 时，不显示编号，也不提问。

空格、连字符和下划线等价，因此 `react best practices` 能找到 `react-best-practices`。结果依次为：名称完全匹配、前缀匹配、名称包含整个短语、名称包含每个词、名称包含部分词、仅描述匹配。同一组内优先显示 GitHub 星标较多的技能。`--min-stars` 可指定最低星标数。终端宽度放不下表格时，每项结果分行显示。未指定 `--limit` 时，`--json` 输出全部匹配项。

- `SOURCE` 优先显示可用于安装的 GitHub 路径，否则显示来源名称。遇到同名技能时，核对路径后再安装，例如 `ask install github.com/anthropics/skills/skills/pdf`。
- `INSTALLED` 的 ✓ 表示当前范围已记录该技能。有来源记录时还会比对仓库和目录。`--global` 用于查看全局安装状态。
- `--json` 在标准输出返回全部匹配项的数组，空结果为 `[]`。每项包含 `name`、`source`（来源名称）、`installed`、`stars`、`description`。可选的 `install_ref` 是可直接作为单个参数传给 `ask install` 的路径。缺少该字段时，请先核对来源。同步进度和警告写入标准错误。

---

### ask skill install

安装一个或多个技能。所有输入形式都经过同一个解析器，最终落实为精确的来源：克隆 URL、仓库内路径和 ref。

```bash
ask skill install <source>... [flags]
ask skill install                 # 按 ask.lock（或 ask.yaml）恢复全部技能
```

**来源形式：**

| 形式 | 示例 |
| :--- | :--- |
| 根目录即为技能的仓库 | `op7418/Youtube-clipper-skill` |
| 仓库中的技能目录 | `anthropics/skills/skills/pdf` |
| 固定到标签、分支或完整提交 SHA | `anthropics/skills/skills/pdf@v1.0.0` |
| GitHub 网页 URL | `https://github.com/anthropics/skills/tree/main/skills/pdf` |
| 克隆 URL | `https://github.com/owner/repo.git`、`git@github.com:owner/repo.git` |
| 已配置仓库中的技能（见 `ask repo list`） | `anthropics/pdf` |
| 本地索引中的技能名（见 `ask repo sync`） | `pdf`、`pdf@v1.0.0` |
| 本地目录 | `./my-skill`、`~/skills/my-skill` |
| 整个已配置仓库（名称或 URL 完全一致） | `anthropics`，或 `--repo anthropics` |

单独的技能名必须在本地索引中恰好匹配一个技能；名称有歧义时会列出所有候选。索引中没有的名称会到已配置的注册表（如默认的 `featured`）中查找。只能在 [SkillHub](https://www.skillhub.club) 上找到的名称会通过远程解析，需要确认（交互式提示或 `--yes`）。不含 `SKILL.md` 的目标会被拒绝（如果其中有嵌套技能，错误信息会列出它们）。

**示例：**

```bash
ask skill install anthropics/pdf                                   # 来自已配置的仓库
ask skill install anthropics/skills/skills/pdf@v1.0.0              # 显式路径并固定版本
ask skill install https://github.com/anthropics/skills/tree/main/skills/pdf
ask skill install --repo anthropics pdf docx xlsx --agent claude,cursor  # 多个技能、指定 Agent
ask skill install --repo anthropics pdf                            # 从某仓库安装一个技能
ask skill install --repo anthropics                                # 安装某仓库的全部技能
ask skill install anthropics/skills/skills/pdf@v2.0.0 --force      # 替换为其他版本
```

**参数：**
- `--agent, -a`：目标 Agent（逗号分隔或重复使用；支持 19 种，如 `claude`、`cursor`、`codex`）
- `--global, -g`：安装到全局目录（`~/.ask/skills`）
- `--repo, -r`：从指定的已配置仓库安装（不指定名称时安装全部技能）
- `--force`：替换来源或版本不同的已安装技能、被本地修改过的副本、并非由 ASK 安装的目录，或 Agent 技能目录中真实存在的（非符号链接）文件或文件夹
- `--yes, -y`：不提示；确认安装经远程注册表（SkillHub）解析的技能
- `--min-score`：可接受的最低信任评级，`A`–`F`（默认 `D`）
- `--allow-untrusted`：即使信任评级低于 `--min-score`（包括 F）也安装，并打印醒目警告
- `--skip-score`：已弃用，等同于 `--allow-untrusted`；信任评分始终会计算
- `--json`：在 stdout 输出每个技能结果的 JSON 报告（见下文）；人类可读输出改到 stderr，退出码不变

**执行流程：**
1. 解析每个来源并与 `ask.lock` 比对。来源和版本相同时会补齐缺少的智能体链接，无需重新下载。同名但来源或版本不同的技能需要用 `--force` 才能替换。
2. 每个仓库/ref 只抓取一次：浅克隆、稀疏、不下载多余 blob，且只获取恰好一个提交。标签、分支或提交不存在即报错，绝不会悄悄回退到默认分支。
3. 校验暂存文件：路径限制、`SKILL.md`、内容哈希以及[信任评分](#ask-skill-score)。评级 F（存在任何 CRITICAL 发现）始终会被阻止，除非指定 `--allow-untrusted`。
4. 将暂存副本以原子方式重命名为 `.agents/skills/<name>/`，并链接到不直接读取 `.agents/skills` 的目标 Agent 的目录。`.git` 永远不会被复制。
5. 在进程间锁保护下，把来源记录到 `ask.yaml`，并把精确提交和内容哈希锁定到 `ask.lock`。

失败或按 Ctrl-C 中断（退出码 130）都不会留下残缺目录。项目安装会把文件暂存在 `.agents/skills/.ask-staging/`，按需创建 `ask.yaml`，并将技能记录到 `ask.lock`。

默认链接到 `ask.yaml` 中启用的智能体和新检测到的智能体，跳过明确禁用的目标。`--agent` 只指定本次安装的目标。想让另一个智能体使用全部锁定技能，可以运行 `ask install --agent claude`，再用 `ask list --agent claude` 验证。技能与智能体同名时，把技能名放在 `--` 后面。比如已配置的 `team` 仓库中有一个名为 `cursor` 的技能，可用 `ask install --repo team --agent codex -- cursor` 安装。

安装需要 git 2.25 或更高版本（私有仓库需要 2.31+；低于 2.35 时会检出整个提交，而不是只检出技能目录）。

**恢复（不带参数）：** 严格按照 `ask.lock` 的记录安装每个技能（没有锁文件时回退到 `ask.yaml`），使用锁定的提交并校验内容哈希。名称永远不会被重新远程解析。被本地修改过的技能会被报告并保留（退出码 1），除非指定 `--force`。另见 [`ask lock-install`](#ask-lock-install)。

**JSON 报告（`--json`）：** 无论是显式指定来源还是恢复，stdout 都只包含一个 JSON 文档：

```json
{
  "schema_version": "1",
  "ok": false,
  "skills": [
    {
      "input": "anthropics/skills/skills/pdf",
      "name": "pdf",
      "status": "installed",
      "message": "Installed pdf",
      "grade": "A",
      "score": 92,
      "source": {"type": "git", "url": "https://github.com/anthropics/skills.git", "path": "skills/pdf", "commit": "e4bb5d9…"}
    },
    {
      "input": "./shady",
      "name": "shady",
      "status": "failed",
      "code": "trust_blocked",
      "message": "refusing to install shady: trust grade F (40/100) is always blocked; …",
      "grade": "F",
      "score": 40,
      "blockers": ["CMD-REV-SHELL: Reverse shell (scripts/connect.sh:2)"],
      "source": {"type": "local", "url": "/home/me/shady"}
    }
  ],
  "summary": {"installed": 1, "updated": 0, "unchanged": 0, "failed": 1}
}
```

- 当且仅当命令以 0 退出时 `ok` 为 `true`。`skills` 为每个请求的技能（恢复时为每个 `ask.lock` 条目）给出一项；`input` 为原样的参数（恢复时为技能名）。
- `status` 为 `installed`、`updated`（替换了已有副本）、`unchanged`（此时 `code` 为 `already_installed`）或 `failed`。
- `failed` 时的 `code` 为以下之一：`conflict`、`local_modifications`、`trust_blocked`、`not_a_skill`、`invalid_name`、`policy_blocked`、`confirmation_required`（经 SkillHub 解析的名称，需加 `--yes` 重试）、`canceled`、`not_found`（仓库、版本、路径或名称不存在）、`network`（无法访问远程仓库或 SkillHub）、`integrity_mismatch`、`unsafe_symlink`、`invalid_input` 或 `failed`（其他情况）。遇到未知的 code 请按 `failed` 处理。
- `message` 为安装器给出的可读说明。技能经过评分时，`grade` 和 `score` 为信任等级与分数（0–100）；`blockers` 列出导致 `trust_blocked` 的发现，`warnings` 列出该技能的安全警告（每条规则一项），安装成功时也会给出。`source` 包含 `type`（`git` 或 `local`）、`url`，以及（如有）`path`、`ref` 和 `commit`。
- 在尝试任何技能之前就失败时（例如未知的 `--agent`、离线模式或没有可恢复的内容），`skills` 为空，并设置 `"error": {"code": "…", "message": "…"}`。
- 在 `schema_version` `"1"` 内只会新增字段和 code；请忽略未知字段。

---

### ask use

免安装试用技能。项目文件、`ask.yaml` 和 `ask.lock` 都不会改动。

```bash
ask use anthropics/pdf "总结 report.pdf" --agent claude  # 启动 Claude Code，并带上技能和任务
ask use anthropics/pdf | pbcopy                          # 复制提示词，粘贴到其他智能体
ask use ./my-skill --agent codex                         # 试用正在编写的技能
```

技能的写法与 `ask install` 安装单个技能时相同，来源策略和信任门禁也相同。

**参数：**
- `--agent, -a`：要启动的智能体，可选 `claude`、`codex`、`gemini`、`opencode`。不指定时，ASK 把包含技能内容的提示词写到标准输出，进度信息写到标准错误
- `--yes, -y`：使用经 SkillHub 找到的技能前不再询问
- `--min-score`、`--allow-untrusted`：与 [`ask skill install`](#ask-skill-install) 相同

下载的文件保存在 `~/.ask/use`，一周未使用即删除。本地技能直接从原目录读取。

---

### ask skill uninstall

从项目中移除技能（使用 `--global` 时从 `~/.ask/skills` 中移除）。

```bash
ask skill uninstall pdf                  # 完全移除 pdf
ask skill uninstall pdf --agent claude   # 只取消 pdf 在 Claude Code 中的链接
ask skill uninstall --global pdf
ask skill uninstall pdf --force          # 同时删除名为 pdf、但并非 ASK 创建的文件夹
```

```
$ ask uninstall pdf
Removed pdf (source + 1 link: Claude Code)
$ ask uninstall pdf --agent claude
Unlinked pdf from Claude Code (kept the source; other agents still use it)
```

**参数：**
- `--agent, -a`：只移除这些 Agent 的链接（如 `claude`、`cursor`）
- `--force`：同时删除与技能同名、但并非 ASK 创建的文件夹或链接
- `--global, -g`：从全局范围卸载

**功能说明：**
- 默认**完全**移除技能：技能存储中 ASK 的副本（`.agents/skills/<name>`）、所有 Agent 目录中的链接，以及 `ask.yaml` 和 `ask.lock` 中的记录
- 使用 `--agent` 时只移除这些 Agent 的链接，保留其他 Agent 直接读取的存储副本。使用 `--global` 或项目仍使用 `.agent/skills` 时，若再没有其他 Agent 链接该技能，存储中的副本和清单记录也会一并删除。指定 `codex` 等直接读取存储目录的 Agent 会报错
- 只删除 ASK 创建的内容：指向其副本的链接，以及内容与副本一致的拷贝。同名的其他文件夹或链接、与锁定哈希不一致的副本，或未记录在 `ask.lock` 中的存储副本，都会让卸载停止且不做任何改动；`--force` 会把它们一并删除
- 目标已不存在的悬空符号链接也会被清除；未安装的技能会提示“nothing to remove”（退出码 0）
- 拒绝可能逃逸出技能目录的名称
- 为兼容起见仍接受 `--all`（已隐藏）；完全移除现在就是默认行为

---

### ask skill list

列出技能，不会初始化项目。若配置文件不存在或没有记录技能，ASK 会根据所选范围查看 `.agents/skills/` 或 `~/.ask/skills/` 中直接包含 `SKILL.md` 的一级非隐藏子目录。`--json` 在空列表时返回 `[]`。

```bash
ask skill list                   # 项目技能
ask skill list --global          # 全局技能
ask skill list --all             # 项目与全局技能
ask skill list --agent claude    # 某个 Agent 可见的技能
```

```
$ ask list
Project skills:

  NAME  VERSION  SOURCE                        AGENTS
  pdf   e4bb5d9  anthropics/skills/skills/pdf  Shared, Claude Code

  Shared: Amp, Antigravity, Codex, Cursor, … read .agents/skills directly.
```

**参数：**
- `--agent, -a`：列出指定 Agent 的技能（检查 Agent 目录）
- `--all`：同时显示项目和全局技能
- `--global, -g`：仅显示全局技能
- `--json`：以 JSON 格式输出

`VERSION` 为请求的 ref（标签或分支），否则为锁定提交的前 7 位；`SOURCE` 为 `owner/repo/path`（或本地目录）；`AGENTS` 列出能使用该技能的 Agent。`--json` 输出一个数组，每一项包含 `name`、`version`、`ref`、`commit`、`source`、`description`、`url`、`scope`、`agents` 和 `agents_detail`（使用 `--agent` 时改为 `agent` 和 `path`）。`agents` 列出能读取该技能的所有 Agent 的键名（如 `claude`）；`agents_detail` 为每个键名给出一个 `{"key", "display_name", "via_store"}` 对象。`via_store` 为 `true` 的 Agent 直接读取项目存储目录，在 `AGENTS` 列中合并显示为 `Shared`。今后可能新增字段，请忽略未知字段。会跟随符号链接，因此链接到 Agent 目录的技能也会列出；损坏的链接会以警告形式报告。

---

### ask skill info

显示已安装技能的详细信息。

```bash
ask skill info <skill>
ask skill info <skill> --global
ask skill info <skill> --json
```

**参数：**
- `--global, -g`：查看全局安装的技能
- `--json`：以 JSON 格式输出

**输出内容：**
- `SKILL.md` 中的元数据（名称、描述、版本、作者、许可证、标签、依赖）
- `source_kind` 区分 Git 仓库、本地导入和未知来源。可确定 GitHub 提交时，`source_url` 指向该提交的 `SKILL.md`。`verified` 为 `ok`、`modified` 或 `unknown`。校验依据是本地锁文件，无法据此判断作者身份。
- 来自 `ask.lock` 的来源信息：来源、ref、提交和完整性哈希
- 校验结果：已安装文件是否仍与锁定的哈希一致（被修改的文件可用 `ask lock-install --force` 恢复）

---

### ask skill update

按照 `ask.lock` 中记录的来源更新已安装技能。

```bash
ask skill update                  # 更新全部技能
ask skill update <skill>...       # 更新指定技能
ask skill update --latest         # 把固定版本的技能升级到更新的 semver 标签
ask skill update --dry-run        # 只显示将会发生的变化
ask skill update --force pdf      # 即使 pdf 的文件被本地修改过也照样更新
```

**参数：**
- `--latest`：把固定到标签或提交的技能移到最新的 semver 标签，但仅当它确实更新时：比固定标签版本更高，或者（对固定到提交的技能）该标签的提交是固定提交的后代
- `--dry-run`：只显示将要更新的内容，不做任何修改
- `--force`：丢弃本地修改，并替换 Agent 目录中有冲突的文件
- `--global, -g`：更新全局技能
- `--min-score`、`--allow-untrusted`：信任门禁，与 `install` 相同

**功能说明：**
- 跟踪分支（或默认分支）的技能会移到该分支的最新提交；固定到标签或提交的技能保持不变，除非指定 `--latest`
- 对固定到提交的技能，`--latest` 会把该最新标签的提交历史（不含文件内容）抓取到临时仓库，确认它包含固定的提交；更旧的标签、位于另一条历史线上的标签，或无法确认祖先关系（例如离线）的标签都不会被使用，技能保持在原提交
- 使用 `git ls-remote` 并行查询远程（无需克隆），绝不会在已安装的技能目录中运行 git
- 更新走完整的安装流程：精确抓取、信任评分检查、原子替换，并更新 `ask.lock` 条目
- 已安装文件被本地修改过的技能不会被替换，除非指定 `--force`；其他技能照常更新，命令以 1 退出

---

### ask skill outdated

检查哪些技能有可用更新。

```bash
ask skill outdated          # 或者：ask outdated
ask skill outdated --json
```

**参数：**
- `--global, -g`：检查全局技能
- `--json`：以 JSON 格式输出（`name`、`source`、`current`、`wanted`、`latest`、`status`）

**输出列：**

| 列 | 含义 |
| :--- | :--- |
| `CURRENT` | 已安装的 ref 和提交 |
| `WANTED` | 所记录的 ref 当前指向的提交（分支头或标签） |
| `LATEST` | 该技能所跟踪线路上的最新版本：标签安装为最新的 semver 标签（绝不低于已安装的标签）；固定到提交时，仅当最新 semver 标签的提交是固定提交的后代才显示该标签，否则显示固定的提交；分支或默认分支安装为分支头（若最新标签正好指向分支头，则一并显示该标签） |
| `STATUS` | `up to date`、`update available`、`newer release (--latest)`、`tag moved!`、`pinned to commit; no newer tag`、`pinned to commit; could not verify <tag> is newer`、`local`、`missing` 或错误信息；已安装文件与锁定哈希不一致时追加 `, modified locally` |

---

### ask skill check

扫描技能的安全风险和 SKILL.md 格式问题。`ask check` 是其快捷方式。

```bash
ask check [skill-path | project-path | URL] [flags]
ask check --remote <owner/repo[/path][@ref] | configured-repo/skill> [flags]
```

**扫描目标：**
- 包含 `SKILL.md` 的目录按单个技能扫描。
- 其他目录按项目扫描：`.agents/skills`、`skills/`、各 Agent 目录（`.claude/skills` 等）以及其下目录树中的所有技能。未指定参数时使用当前目录。
- 只有在您明确要求时才会扫描远程仓库：传入 `https://`、`http://`、`ssh://` 或 `git@` URL（`https://github.com/owner/repo/tree/main/skills/pdf` 这样的网页 URL 也可以），或者用 `--remote` 加上 `ask install` 接受的任意来源（`owner/repo[/path][@ref]`、`<已配置仓库>/<技能>`）。来源按安装时的方式解析，且只抓取所请求的目录（`--offline` 下不可用）。抓取下来的目录中的配置文件永远不受信任。
- 不存在的本地路径会报错（退出码 2）并提示使用 `--remote`；绝不会被隐式克隆。

**示例：**

```bash
ask check ./my-skill
ask check . --ci                                   # 有警告或严重问题即失败
ask check . --format sarif -o ask.sarif            # 生成供 GitHub Code Scanning 使用的 SARIF
ask check --remote anthropics/skills/skills/pdf --format json > pdf.json
ask check https://github.com/anthropics/skills/tree/main/skills/pdf
ask check ./my-skill -o report.html                # 根据扩展名推断格式
ask check ./third-party-skill --strict             # 忽略行内注释和项目配置
ask check ./my-skill --watch                       # 文件变更时重新检查
```

**参数：**
- `--ci`：只要有发现达到 `--severity` 级别即以 1 退出（默认只有 CRITICAL 才会失败）
- `--severity`：报告的最低级别，配合 `--ci` 时也是失败阈值：`info`、`warning`（默认）、`critical`
- `--format`：`console`（默认）、`json`、`html`、`markdown`、`sarif`。未指定 `-o` 时报告输出到 stdout，进度信息输出到 stderr
- `--output, -o`：把报告写入文件；未指定 `--format` 时按扩展名决定格式（`.json`、`.sarif`、`.html`，其余为 Markdown）
- `--config`：完全受信任的 `.askcheck.yaml`，包含抑制规则和自定义规则（取代 `~/.ask/askcheck.yaml` 和项目配置）
- `--strict`：忽略行内 `ask:ignore` 注释和隐式的项目 `.askcheck.yaml`（检查第三方技能时推荐使用）
- `--remote`：把目标当作远程来源并抓取
- `--timeout`：每个技能的扫描时限（默认 `60s`，`0` 表示不限）；超时即按失败处理，报告 `SCAN-INCOMPLETE`（退出码 2）
- `--watch`：文件变更时重新检查（仅限本地目标）

**退出码：**

| 退出码 | 含义 |
| :---: | :--- |
| `0` | 没有达到失败阈值的发现 |
| `1` | 存在达到失败阈值的发现（默认为 CRITICAL；使用 `--ci` 时为 `--severity`） |
| `2` | 用法错误（未知参数、参数过多、取值无效）、目标不存在、`--ci` 下未找到任何技能，或扫描不完整：内容无法读取、超出扫描预算或文件数限制，或达到 `--timeout` |

**配置与抑制。**
- *完全受信任：* `--config FILE`；否则为 `~/.ask/askcheck.yaml`。可以按规则 ID、路径或两者组合抑制任意发现。
- *项目配置：* 项目根目录或当前目录下的隐式 `.askcheck.yaml`。可以抑制 INFO 和 WARNING 发现，但绝不能抑制 CRITICAL（也不能抑制 `CONFIG-*`/`SCAN-*`）；`--strict` 和远程目标会忽略它。
- *技能自带：* 技能目录内的 `.askcheck.yaml` 只能添加规则和屏蔽 INFO 规则。
- *行内注释：* `ask:ignore RULE-ID 原因` 可抑制该行及下一行的非 CRITICAL 发现，但只对未使用 `--ci` 的本地目标生效（或在 `--ci` 下由完全受信任的配置设置 `allow_inline_ignore: true`）；`--strict` 和远程目标从不采纳。

被抑制的发现始终会单独列出。

**证据。** 每条发现都会显示完整的源代码行（截断到 200 个字符，密钥已脱敏），并高亮匹配部分。SKILL.md 格式问题会指向 `SKILL.md` 中的实际行；无效的 `name` 只产生一条发现，并给出建议的修正名称。

**报告。** 所有格式中的密钥都会脱敏。JSON 报告包含 `"version": "1"`、工具信息、`status`、`fail_on`、`min_severity`、`summary`、`modules`、`findings`、`suppressed`、`errors`、`source`（目标位于 git 检出目录中时为 `{"repository": "owner/repo", "commit": "…"}`），内容无法扫描时还有 `"incomplete": true`；每条发现包含 `rule_id`、`severity`、`category`、`description`、`remediation`、`module`、`file`、`line`、`match`、`snippet`（源代码行，与 `match` 相同时省略）、`fingerprint` 和 `help_uri`。新字段会在 schema 版本 1 内追加，使用方应忽略未知字段。SARIF 输出为 2.1.0 版本，带规则帮助链接、`security-severity`、指纹和抑制信息；文件 URI 相对于所在 git 仓库的根目录（不在仓库中时相对于当前目录），`uriBaseId` 为 `%SRCROOT%`，因此 GitHub Code Scanning 能标注到正确的文件。HTML 报告完全自包含（无脚本，无外部请求），并显示状态标签（例如“Passed · No critical findings”）、摘要卡片（扫描无发现时显示单一的“No issues found”状态）以及所扫描的 `repo@commit`。

全部规则 ID 及完整的抑制模型见[安全规则](security-rules_zh.md)。

---

### ask skill score

计算技能的信任评分（0–100，评级 A–F）。

```bash
ask skill score <path | URL> [flags]
ask skill score --remote <owner/repo[/path][@ref]> [flags]
```

**示例：**

```bash
ask skill score ./my-skill                                    # 本地技能
ask skill score ./my-skill --json                             # JSON 输出
ask skill score https://github.com/anthropics/skills/tree/main/skills/pdf
ask skill score --remote anthropics/skills/skills/pdf         # 只抓取该目录
ask skill score ./my-skill --min-grade B                      # 低于 B 级时以 1 退出
ask skill score --batch ./skills-dir                          # 目录下一层的所有技能
ask skill score --batch --remote anthropics/skills/skills --json
```

**参数：**
- `--json`：以 JSON 格式输出评分
- `--batch`：为目录下一层的每个技能评分
- `--min-grade`：技能评级低于该级别时以 1 退出，`A`–`F`（默认 `D`，即 F 级视为失败）
- `--remote`：把目标当作远程来源并抓取

**退出码：** `0` 所有技能都达到 `--min-grade`；`1` 有技能低于该级别；`2` 用法错误、目标不存在或评分失败。

**评分方式：**

| 维度 | 权重 | 依据 |
| :--- | :---: | :--- |
| 安全（Security） | 45% | `secret`、`execution`、`network`、`file`、`scan` 以及自定义规则的发现 |
| 透明度（Transparency） | 20% | `obfuscation`、`exfiltration` 和 `prompt-injection` 的发现 |
| 质量（Quality） | 20% | SKILL.md 格式问题与完整度（描述长度、正文、版本号） |
| 发布者（Publisher） | 15% | GitHub 信号（组织账号、星标、账号年龄、许可证）；无法获取时（本地技能、其他主机、离线、API 错误或限流）显示为“n/a (unknown, not counted)”，不计入总分，因此评级永远不取决于 API 是否可用 |

- 安全和透明度以 100 分起算：每条不同的 WARNING 规则扣 15 分（同一规则每多出现一次再扣 2 分，每条规则最多额外扣 10 分）；每条 INFO 发现扣 1 分（合计最多 10 分）。
- **任何 CRITICAL 发现或扫描失败都会强制评级为 F**，总分封顶 59，并列在“Blocking issues”中。
- 只要有 WARNING 级别的安全发现，评级最高为 B；`prompt-injection` 或 `exfiltration` 类 WARNING 最高为 C。
- 评级：A ≥ 90，B ≥ 80，C ≥ 70，D ≥ 60，其余为 F。
- 评分扫描不采纳行内注释、受信任配置或项目配置，因此反映的是技能发布时的原貌。安装门禁对每个技能的扫描时限为 30 秒。

`ask install`、`ask update`、`ask lock-install` 和 `ask quickstart` 都用同一评分做门禁（`--min-score`，默认 D；评级 F 始终被阻止）。

---

### ask skill test

对技能运行一组验证检查。

```bash
ask skill test             # 当前目录中的技能
ask skill test ./my-skill  # 指定技能
```

**功能说明：**
- 检查 `SKILL.md` 是否存在，frontmatter 是否有效且包含必填字段
- 校验版本号是否符合语义化版本规范
- 运行安全扫描（SKILL.md 格式问题交由格式检查处理）
- 检查是否有 `README.md` 以及至少一个提示词或内容文件
- 为每项检查报告通过、警告或失败

---

### ask skill create

在当前目录中基于模板创建新技能。

```bash
ask skill create <name>                  # 交互式
ask skill create my-skill --yes          # 使用默认值，不提示（无终端时自动如此）
ask skill create my-skill --description "My awesome skill" --author "Alice"
```

**参数：**
- `--description`、`--author`：预填元数据
- `--yes`：非交互式模式，使用默认值

名称必须符合 Agent Skills 规范：1–64 个小写字母、数字，以及单个连字符（如 `my-skill`）。命令会创建 `<name>/` 目录，其中包含 `SKILL.md`、`README.md`、`prompts/`、`scripts/`、`references/`、`assets/`、`.env.example`，以及一个说明[抑制信任模型](security-rules_zh.md#抑制发现)的技能自带 `.askcheck.yaml`。

---

### ask skill prompt

为 Agent 系统提示词生成 `<available_skills>` XML 块。

```bash
ask skill prompt                          # 所有已安装技能
ask skill prompt .agents/skills/pdf        # 单个技能
ask skill prompt ./skills/a ./skills/b    # 多个技能
ask skill prompt -o skills.xml            # 写入文件
```

**参数：**
- `--output, -o`：把 XML 写入文件而不是 stdout

不指定路径时，会按固定顺序扫描已安装技能；符号链接的技能会被跟随并去重。输出遵循 [Agent Skills 规范](https://agentskills.io/specification)。

---

### ask skill publish

校验技能，并生成提交到 [awesome-agent-skills](https://github.com/yeasy/awesome-agent-skills) 的注册表条目。

```bash
ask skill publish                              # 当前目录中的技能
ask skill publish ./my-skill                   # 指定路径的技能
ask skill publish --output registry-entry.json # 把注册表条目写入文件
```

**参数：**
- `--output, -o`：把注册表条目写入文件

**功能说明：**
- 按规范校验 `SKILL.md`，并检查版本号是否为 semver
- 运行安全扫描并检查必需文件
- 检查 git 仓库状态和标签；写入条目前会去除远程 URL 中的凭据

---

## 仓库管理命令

所有仓库相关命令都在 `ask repo` 下：

### ask repo list

```bash
ask repo list              # 所有已配置的仓库
ask repo list <repo-name>  # 某个仓库中可用的技能
```

---

### ask repo add

添加一个 GitHub 仓库作为技能来源。

```bash
ask repo add <owner/repo[/path] | URL> [flags]
```

**示例：**

```bash
ask repo add anthropics/skills
ask repo add https://github.com/openai/skills
ask repo add my-org/agent-skills --private
ask repo add my-org/agent-skills --name team --sync
ask repo add my-org/skills --base-url https://ghe.example.com/api/v3
```

**参数：**
- `--name`：仓库名称（默认为 `owner/repo`）；之后可用 `ask install <name>/<skill>` 安装其中的技能
- `--sync`：添加后立即同步
- `--private`：私有仓库，从第一个请求起就进行认证
- `--base-url`：GitHub Enterprise API 基础 URL（`https://…/api/v3`）
- `--token`：**仅用于本次命令**的访问令牌，永远不会保存

**功能说明：**
- 通过一次 trees API 调用校验仓库并识别技能所在位置，对仓库不存在、私有仓库无权限以及触发限流等情况给出准确提示
- 拒绝 `@version` 后缀（仓库始终跟踪默认分支），也拒绝重复添加已配置的仓库
- 永远不会把令牌写入 `ask.yaml`：私有仓库请通过 `GITHUB_TOKEN` / `GH_TOKEN` 或 `gh auth login` 提供凭据（见[配置](configuration_zh.md#环境变量)）

---

### ask repo remove

移除一个技能来源。

```bash
ask repo remove <name>
```

移除内置默认仓库时，会记录在 `ask.yaml` 的 `disabled_default_repos` 中，下次运行不会被重新加回。以相同名称重新添加即可再次启用，例如 `ask repo add anthropics/skills/skills --name anthropics`。

---

### ask repo sync

在本地缓存（`~/.ask/repos/`）中克隆或更新技能仓库。

```bash
ask repo sync              # 所有已配置的仓库
ask repo sync anthropics   # 单个仓库
```

**功能说明：**
- 克隆或更新所有 `dir` 类型仓库（最多 5 个并行），私有仓库会自动认证
- 先克隆到临时目录再重命名到位；更新期间每个仓库都会加锁，缓存损坏时会重新克隆
- 记录星标数和索引，用于快速离线搜索与名称解析
- 任一仓库同步失败时以非零状态退出

---

## 系统命令

### ask doctor

诊断并报告 ASK 的健康状况。

```bash
ask doctor --project              # 只预览项目建议
ask doctor --project=CLAUDE.md --json
ask doctor           # 运行所有健康检查
ask doctor --json    # JSON 输出
```

**参数：**
- `--json`：以 JSON 格式输出结果

使用 `--project` 时，只做本地项目检查，按 `AGENTS.md`、`AGENT.md`、`CLAUDE.md`、`GEMINI.md` 的顺序选择根目录已有的第一份指南，也可用等号指定其中一份。缺少指南时预览新建 `AGENTS.md` 的内容。JSON 中的 `target`、`findings`、`markdown` 分别表示目标、诊断和可补充的片段。检查不会运行脚本、联网或改写文件。可识别 Make、Node.js、Go、pytest 和 Cargo 的常见入口。自定义任务和动态生成的路径需要自行核对。

不加 `--project` 时，ASK 会检查配置文件（`ask.yaml`、`ask.lock`）、技能目录与已安装技能、仓库缓存、系统依赖（git）以及 Agent 目录。有检查失败时以 1 退出，无论是否使用 `--json`。

---

### ask serve

为当前目录（或 `path`）中的项目启动 Web UI。

```bash
ask serve [path] [flags]
```

**示例：**

```bash
ask serve              # 当前目录
ask serve ./my-proj    # 指定项目目录
ask serve --port 3000  # 自定义端口
ask serve --no-open    # 不自动打开浏览器
```

**参数：**
- `--port, -p`：服务器端口（默认 8125）
- `--no-open`：不自动打开浏览器

**功能说明：**
- 先绑定 `127.0.0.1:<port>`，成功后才对外公布；端口被占用时报错并以非零状态退出
- 打印包含项目、私有登录链接（`http://127.0.0.1:<port>/?token=…`）和停止方式的横幅，未指定 `--no-open` 时自动打开该链接。浏览器是通过一个短期存在的私有跳转文件打开的（权限 0600，30 秒后删除），因此令牌绝不会出现在进程命令行中
- 只有打开过该链接的浏览器才能使用 UI，也只有本进程提供的页面才能调用 API（见 [Web UI 安全模型](web-ui_zh.md#安全模型)）
- 按 Ctrl+C 时优雅关闭

```
  ASK Web UI v1.16.0
  ──────────────────

  Project   /home/me/my-project
  Sign in   http://127.0.0.1:8125/?token=…

  The sign-in link is private and works until the server stops; don't share it.

  Press Ctrl+C to stop.
```

---

### ask gui

启动原生桌面界面。

```bash
ask gui
```

**仅在** `make build-desktop` 构建的桌面版中可用。标准 CLI 发行版附带的是一个占位实现，会提示您改用 `ask serve`，以免 CLI 二进制文件依赖 Wails。

---

### ask service

在后台运行 Web UI 服务器。

```bash
ask service start [--port 8125]
ask service stop
ask service status
ask service restart [--port 8125]
```

**功能说明：**
- `start` 在后台启动 `ask serve --no-open`，并等待其 `/healthz` 端点由该进程本身作出响应；失败时打印日志末尾并以非零状态退出
- `start` 和 `status` 会打印 PID、私有登录链接和日志路径。链接只保存在 `~/.ask/ask.url`（权限 0600），绝不会写入日志
- 只有服务健康后才写入 PID 文件（`~/.ask/ask.pid`）；输出记录在 `~/.ask/ask.log`

```
$ ask service status
The ASK service is running.

  PID       49125
  Sign in   http://127.0.0.1:8125/?token=…
  Logs      /home/me/.ask/ask.log
```
- `stop` 和 `status` 只有在该进程仍是 ASK 服务时才信任 PID 文件，因此绝不会向被复用的 PID 发送信号
- `stop` 先请求服务器优雅退出（发送 SIGTERM；Windows 上直接结束进程），超时后强制终止

---

### ask audit

为所有已安装技能生成安全审计报告。

```bash
ask audit                                      # 控制台审计
ask audit --format json --output audit.json    # JSON 报告
ask audit --format html --output audit.html    # HTML 报告
ask audit --format sarif > audit.sarif         # SARIF 输出到 stdout
ask audit --global                             # 审计全局技能
```

**参数：**
- `--format`：`console`（默认）、`json`、`html`、`markdown`、`sarif`
- `--output, -o`：把报告写入文件
- `--global, -g`：审计全局技能而非项目技能

**功能说明：**
- 扫描 ASK 技能目录、`ask.yaml` 中的 `skills_dir` 和工具目标，以及所有 Agent 目录；跟随符号链接且每个技能只扫描一次；报告损坏的链接
- 忽略行内 `ask:ignore` 注释（已安装技能属于第三方代码）；`~/.ask/askcheck.yaml`（完全受信任）和 `./.askcheck.yaml`（项目配置：只能抑制 INFO 和 WARNING，不能抑制 CRITICAL）中的抑制规则会生效，并单独列出
- 包含来自 `ask.lock` 的来源信息（URL、版本、提交、安装时间）
- JSON 输出带有 `schema_version: "2"`、各级别计数，以及每个技能的 `status`（`clean`、`info`、`warning`、`critical`、`error`、`broken-link`）
- 退出码：`0` 无严重问题，`1` 存在严重问题，`2` 有技能无法扫描

---

### ask lock-install

按 `ask.lock` 中记录的精确版本安装技能（类似 `npm ci`）。

```bash
ask lock-install              # 项目锁文件
ask lock-install --global     # 全局锁文件
ask lock-install --check      # 安装后再运行安全检查
ask lock-install --force      # 丢弃本地修改，恢复锁定的文件
```

**参数：**
- `--global, -g`：使用全局锁文件
- `--agent, -a`：指定目标 Agent
- `--check`：每个技能安装后运行安全检查（发现严重问题即失败）
- `--force`：丢弃本地修改，用锁定版本替换有冲突的文件
- `--min-score`、`--allow-untrusted`：信任门禁，与 `install` 相同

**功能说明：**
- 按锁定的提交抓取每个技能，并用记录的内容哈希校验文件；任何不一致都视为错误
- 已与锁文件一致的技能保持不动；被本地修改过的已安装副本会被报告并保留（命令以非零状态退出），除非指定 `--force`
- 升级旧版本（v1 格式）写入的锁条目：每个条目在本地重新解析，并补录提交和哈希
- 没有 `ask.lock` 时报错（退出码 1），锁文件为空时提示无需安装；遵循企业策略 `allowed_sources`、`require_lock` 和 `require_check`（见[配置](configuration_zh.md#企业策略)）

---

### ask quickstart

安装精选技能包。

```bash
ask quickstart               # 列出可用技能包
ask quickstart essentials    # pdf、docx、xlsx
ask quickstart developer     # mcp-builder、webapp-testing、skill-creator
```

**参数：**
- `--agent, -a`：指定目标 Agent
- `--global, -g`：全局安装
- `--min-score`、`--allow-untrusted`：信任门禁，与 `install` 相同

技能包引用的是 [anthropics/skills](https://github.com/anthropics/skills) 中的显式路径，每个仓库只抓取一次。任一技能安装失败时命令以非零状态退出。

---

### ask version

```bash
ask version
```

---

## 实用工具

### ask benchmark

测量 ASK 本地操作的性能。

```bash
ask benchmark            # 默认使用 8 MiB 的合成技能
ask benchmark --size 32  # 更大的合成技能
```

**参数：**
- `--size`：要扫描的合成技能大小，单位 MiB（默认 8）

测量配置加载、已安装技能发现以及扫描器在生成技能上的吞吐量，因此不同机器、不同次运行的结果可以直接比较。不发起任何网络请求。

---

### ask completion

生成 Shell 补全脚本。

```bash
ask completion [bash|zsh|fish|powershell]
```

---

## 全局参数

### --global, -g

使用全局安装（`~/.ask/skills`、`~/.ask/config.yaml`、`~/.ask/ask.lock`）而非当前项目。

### --offline

在不发起网络请求的情况下运行。

```bash
ask skill search <keyword> --offline
```

- 搜索只使用本地缓存
- 需要网络的命令（`install`、`update`、`outdated`、远程 `check`）会给出明确错误，而不是卡住
- 适用于隔离网络环境或网络不佳的场景

### 进度输出

进度条和旋转指示只在交互式终端中显示。输出被重定向，或设置了 `CI`、`NO_COLOR`、`ASK_NO_PROGRESS`、`TERM=dumb` 时都会关闭。日志行是写到 stderr 的纯文本 `Warning: …` / `Error: …`。

### --log-level

设置日志详细程度。

```bash
ask --log-level debug skill install anthropics/pdf
ask --log-level warn skill search mcp
```

**取值：** `debug`、`info`（默认）、`warn`、`error`

### --config（已弃用）

为兼容旧脚本仍可使用，但不起任何作用（会打印弃用警告）；ASK 读取的是 `./ask.yaml` 和 `~/.ask/config.yaml`。它与 `ask check --config` 无关。
