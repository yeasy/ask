# 故障排除指南

本指南帮助您解决使用 ASK（Agent Skills Kit）时的常见问题。大多数错误信息本身就给出了修复方法；本页解释您最可能遇到的那些。先从这里开始：

```bash
ask doctor                                   # 配置、技能、缓存、git、Agent
ask --log-level debug <command>              # 详细的运行日志
```

## 安装 ASK 的问题

### Homebrew 安装失败

**问题**：`brew install` 失败，或找不到命令。

```bash
brew tap yeasy/tap
brew update
brew install --cask yeasy/tap/ask
```

如果仍然失败，可以从 [Releases](https://github.com/yeasy/ask/releases) 下载二进制文件，或从源码构建（见[安装指南](installation_zh.md)）。

### 从源码构建失败

**问题**：`make build` 或 `go install` 报版本错误。

ASK 需要 **Go 1.26 或更高版本**（`go.mod` 声明 `go 1.26.0` 并固定 go1.27.5 工具链；在 `GOTOOLCHAIN` 允许时，Go 会自动下载该工具链）。

```bash
go version
make clean && go mod download && make build
```

---

## 技能安装问题

### “not found in the local index”

**问题**：`ask install <name>` 报告技能不在本地索引中。

单独的技能名是从已同步的仓库缓存中解析的。请刷新缓存、找到确切来源，或者直接按路径安装：

```bash
ask repo sync
ask search <name>
ask install anthropics/skills/skills/<name>
```

如果提示中还有 **SkillHub could not be checked**，说明 SkillHub 服务暂时不可用。本地索引和已配置注册表中的技能，以及明确指定的来源，仍可正常安装。

### “skill name … is ambiguous”

该名称存在于多个仓库中。请从列出的候选中选择一个安装，例如 `ask install anthropics/pdf`。

### “was resolved via a remote registry … re-run with --yes”

该名称只在 SkillHub 上找到，安装一份您没有明确指定的代码之前，ASK 会先征求确认。可以在提示时确认、传入 `--yes`，或改为安装输出中给出的显式来源。没有终端时（如 CI），必须使用 `--yes`。

### “… is not a skill: no SKILL.md found”

目标目录中没有 `SKILL.md`。如果其子目录中包含技能，错误信息会列出它们；请改为安装其中某个路径。

### “already installed” / “a different skill named … is already installed”

以相同来源和版本再次安装不会做任何改动。同名但来源或版本不同时会被拒绝，以免意外替换：

```bash
ask install anthropics/skills/skills/pdf@v2.0.0 --force   # 替换
ask update pdf                                            # 或升级到最新版本
ask uninstall pdf                                         # 或先完全卸载
```

如果 `.agents/skills/` 中的某个目录不是 ASK 安装的（或其 `ask.lock` 记录已丢失），处理方式相同。

### “… has local modifications”

已安装的文件与 `ask.lock` 中的哈希不一致，因此 ASK 不会覆盖它们：`ask install`、`ask lock-install` 和 `ask update` 会报告该技能并以 1 退出（其他技能照常处理）。运行 `ask skill outdated` 查看哪些技能被修改过；使用 `--force`（`ask lock-install --force`、`ask update --force <skill>`）可丢弃这些修改。

### “… already exists and is a directory …, not a link created by ask”

某个 Agent 技能目录（例如 `.claude/skills/pdf`）中已经有一个与该技能同名的真实文件或文件夹。ASK 绝不替换不是由它创建的内容：请把它移走，或传入 `--force`，用指向 ASK 副本的链接替换它。

### “git 2.25+ is required”

安装需要 git 2.25 或更高版本；私有仓库需要 2.31+（令牌通过 `GIT_CONFIG_COUNT` 传递，绝不出现在命令行中）。git 低于 2.35 时，ASK 会检出整个提交而不是只检出技能目录，结果正确但较慢。可以用 `git --version` 和 `ask doctor` 检查。

### “refusing to uninstall …; nothing was changed”

`ask uninstall` 只删除 ASK 创建的内容。与技能同名、但并非 ASK 创建的文件夹或链接，内容与 ASK 副本不一致的拷贝，或未记录在 `ask.lock` 中的存储副本，都会让卸载在删除任何内容之前停止。请把它们移走，或运行 `ask uninstall <name> --force` 一并删除。如果只想移除某个 Agent 的链接，请使用 `ask uninstall <name> --agent <agent>`；Codex 等直接读取 `.agents/skills` 的 Agent 没有自己的链接，因此请直接完全卸载该技能。

### “… is a symbolic link in the repository”

所请求的路径本身（或其上级目录）是来源仓库中的符号链接。由于符号链接可能指向仓库之外，ASK 不会跟随它们；请改为安装链接所指向的路径。

### “refusing to install …: trust grade F”

该技能至少有一条 CRITICAL 发现（例如硬编码的密钥或反弹 Shell），因此被阻止。安装器会打印导致阻止的发现；请用 `ask check --remote owner/repo/path`（或本地路径）查看，并参考[安全规则](security-rules_zh.md)。只有在您信任这段代码时才这样做：

```bash
ask install <source> --allow-untrusted
```

评级低于 `--min-score`（默认 D）时同样会被拒绝；可以降低 `--min-score` 或传入 `--allow-untrusted`。`--skip-score` 是 `--allow-untrusted` 的已弃用别名。

### 找不到版本或标签

ASK 只抓取您指定的标签、分支或提交；ref 不存在即报错，而不会悄悄回退到默认分支。请在 GitHub 上确认标签，并使用其确切名称：`ask install owner/repo/path@v1.0.0`。

### “integrity check failed”

ASK 按锁定提交抓取到的文件与 `ask.lock` 中的 `integrity` 哈希不一致（例如上游改写了历史）。ASK 会拒绝安装。请先检查来源，再用 `ask install <source> --force` 有意识地重新锁定。

### 仓库不存在或为私有仓库

```
could not access …: the repository does not exist or is private
```

先检查拼写，再为私有仓库提供凭据（ASK 永远不会弹出凭据提示）：

```bash
gh auth login                     # 或者：export GITHUB_TOKEN=...
ask install my-org/private-skills/skills/tool
```

### 安装被中断

按 Ctrl-C 会干净地取消（退出码 130），不会留下残缺目录。被强制结束的进程留下的暂存目录（`.agents/skills/.ask-staging`）会在之后的安装中自动清理。

### “Waiting for another ask process to finish”

修改 `ask.yaml` / `ask.lock` 的命令会在 `~/.ask/locks/` 下获取进程间锁。说明另一个 ASK 命令仍在运行；当前命令最多等待两分钟。如果确实没有其他 ASK 进程，请删除信息中提到的锁文件。

---

## 锁文件问题

### 精确恢复项目

```bash
ask lock-install          # 抓取锁定的提交并校验哈希
ask skill outdated        # 查看差异（"modified locally"、"missing"）
ask lock-install --force  # 丢弃本地修改，恢复锁定的文件
```

不带参数的 `ask lock-install` 会报告并保留被本地修改的技能（并以非零状态退出），因此不会意外丢弃您的修改。

### “ask.lock uses the legacy v1 format”

v1.12.0 之前版本写入的锁文件会被自动升级：`ask lock-install`（或 `ask install`）会在本地重新解析每个条目，并记录其提交和完整性哈希。请提交更新后的 `ask.lock`。

### “enterprise policy require_lock …”

项目的 `enterprise.require_lock` 要求每个被恢复的条目都有固定的 `commit` 和 `integrity`。请重新安装提示中的技能（`ask install <name> --force`），并提交更新后的 `ask.lock`。如果完全没有 `ask.lock`，请显式安装技能，让它们被记录下来。

### “parse lock file …” / “uses lock format version …: upgrade ask”

损坏的锁文件会被报告，而不会被悄悄替换：请修复或删除它，然后运行 `ask install`。来自更新版本 ASK 的锁文件需要升级 `ask` 才能读取。

---

## 搜索与仓库问题

### 搜不到结果

```bash
ask repo list            # 检查已配置的来源
ask repo sync            # 刷新本地缓存
ask search <keyword> --remote
```

名称或描述须包含每个词，可以减少关键词再试。

### 缓存占用空间过大

1.14.0 及更早版本会在 `~/.ask/repos` 保存每个来源的完整副本，默认来源合计超过 1 GB。运行一次 `ask repo sync`，即可替换为只含 `SKILL.md` 的索引，需要 git 2.35 或更高版本。

用 `ask repo remove` 移除的来源会保持移除状态（记录在 `ask.yaml` 的 `disabled_default_repos` 中）。

### 超出 GitHub API 限流

ASK 会报告限流及其重置时间。请进行认证，或使用本地缓存：

```bash
gh auth login            # 或者：export GITHUB_TOKEN=ghp_...
ask repo sync            # 之后可离线搜索和解析
```

如果不希望 ASK 向 GitHub CLI 获取令牌，请设置 `ASK_NO_GH_AUTH=1`。

### “ASK sends credentials only to github.com and to hosts you trust explicitly”

某个 GitHub Enterprise 或其他 git 主机需要令牌，但它不受信任。请把它加入 `ASK_GIT_HOSTS`（例如 `export ASK_GIT_HOSTS=ghe.example.com`），或在 `~/.ask/config.yaml` 中配置一个使用该 `base_url` 的仓库。项目 `ask.yaml` 中的主机本身不会被信任，这是有意为之。

### “contains a plaintext access token”

旧版本写入的 `ask.yaml` 中仍有仓库的 `token:` 字段。它只在本次运行中使用，并会在 ASK 下次保存文件时被删除。如果该文件曾被分享，请吊销该令牌，并改用 `GITHUB_TOKEN` 或 `gh auth login`。

### 添加仓库

`ask repo add` 接受 `owner/repo`、`owner/repo/path` 以及完整的 `https://` URL；除非指定 `--name`，仓库会被命名为 `owner/repo`。由于仓库始终跟踪默认分支，`@version` 后缀会被拒绝。

---

## 安全检查问题

### `ask check` 让 CI 意外失败

退出码：`0` 无问题，`1` 存在达到失败阈值的发现，`2` 用法错误、路径不存在、`--ci` 下未找到任何技能，或扫描不完整（内容无法读取、超出扫描预算或文件数限制，或达到 `--timeout`）。不加 `--ci` 时只有 CRITICAL 会导致失败；加上 `--ci` 后，任何达到 `--severity`（默认 `warning`）的发现都会导致失败。`--ci` 下不采纳行内 `ask:ignore` 注释，除非完全受信任的配置设置了 `allow_inline_ignore: true`，因此本地已屏蔽的发现可能会重新出现。

```bash
ask check . --ci --severity critical    # 只在严重问题时失败
ask check . --severity info             # 显示所有发现
```

### “no such file or directory … To scan a remote repository, use a URL or --remote”

`ask check` 和 `ask skill score` 绝不会克隆本地不存在的路径。请显式扫描远程技能：

```bash
ask check https://github.com/anthropics/skills/tree/main/skills/pdf
ask check --remote anthropics/skills/skills/pdf
```

### 抑制误报

对于 WARNING 和 INFO 发现，可以使用项目根目录下的 `.askcheck.yaml` 或行内注释（本地运行，或在 `--ci` 下配合 `allow_inline_ignore`）。CRITICAL 发现只能由完全受信任的配置抑制：`--config <file>` 或 `~/.ask/askcheck.yaml`。项目配置如果试图这样做，会被报告为 `CONFIG-PROJECT-RESTRICTED`。

```yaml
# .askcheck.yaml
suppressions:
  - rule: SECRET-GENERIC-TOKEN
    path: "skills/demo/examples/*.py"
    reason: 文档中的示例凭据
```

```bash
curl -fsSL http://mirror.acme.io/tool.tgz -o tool.tgz   # ask:ignore NET-HTTP 镜像不支持 TLS
```

被抑制的发现仍会列出。**技能目录内**的 `.askcheck.yaml` 无法隐藏 WARNING 或 CRITICAL 发现（`CONFIG-BUNDLED-RESTRICTED`）。自定义规则的 ID 会报告为 `CUSTOM-<id>`；与内置 ID 重名的自定义规则在您的配置中会报错（退出码 2），在技能自带的配置中则被拒绝（`CONFIG-RULE-REJECTED`）。详见[安全规则](security-rules_zh.md#抑制发现)。

### `SCAN-*` 发现与退出码 2

`SCAN-UNREADABLE`、`SCAN-BUDGET-EXCEEDED`（超过 64 MiB）、`SCAN-FILE-LIMIT`（超过 50,000 个文件）和 `SCAN-INCOMPLETE`（超时）表示技能有一部分无法审查，因此扫描按失败处理：产生 CRITICAL 发现并以 2 退出。请让文件可读，移除生成文件、内置的第三方依赖或大型数据，或用 `--timeout 5m` 提高时限（`0` 表示不限）。只有完全受信任的配置才能抑制 `SCAN-*` 发现。

---

## Web UI 与后台服务问题

### 浏览器显示 “Open the link printed by ASK”

Web UI 只能通过服务器启动时打印的私有登录链接（`http://127.0.0.1:8125/?token=…`）打开。请从 `ask serve` 的输出中复制该链接；后台服务则运行 `ask service status` 获取。服务器重启后旧链接即失效，请使用新链接。

### “Missing or invalid API token. Reload the page to continue.”

每次启动 `ask serve` 都会生成新的 API 令牌。重启服务器后请刷新页面。脚本和其他网页无法调用该 API；自动化请使用 CLI。

### “Invalid Host header”

必须通过 `127.0.0.1`、`localhost` 或 `[::1]` 打开 UI。为防止 DNS 重绑定攻击，指向该服务器的自定义主机名会被拒绝。

### 端口已被占用

端口被占用时 `ask serve` 会报错退出。请换一个端口：`ask serve --port 3000` 或 `ask service start --port 3000`。

### `ask service start` 失败

只有当被启动的进程在 10 秒内通过 `/healthz` 作出响应时，服务才算启动成功。失败时 ASK 会打印 `~/.ask/ask.log` 的末尾部分；完整日志就在该文件中。

---

## 权限问题

### 无法创建 .agents 目录

```bash
ls -la .
mkdir -p .agents/skills
```

请避免用 `sudo` 运行 `ask`。

### 无法执行脚本文件

```bash
chmod +x .agents/skills/<skill>/scripts/*.sh
```

---

## 获取帮助

1. **查看已有 Issue**：https://github.com/yeasy/ask/issues
2. **搜索讨论区**：https://github.com/yeasy/ask/discussions
3. **提交新 Issue**，请附上：
   - ASK 版本（`ask version`）
   - 操作系统
   - Git 版本（`git --version`）
   - `ask doctor --json` 的输出
   - 完整的错误信息和复现步骤

安全漏洞请私下报告，见 [SECURITY.md](../SECURITY.md)。

---

## 快速参考

### 重置项目

```bash
# 注意：会删除已安装的技能和配置
rm -rf .agents/skills ask.yaml ask.lock
ask init
```

### 常用流程

```bash
ask init                          # 1. 初始化
ask search <keyword>              # 2. 查找技能
ask check --remote owner/repo/path # 3. 安装前审查
ask install <source>              # 4. 安装（锁定在 ask.lock 中）
ask list                          # 5. 确认
ask skill outdated && ask update  # 6. 保持更新
```
