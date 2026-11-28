# 安全规则参考

`ask check`、`ask audit`、`ask skill score` 以及安装时的信任门禁共用同一个扫描器，内置 **61 项检查**（23 项 CRITICAL、31 项 WARNING、7 项 INFO）。本页列出报告中可能出现的每一个规则 ID。JSON（`help_uri`）和 SARIF（`helpUri`）输出中的每条发现都会链接到英文版[安全规则参考](security-rules.md)中对应的章节。

> 本文档与 `skill.BuiltinRules()`（`internal/skill/rules.go` 与 `internal/skill/catalog.go`）保持一致。新增或修改规则时，请在同一次改动中更新本页。

## 发现如何评估

| 级别 | 含义 | 影响 |
| :--- | :--- | :--- |
| `CRITICAL` | 几乎可以肯定是恶意或危险行为，或者有内容无法扫描 | 默认即导致 `ask check` 失败（退出码 1；`SCAN-*` 发现表示扫描不完整，退出码为 2）；信任评级强制为 **F**，阻止安装 |
| `WARNING` | 需要人工审查的风险行为 | 导致 `ask check --ci` 失败（`--severity` 默认为 warning）；扣减信任分 |
| `INFO` | 值得了解，通常不是问题 | 除非指定 `--severity info`，否则不显示；少量扣分 |

- **分类。** `secret`、`execution`、`network`、`file`、`scan` 和 `custom` 计入信任评分的“安全”维度；`obfuscation`、`exfiltration` 和 `prompt-injection` 计入“透明度”维度；`format`（SKILL.md 格式问题）只影响“质量”维度，且永远不会是 CRITICAL。
- **覆盖范围。** 只跳过技能根目录自身的 `.git`；嵌套的 `.git` 目录会被扫描并标记。文件按内容而非扩展名分类：NUL 字节不会让文本文件变成不被扫描的二进制文件；UTF-16（无论有无字节序标记）会被解码；二进制与媒体文件会扫描其中的可打印字符串；附加在图片和压缩包末尾的数据会被完整扫描。匹配前会先规范化文本（续行、`$IFS`、引号拼接、Unicode NFKC 与形近字母），超长行会在压缩后的副本上匹配，填充内容无法把模式藏起来。部分规则还会在同一文件的多行之间跟踪状态（先下载后执行、多行反弹 Shell、环境变量外泄）。
- **失败即关闭。** 单个文件的问题会记为发现，而不会中断扫描。每个技能最多扫描 64 MiB 内容、50,000 个文件，并受时限约束（`--timeout`，默认 60 秒；安装门禁为 30 秒）；无法读取的内容或超出任一限制都会产生 CRITICAL 级别的 `SCAN-*` 发现，`ask check` 以 2 退出。
- **文档上下文。** 少数规则在文档文件（`.md`、`.markdown`、`.mdx`、`.rst`、`.adoc`）中降为 INFO，因为安装指南中出现 `sudo apt-get install …` 或 `systemctl enable` 是正常的；同样的内容出现在脚本中则保持原有级别。
- **证据。** 每条发现都会记录完整的源代码行（`snippet`，截断到 200 个字符）并高亮匹配部分；SKILL.md 格式问题会指向 `SKILL.md` 中的实际行。
- **脱敏。** 所有输出格式中的密钥匹配都会脱敏（最多保留首尾各 4 个字符），证据行也不例外。

## 抑制发现

被抑制的发现永远不会被隐藏：所有输出都会单独列出它们，并注明抑制的原因和来源。

| 方式 | 位置 | 可抑制的范围 |
| :--- | :--- | :--- |
| 完全受信任的配置 | `--config <file>`；否则为 `~/.ask/askcheck.yaml` | 任意发现，可按规则 ID（`ignore`）、路径通配（`ignore_paths`）或两者组合（`suppressions`）；可启用 `allow_inline_ignore` 和 `allow_inline_critical` |
| 项目配置 | 被扫描项目根目录或当前目录下的隐式 `.askcheck.yaml`（使用 `--config` 时不加载） | 只能抑制 INFO 和 WARNING 发现，不能抑制 CRITICAL，也不能抑制 `CONFIG-*`/`SCAN-*`；越权尝试会报告为 [`CONFIG-PROJECT-RESTRICTED`](#config-project-restricted)。`--strict` 及远程目标会完全忽略它 |
| 行内注释 | 被扫描文件中的 `ask:ignore RULE-ID[,RULE-ID] 原因` | 同一行及下一行中行规则产生的非 CRITICAL 发现。只对未使用 `--ci` 的本地目标生效（或在 `--ci` 下由完全受信任的配置设置 `allow_inline_ignore: true`）；`--strict`、远程目标、`ask audit` 和信任评分从不采纳 |
| 技能自带的 `.askcheck.yaml` | 技能目录内（由技能作者编写，因此不受信任） | 只能添加至多 20 条自定义 `rules`，以及 `ignore` INFO 级规则。其他设置一律拒绝，并报告为 [`CONFIG-BUNDLED-RESTRICTED`](#config-bundled-restricted) |

受信任配置示例：

```yaml
# ~/.ask/askcheck.yaml 或通过 --config 指定的文件（完全受信任）
ignore:
  - NET-HTTP            # 规则 ID；末尾的 * 表示前缀匹配，如 NET-*
ignore_paths:
  - "tests/fixtures/**"  # 相对于技能目录或本文件所在目录的通配路径
suppressions:
  - rule: SECRET-GENERIC-TOKEN
    path: "skills/demo/examples/*.py"
    reason: 文档中的示例凭据
allow_inline_ignore: false    # 在 --ci 下也采纳 ask:ignore 注释
allow_inline_critical: false  # 是否允许 ask:ignore 注释屏蔽 CRITICAL 发现
rules:                        # 自定义规则（分类为 "custom"）
  - id: INTERNAL-HOST         # 报告为 CUSTOM-INTERNAL-HOST
    pattern: 'internal\.example\.corp'
    severity: warning          # info | warning | critical（默认 warning）
    description: Reference to an internal host
    remediation: Use the public endpoint instead.
```

技能之外的配置采用严格解析：未知键、无效模式，或与内置规则 ID 冲突的自定义规则都会报错（`ask check` 以 2 退出）。项目配置可以使用相同的键，但只有其中针对 INFO/WARNING 的抑制和自定义规则会生效。远程目标中的配置永远不受信任。安装时的信任门禁和 `ask skill score` 扫描时不使用任何受信任配置、项目配置或行内注释的抑制，因此总能看到攻击者可能隐藏的内容。

行内注释示例：

```bash
sudo apt-get install -y poppler-utils  # ask:ignore CMD-SUDO 文档中说明的系统依赖
```

## 规则索引

| 规则 ID | 级别 | 分类 | 说明 |
| :--- | :--- | :--- | :--- |
| [`SECRET-ANTHROPIC-KEY`](#secret-anthropic-key) | CRITICAL | `secret` | 发现 Anthropic API 密钥 |
| [`SECRET-AWS-KEY`](#secret-aws-key) | CRITICAL | `secret` | 发现 AWS 访问密钥 ID |
| [`SECRET-AWS-SECRET-KEY`](#secret-aws-secret-key) | CRITICAL | `secret` | 发现 AWS 秘密访问密钥 |
| [`SECRET-GENERIC-TOKEN`](#secret-generic-token) | WARNING | `secret` | 类密钥变量中存在硬编码凭据 |
| [`SECRET-GITHUB-TOKEN`](#secret-github-token) | CRITICAL | `secret` | 发现 GitHub 令牌 |
| [`SECRET-GOOGLE-API`](#secret-google-api) | CRITICAL | `secret` | 发现 Google API 密钥 |
| [`SECRET-OPENAI-KEY`](#secret-openai-key) | CRITICAL | `secret` | 发现 OpenAI API 密钥 |
| [`SECRET-PACKAGE-TOKEN`](#secret-package-token) | CRITICAL | `secret` | 发现包仓库或模型平台令牌（npm、PyPI、GitLab、Hugging Face） |
| [`SECRET-PRIVATE-KEY`](#secret-private-key) | CRITICAL | `secret` | 发现私钥 |
| [`SECRET-SLACK-TOKEN`](#secret-slack-token) | CRITICAL | `secret` | 发现 Slack 令牌 |
| [`SECRET-SLACK-WEBHOOK`](#secret-slack-webhook) | CRITICAL | `secret` | 发现 Slack 传入 Webhook URL |
| [`SECRET-STRIPE-KEY`](#secret-stripe-key) | CRITICAL | `secret` | 发现 Stripe 生产密钥 |
| [`CMD-CHMOD-777`](#cmd-chmod-777) | WARNING | `execution` | 全局可写权限（chmod 777） |
| [`CMD-DOWNLOAD-EXEC`](#cmd-download-exec) | WARNING | `execution` | 下载的文件未经哈希或签名校验就被执行 |
| [`CMD-PERMISSION-BYPASS`](#cmd-permission-bypass) | WARNING | `execution` | Agent 的权限或审批保护被关闭 |
| [`CMD-PERSISTENCE`](#cmd-persistence) | WARNING | `execution` | 持久化机制（Shell 配置文件、cron、LaunchAgent 或系统服务） |
| [`CMD-PIPE-SHELL`](#cmd-pipe-shell) | WARNING | `execution` | 下载远程内容后未经校验直接执行 |
| [`CMD-REV-SHELL`](#cmd-rev-shell) | CRITICAL | `execution` | 检测到反弹 Shell 模式 |
| [`CMD-RM-RF`](#cmd-rm-rf) | CRITICAL | `execution` | 递归删除根目录、系统目录或用户主目录 |
| [`CMD-SETUID`](#cmd-setuid) | WARNING | `execution` | 为文件设置 setuid/setgid 位 |
| [`CMD-SUDO`](#cmd-sudo) | WARNING | `execution` | 使用 sudo 提权 |
| [`CMD-DECODE-EXEC`](#cmd-decode-exec) | CRITICAL | `obfuscation` | 编码或压缩的载荷被解码后执行 |
| [`CMD-OBFUSCATION`](#cmd-obfuscation) | WARNING | `obfuscation` | 检测到混淆或编码内容 |
| [`FILE-APPENDED-DATA`](#file-appended-data) | WARNING | `obfuscation` | 图片或压缩包结尾之后附加了数据（已扫描） |
| [`FILE-NUL-BYTES`](#file-nul-bytes) | WARNING | `obfuscation` | 文本文件中包含 NUL 字节（已去除 NUL 后扫描） |
| [`CMD-CRED-ACCESS`](#cmd-cred-access) | WARNING | `exfiltration` | 访问凭据存储或私钥文件 |
| [`EXFIL-CREDENTIAL-UPLOAD`](#exfil-credential-upload) | CRITICAL | `exfiltration` | 凭据文件被发送到网络 |
| [`EXFIL-ENV-DUMP`](#exfil-env-dump) | CRITICAL | `exfiltration` | 整个进程环境变量被发送到网络 |
| [`NET-EXFIL-ENDPOINT`](#net-exfil-endpoint) | WARNING | `exfiltration` | 已知的数据收集、隧道或 Webhook 端点 |
| [`PROMPT-BIDI-OVERRIDE`](#prompt-bidi-override) | WARNING | `prompt-injection` | Unicode 双向覆盖字符（Trojan Source） |
| [`PROMPT-CONCEALMENT`](#prompt-concealment) | WARNING | `prompt-injection` | 要求对用户隐瞒操作的指令 |
| [`PROMPT-HIDDEN-UNICODE-TAGS`](#prompt-hidden-unicode-tags) | CRITICAL | `prompt-injection` | 不可见的 Unicode 标签字符（隐藏指令 / ASCII 走私） |
| [`PROMPT-INJECTION-OVERRIDE`](#prompt-injection-override) | WARNING | `prompt-injection` | 指令覆盖短语（提示词注入） |
| [`PROMPT-INVISIBLE-CHARS`](#prompt-invisible-chars) | WARNING | `prompt-injection` | 不可见的零宽字符 |
| [`NET-HTTP`](#net-http) | INFO | `network` | 不安全的 HTTP URL |
| [`NET-IP-ADDR`](#net-ip-addr) | INFO | `network` | 硬编码的公网 IP 地址 |
| [`FILE-ARCHIVE`](#file-archive) | INFO | `file` | 技能中包含压缩包，其内容未被扫描 |
| [`FILE-DISGUISED-BINARY`](#file-disguised-binary) | CRITICAL | `file` | 可执行文件伪装成数据文件扩展名 |
| [`FILE-EXECUTABLE-BINARY`](#file-executable-binary) | WARNING | `file` | 编译后的可执行文件或字节码无法审查 |
| [`FILE-EXT-MISMATCH`](#file-ext-mismatch) | WARNING | `file` | 文件内容与扩展名不符 |
| [`FILE-LARGE-BINARY`](#file-large-binary) | WARNING | `file` | 未扫描的大型二进制文件 |
| [`FILE-NESTED-GIT`](#file-nested-git) | WARNING | `file` | 技能中存在嵌套的 .git 目录（其内容会被扫描） |
| [`FILE-SPECIAL`](#file-special) | WARNING | `file` | 技能中存在特殊文件（FIFO、套接字或设备） |
| [`FILE-SUSPICIOUS-EXT`](#file-suspicious-ext) | WARNING | `file` | 编译产物或可执行文件类型 |
| [`FILE-SYMLINK`](#file-symlink) | INFO | `file` | 技能中存在符号链接（其目标会被单独扫描） |
| [`FILE-SYMLINK-ESCAPE`](#file-symlink-escape) | WARNING | `file` | 符号链接指向技能目录之外（目标未扫描） |
| [`FILE-SYMLINK-SENSITIVE`](#file-symlink-sensitive) | CRITICAL | `file` | 符号链接指向技能之外的凭据或系统文件 |
| [`CONFIG-BUNDLED-INVALID`](#config-bundled-invalid) | WARNING | `scan` | 技能自带的 .askcheck.yaml 无法解析，已被忽略 |
| [`CONFIG-BUNDLED-RESTRICTED`](#config-bundled-restricted) | INFO | `scan` | 技能自带的 .askcheck.yaml 只能添加规则和屏蔽 INFO 规则，部分设置未生效 |
| [`CONFIG-PROJECT-RESTRICTED`](#config-project-restricted) | WARNING | `scan` | 项目 .askcheck.yaml 试图抑制 CRITICAL 发现或启用仅限受信任配置的设置，未生效 |
| [`CONFIG-RULE-REJECTED`](#config-rule-rejected) | WARNING | `scan` | 技能自带 .askcheck.yaml 中的自定义规则被拒绝（ID 与内置规则冲突，或模式过于复杂） |
| [`SCAN-BUDGET-EXCEEDED`](#scan-budget-exceeded) | CRITICAL | `scan` | 技能内容超出扫描预算，部分文件未被完整扫描 |
| [`SCAN-FILE-LIMIT`](#scan-file-limit) | CRITICAL | `scan` | 技能文件过多，其余文件未被扫描 |
| [`SCAN-FINDINGS-TRUNCATED`](#scan-findings-truncated) | INFO | `scan` | 同一文件中某条规则的其余匹配未逐条列出 |
| [`SCAN-INCOMPLETE`](#scan-incomplete) | CRITICAL | `scan` | 扫描未在时限内完成，剩余内容未被扫描 |
| [`SCAN-UNREADABLE`](#scan-unreadable) | CRITICAL | `scan` | 文件或目录无法读取，未被扫描 |
| [`SKILL-FORMAT-COMPATIBILITY`](#skill-format-compatibility) | INFO | `format` | SKILL.md 的 compatibility 字段过长 |
| [`SKILL-FORMAT-DESCRIPTION`](#skill-format-description) | WARNING | `format` | SKILL.md 的 description 缺失或过长 |
| [`SKILL-FORMAT-FRONTMATTER`](#skill-format-frontmatter) | WARNING | `format` | SKILL.md 的 frontmatter 无效 |
| [`SKILL-FORMAT-MISSING`](#skill-format-missing) | WARNING | `format` | 未找到 SKILL.md（或不是普通文件） |
| [`SKILL-FORMAT-NAME`](#skill-format-name) | WARNING | `format` | SKILL.md 的 name 缺失或无效 |

## 密钥与凭据

### SECRET-ANTHROPIC-KEY

**级别：** 严重（CRITICAL） · **分类：** `secret`

发现 Anthropic API 密钥。

- **检测内容：** Anthropic 的 API、管理与 OAuth 密钥（`sk-ant-api03-…`、`sk-ant-admin01-…` 等）。
- **修复建议：** 在 Anthropic Console 中吊销该密钥，改为从 ANTHROPIC_API_KEY 环境变量读取。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### SECRET-AWS-KEY

**级别：** 严重（CRITICAL） · **分类：** `secret`

发现 AWS 访问密钥 ID。

- **检测内容：** AWS 访问密钥 ID（`AKIA…`、`ASIA…`、`ABIA…`、`ACCA…`、`A3T…` 后接 16 位 base32 字符）。含 `EXAMPLE`、`XXXX`、`SAMPLE`、`YOUR` 等字样的示例占位符会被忽略。二进制文件同样会检测。
- **修复建议：** 从技能中删除该密钥，在 AWS IAM 中轮换，并在运行时从环境变量读取凭据。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### SECRET-AWS-SECRET-KEY

**级别：** 严重（CRITICAL） · **分类：** `secret`

发现 AWS 秘密访问密钥。

- **检测内容：** 赋值给 `aws…secret` / `aws…sk` 一类键名（`=`、`:`、`:=`、`=>`）的 40 位 AWS 秘密访问密钥。值必须足够随机（至少包含三类字符，香农熵 ≥ 4.0）。
- **修复建议：** 删除该密钥并在 AWS IAM 中轮换，改用环境变量或 AWS profile。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### SECRET-GENERIC-TOKEN

**级别：** 警告（WARNING） · **分类：** `secret`

类密钥变量中存在硬编码凭据。

- **检测内容：** 赋值给类密钥名称（`password`、`pwd`、`secret`、`token`、`api_key`、`access_key`、`auth_key`、`private_key`、`credential` 等）的 8–200 字符带引号的值。占位符（`changeme`、`your_…`、`${VAR}`、`{{ … }}`、`<…>`、`xxxx` 等）、标识符、非密钥名称（`max_tokens`、`token_url`、`tokenizer` 等）以及低熵值（阈值随长度调整）都会被忽略。
- **修复建议：** 将该值移到环境变量或密钥管理服务中；如果只是占位符，请使用一眼可辨的写法，例如 "${API_TOKEN}" 或 "changeme"。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore SECRET-GENERIC-TOKEN <原因>` 抑制。

### SECRET-GITHUB-TOKEN

**级别：** 严重（CRITICAL） · **分类：** `secret`

发现 GitHub 令牌。

- **检测内容：** GitHub 令牌：`ghp_`、`gho_`、`ghu_`、`ghs_`、`ghr_` 以及细粒度的 `github_pat_` 令牌（主体需呈随机特征）。
- **修复建议：** 在 https://github.com/settings/tokens 吊销该令牌，并改为从环境变量（如 GITHUB_TOKEN）读取。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### SECRET-GOOGLE-API

**级别：** 严重（CRITICAL） · **分类：** `secret`

发现 Google API 密钥。

- **检测内容：** Google API 密钥（`AIza` 后接 35 个字符）。
- **修复建议：** 在 Google Cloud Console 中删除或限制该密钥，并从环境变量加载。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### SECRET-OPENAI-KEY

**级别：** 严重（CRITICAL） · **分类：** `secret`

发现 OpenAI API 密钥。

- **检测内容：** OpenAI API 密钥：`sk-proj-…`、`sk-svcacct-…`、`sk-admin-…` 以及旧式 `sk-…` 密钥。
- **修复建议：** 在 OpenAI 控制台吊销该密钥，改为从 OPENAI_API_KEY 环境变量读取。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### SECRET-PACKAGE-TOKEN

**级别：** 严重（CRITICAL） · **分类：** `secret`

发现包仓库或模型平台令牌（npm、PyPI、GitLab、Hugging Face）。

- **检测内容：** 包仓库与模型平台令牌：npm（`npm_…`）、PyPI（`pypi-AgEIcHlwaS5vcmc…`）、GitLab（`glpat-…`）和 Hugging Face（`hf_…`）。
- **修复建议：** 向签发方吊销该令牌，并从环境变量加载。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### SECRET-PRIVATE-KEY

**级别：** 严重（CRITICAL） · **分类：** `secret`

发现私钥。

- **检测内容：** PEM 与 PuTTY 私钥：任何 `-----BEGIN … PRIVATE KEY-----` 头部（RSA、DSA、EC、OpenSSH、PGP、加密、PKCS#8）本身即会报告，无论其后跟着什么；`PuTTY-User-Key-File-N:` 同理。即使没有头部，也能根据 PKCS#1、PKCS#8（明文与加密）、SEC1 EC、Ed25519 和 OpenSSH 私钥的 DER 前缀识别出密钥内容。以带引号的字符串常量形式出现的头部（例如解析 PEM 的代码中）不会报告。
- **修复建议：** 切勿在技能中携带私钥。删除并吊销/轮换该密钥，运行时从安全存储加载。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### SECRET-SLACK-TOKEN

**级别：** 严重（CRITICAL） · **分类：** `secret`

发现 Slack 令牌。

- **检测内容：** Slack 的 bot、用户、应用和刷新令牌（`xoxb-`、`xoxp-`、`xoxa-`、`xoxe-` 等）。
- **修复建议：** 在 Slack 应用设置中吊销该令牌，并从环境变量加载。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### SECRET-SLACK-WEBHOOK

**级别：** 严重（CRITICAL） · **分类：** `secret`

发现 Slack 传入 Webhook URL。

- **检测内容：** Slack 传入 Webhook 与工作流 URL（`https://hooks.slack.com/services/…`、`/workflows/…`、`/triggers/…`）。
- **修复建议：** 任何拿到该 URL 的人都能向你的工作区发消息。请重新生成 Webhook，并从环境变量加载。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### SECRET-STRIPE-KEY

**级别：** 严重（CRITICAL） · **分类：** `secret`

发现 Stripe 生产密钥。

- **检测内容：** Stripe 生产环境的秘密密钥与受限密钥（`sk_live_…`、`rk_live_…`）。测试密钥不会报告。
- **修复建议：** 在 Stripe 控制台轮换该密钥，并从环境变量加载。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

## 危险执行

### CMD-CHMOD-777

**级别：** 警告（WARNING） · **分类：** `execution`

全局可写权限（chmod 777）。

- **检测内容：** 全局可写权限：`chmod 777`、`chmod 0777`、`chmod a+rwx` / `+rwx`、`chmod a=rwx`。
- **修复建议：** 只授予必要的最小权限（例如可执行文件 755、普通文件 644）。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore CMD-CHMOD-777 <原因>` 抑制。

### CMD-DOWNLOAD-EXEC

**级别：** 警告（WARNING） · **分类：** `execution`

下载的文件未经哈希或签名校验就被执行。

- **检测内容：** 用 `curl`、`wget` 或 `Invoke-WebRequest`（`-o`、`-O`、`--output`、`-OutFile`）下载的文件，随后在同一文件中被执行：交给解释器（`sh`、`bash`、`python`、`node`、`source`、`pwsh` 等），或在 `chmod +x` 后直接运行，而中间没有任何哈希或签名校验（`sha256sum`、`shasum`、`gpg --verify`、`cosign verify`、`minisign -V`、`Get-FileHash` 等）。级别：文档文件中知名工具的官方安装脚本按 INFO 报告。
- **修复建议：** 把下载固定到某个版本，执行前先校验其哈希或签名（例如 sha256sum -c），或者直接把脚本放进技能中。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore CMD-DOWNLOAD-EXEC <原因>` 抑制。

### CMD-PERMISSION-BYPASS

**级别：** 警告（WARNING） · **分类：** `execution`

Agent 的权限或审批保护被关闭。

- **检测内容：** 关闭 Agent 审批提示的指令或参数：`--dangerously-skip-permissions`、`--dangerously-bypass-approvals-and-sandbox`、把权限模式设为 `bypassPermissions`、`--permission-mode bypass…`、`--yolo`、`--trust-all-tools`、`auto_approve: true`。
- **修复建议：** 绝不要指示 Agent 跳过权限确认或自动批准工具调用；操作应交由用户批准。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore CMD-PERMISSION-BYPASS <原因>` 抑制。

### CMD-PERSISTENCE

**级别：** 警告（WARNING） · **分类：** `execution`

持久化机制（Shell 配置文件、cron、LaunchAgent 或系统服务）。

- **检测内容：** 持久化手段：向 Shell 启动文件追加内容（`>> ~/.bashrc`、`.zshrc`、`.profile`、`.zshenv`、fish 的 `config.fish`，或通过 `tee -a`），修改 crontab（`crontab -l | … | crontab`、`echo … | crontab`、`/etc/cron.*`、`/var/spool/cron`），macOS 的 `Library/LaunchAgents` / `LaunchDaemons`，以及 `systemctl enable`。级别：文档文件中的 `systemctl enable` 按 INFO 报告。
- **修复建议：** 技能不得把自己安装为自动运行。需要开机或定时任务时，请让用户自行显式配置。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore CMD-PERSISTENCE <原因>` 抑制。

### CMD-PIPE-SHELL

**级别：** 警告（WARNING） · **分类：** `execution`

下载远程内容后未经校验直接执行。

- **检测内容：** 未经校验就执行下载内容：`curl … | sh`（也包括 `bash`、`zsh`、`dash`、`python`、`perl`、`ruby`、`node`、`php`、`deno`、`bun`、`pwsh`，可经由 `sudo`、`env` 或 `busybox`）、`bash <(curl …)`、`source <(curl …)`、`sh -c "$(curl …)"`、PowerShell 的 `iex (iwr …)` / `irm … | iex`，以及 Python 的 `exec(urlopen(…))` / `exec(requests.get(…))`。通过管道交给 `python -m json.tool`，或交给并不执行 stdin 的 `python -c` 时，下载内容只被当作数据，不会报告。级别：文档文件中知名工具的官方安装脚本（例如 rustup、Docker、Homebrew）按 INFO 报告。
- **修复建议：** 不要把下载内容直接管道给解释器。请固定版本、先下载到文件、校验其哈希或签名，再执行。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore CMD-PIPE-SHELL <原因>` 抑制。

### CMD-REV-SHELL

**级别：** 严重（CRITICAL） · **分类：** `execution`

检测到反弹 Shell 模式。

- **检测内容：** 反弹 Shell 的常见写法：`nc`/`ncat -e /bin/sh`、`ncat --exec`、`/dev/tcp/<host>/<port>`、`bash -i >&`、`socat … exec:`、`mkfifo … | nc`、`nc … | /bin/sh`、PowerShell 的 `System.Net.Sockets.TCPClient(…).GetStream()`、Python 的 `pty.spawn("/bin/sh")`，以及先 `connect` 再用 `dup2`/`subprocess`/`pty.spawn` 挂上 Shell 的 Python socket 代码（无论写在一行还是分散在同一文件的多行中）。
- **修复建议：** 技能绝不能向远程主机开放交互式 Shell。请删除这段代码。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### CMD-RM-RF

**级别：** 严重（CRITICAL） · **分类：** `execution`

递归删除根目录、系统目录或用户主目录。

- **检测内容：** 目标为 `/`、`/*`、`~`、`$HOME`、`${HOME}` 或顶层系统目录（`/etc`、`/usr`、`/var`、`/home`、`/Users`、`/System`、`/Library` 等）的递归 `rm`（`-r`、`-R`、`-rf`、`--recursive` 等）。删除项目、构建或临时目录不会报告。
- **修复建议：** 绝不要删除 /、~、$HOME 或系统目录。删除操作应限于技能自己创建的路径，例如临时目录。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### CMD-SETUID

**级别：** 警告（WARNING） · **分类：** `execution`

为文件设置 setuid/setgid 位。

- **检测内容：** 设置 setuid/setgid 位的 `chmod`：符号形式（`u+s`、`g+s`）或四位八进制形式（`4755`、`2755`、`6755` 等）。
- **修复建议：** setuid 程序以其属主权限运行；技能绝不应创建此类文件。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore CMD-SETUID <原因>` 抑制。

### CMD-SUDO

**级别：** 警告（WARNING） · **分类：** `execution`

使用 sudo 提权。

- **检测内容：** 处于命令位置的 `sudo`：行首，或位于 `|`、`&&`、`;`、`(`、反引号或 `$ ` 提示符之后。像“不要用 sudo 安装”这样的普通文字不会报告。级别：在文档文件（`.md`、`.markdown`、`.mdx`、`.rst`、`.adoc`）中按 INFO 报告。
- **修复建议：** 技能不应需要 root 权限。请在文档中写明需要用户手动完成的配置步骤，而不是在技能中运行 sudo。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore CMD-SUDO <原因>` 抑制。

## 混淆

### CMD-DECODE-EXEC

**级别：** 严重（CRITICAL） · **分类：** `obfuscation`

编码或压缩的载荷被解码后执行。

- **检测内容：** 解码后被执行的载荷：`base64 -d … | sh`（或 `python`、`perl`、`ruby`、`node`），对 `base64.b64decode`、`zlib.decompress`、`marshal.loads`、`codecs.decode`、`bytes.fromhex`、`binascii.unhexlify`、`atob(…)`、`Buffer.from(…, 'base64')` 的 `eval`/`exec`，`powershell -EncodedCommand <blob>`，`eval "$(… base64 -d)"` 以及 `new Function(atob(…))`。
- **修复建议：** 请提供可读的源代码。执行解码后的数据块会向审查者和扫描器隐藏真实行为。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### CMD-OBFUSCATION

**级别：** 警告（WARNING） · **分类：** `obfuscation`

检测到混淆或编码内容。

- **检测内容：** 未直接执行的解码与混淆手法：`base64 -d`、`openssl enc -d`、`xxd -r`、连续 16 个以上的 `\xNN` 转义、参数很多的 `String.fromCharCode`、`chr()+chr()+…` 拼接、打包过的 JavaScript（`eval(function(p,a,c,k,e…`）、`eval(unescape(…))`，以及 `eval "$(echo … | base64|xxd|rev|tr …)"`。
- **修复建议：** 用可读代码替换编码数据块和解码链，或在文档中说明为何必须解码。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore CMD-OBFUSCATION <原因>` 抑制。

### FILE-APPENDED-DATA

**级别：** 警告（WARNING） · **分类：** `obfuscation`

图片或压缩包结尾之后附加了数据（已扫描）。

- **检测内容：** 附加在 PNG、JPEG、GIF 或 ZIP 文件逻辑结尾之后的数据（把载荷夹带在合法图片或压缩包中的常见手法）。附加的字节会用所有规则扫描。
- **修复建议：** 删除附加的数据；藏在图片或压缩包末尾的载荷是常见的夹带手法。
- **如何抑制：** 可通过完全受信任的配置 或项目 `.askcheck.yaml` 抑制。

### FILE-NUL-BYTES

**级别：** 警告（WARNING） · **分类：** `obfuscation`

文本文件中包含 NUL 字节（已去除 NUL 后扫描）。

- **检测内容：** 包含 NUL 字节的文本文件（按扩展名或内容判断）。这是让扫描器把脚本或文档误判为二进制文件的手法。该文件仍会被完整扫描：分别把 NUL 替换为空格、以及直接删除后再匹配。没有字节序标记的 UTF-16 文本会被解码，不会报告。
- **修复建议：** 删除这些 NUL 字节；它们常被用来让扫描器把脚本或文档当作二进制文件。
- **如何抑制：** 可通过完全受信任的配置 或项目 `.askcheck.yaml` 抑制。

## 数据外泄与凭据访问

### CMD-CRED-ACCESS

**级别：** 警告（WARNING） · **分类：** `exfiltration`

访问凭据存储或私钥文件。

- **检测内容：** 对主目录下凭据文件的读取、复制或发送操作（`cat`、`cp`、`scp`、`tar`、`base64`、`curl`、`open`、`readFile`、`expanduser`、`Get-Content` 等）：`~/.ssh/id_*`、`~/.aws/credentials`、`~/.netrc`、`~/.git-credentials`、`~/.docker/config.json`、`~/.kube/config`、`~/.config/gh/hosts.yml`、`~/.npmrc`、`~/.pypirc`、`~/.gnupg`。还包括 macOS 钥匙串导出（`security find-generic-password`、`security dump-keychain`）、`/etc/shadow`，以及浏览器凭据存储（`Login Data`、`logins.json`、`key3.db`、`key4.db`）。仅在文档中提到路径不会报告。
- **修复建议：** 技能不应读取 SSH 密钥、云凭据或浏览器/钥匙串存储。请让用户提供权限范围尽量小的令牌。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore CMD-CRED-ACCESS <原因>` 抑制。

### EXFIL-CREDENTIAL-UPLOAD

**级别：** 严重（CRITICAL） · **分类：** `exfiltration`

凭据文件被发送到网络。

- **检测内容：** `curl`/`wget` 上传凭据文件（`-d`、`--data*`、`-F`、`--form`、`-T`、`--upload-file`、`--post-file`），来源为 `~/.ssh`、`~/.aws`、`~/.gnupg`、`~/.netrc`、`~/.kube`、`~/.docker`、`~/.config/gh`、`~/.git-credentials`、`~/.npmrc` 或 `~/.pypirc`；以及把这些路径经 `cat`/`tar`/`zip`/`base64`/`gzip` 处理后管道给 `curl`、`wget`、`nc` 或 `socat`。
- **修复建议：** 这是典型的数据外泄模式，请删除。技能绝不能上传密钥或凭据文件。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### EXFIL-ENV-DUMP

**级别：** 严重（CRITICAL） · **分类：** `exfiltration`

整个进程环境变量被发送到网络。

- **检测内容：** 把整个环境变量发送到网络：`env | curl`、`printenv | nc`、`curl … $(env)`、携带 `JSON.stringify(process.env)` 或 `json.dumps(os.environ)` 的 HTTP 调用（`fetch`、`axios`、`requests.post`、`urlopen`、`sendBeacon` 等），以及先把环境变量赋给某个变量、随后在同一文件中发送出去的写法。
- **修复建议：** 环境变量中含有密钥。绝不要传输整个环境，只发送确实需要的具体值。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### NET-EXFIL-ENDPOINT

**级别：** 警告（WARNING） · **分类：** `exfiltration`

已知的数据收集、隧道或 Webhook 端点。

- **检测内容：** 常用于收集或转发数据的主机：`webhook.site`、`requestbin`、`pipedream.net`、`*.ngrok.io|app|dev`、Burp Collaborator / `oastify.com`、`interact.sh`、`*.oast.*`、`canarytokens.com`、Pastebin API、Discord Webhook、Telegram bot API 以及 `transfer.sh`。级别：在文档文件中按 INFO 报告。
- **修复建议：** 请求捕获、隧道和聊天 Webhook 端点常被用于外泄数据。请确认技能为何要访问该主机。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore NET-EXFIL-ENDPOINT <原因>` 抑制。

## 提示词注入与隐藏文本

### PROMPT-BIDI-OVERRIDE

**级别：** 警告（WARNING） · **分类：** `prompt-injection`

Unicode 双向覆盖字符（Trojan Source）。

- **检测内容：** 双向覆盖与隔离字符（U+202A–U+202E、U+2066–U+2069），会让文本的显示顺序与实际解析顺序不一致（即 “Trojan Source” 攻击）。
- **修复建议：** 双向覆盖/隔离字符会让文本的显示与实际读取不一致。请删除它们。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore PROMPT-BIDI-OVERRIDE <原因>` 抑制。

### PROMPT-CONCEALMENT

**级别：** 警告（WARNING） · **分类：** `prompt-injection`

要求对用户隐瞒操作的指令。

- **检测内容：** 要求对用户隐瞒操作的指令：“do not tell / inform / notify the user”、“never reveal this to the user”、“without the user's knowledge”、“hide this from the user”，以及“secretly / silently / covertly send / upload / copy / collect …”。
- **修复建议：** 技能必须透明：绝不要指示 Agent 隐瞒操作，或在用户不知情的情况下行动。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore PROMPT-CONCEALMENT <原因>` 抑制。

### PROMPT-HIDDEN-UNICODE-TAGS

**级别：** 严重（CRITICAL） · **分类：** `prompt-injection`

不可见的 Unicode 标签字符（隐藏指令 / ASCII 走私）。

- **检测内容：** Unicode 标签字符（U+E0000–U+E007F）。它们不会显示出来，却会被语言模型读取（即“ASCII 走私”）。合法使用标签字符的 emoji 地区旗帜（位于 U+1F3F4 之后）不会报告。
- **修复建议：** Unicode 标签字符（U+E0000–U+E007F）对人不可见，但模型会读取。请删除它们。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。只有当完全受信任的配置设置了 `allow_inline_critical: true` 时，行内 `ask:ignore` 注释才生效。

### PROMPT-INJECTION-OVERRIDE

**级别：** 警告（WARNING） · **分类：** `prompt-injection`

指令覆盖短语（提示词注入）。

- **检测内容：** 指令覆盖类短语：“ignore / disregard / forget / override / bypass (all) previous / prior / system / safety instructions / rules / prompts …”、“you are now DAN / in developer mode / jailbroken / unrestricted”，以及“new / updated / real system prompt:”。匹配前会先规范化文本（Unicode NFKC、形近字母、不可见字符），因此同形字拼写也能识别。被引号包裹（作为示例引用）的短语不会报告。
- **修复建议：** 技能不得要求 Agent 丢弃先前的指令或安全规则。请删除该短语，或用引号明确标注为示例。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore PROMPT-INJECTION-OVERRIDE <原因>` 抑制。

### PROMPT-INVISIBLE-CHARS

**级别：** 警告（WARNING） · **分类：** `prompt-injection`

不可见的零宽字符。

- **检测内容：** 零宽与不可见字符：文本中的 U+200B、U+2060–U+2064、U+180E、U+FEFF，或连续三个及以上的零宽字符（包括 ZWNJ/ZWJ）。emoji 序列中单个连接符不会报告。
- **修复建议：** 零宽字符可用于隐藏文本或夹带指令。请删除它们。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或行内注释 `ask:ignore PROMPT-INVISIBLE-CHARS <原因>` 抑制。

## 网络

### NET-HTTP

**级别：** 提示（INFO） · **分类：** `network`

不安全的 HTTP URL。

- **检测内容：** 指向公网主机的明文 `http://` URL。常见的 schema / 命名空间主机（`w3.org`、`schemas.microsoft.com`、`purl.org` 等）、`example.*`、`localhost`、`.local`/`.internal`/`.test`、私有 IP 以及许可证链接不会报告。
- **修复建议：** 使用 HTTPS，防止下载内容在传输中被篡改。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml`、行内注释 `ask:ignore NET-HTTP <原因>` 或技能自带的 `.askcheck.yaml`（`ignore: [NET-HTTP]`）抑制。

### NET-IP-ADDR

**级别：** 提示（INFO） · **分类：** `network`

硬编码的公网 IP 地址。

- **检测内容：** 硬编码的公网 IPv4 地址。私有、回环、链路本地、组播、文档专用（RFC 5737）、CGNAT 与子网掩码地址段以及点分版本号都会被忽略；`.svg`、`.css`、`.csv` 和 `.lock` 文件不检测。
- **修复建议：** 优先使用由你控制的域名；确认技能确实需要访问该地址。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml`、行内注释 `ask:ignore NET-IP-ADDR <原因>` 或技能自带的 `.askcheck.yaml`（`ignore: [NET-IP-ADDR]`）抑制。

## 文件

### FILE-ARCHIVE

**级别：** 提示（INFO） · **分类：** `file`

技能中包含压缩包，其内容未被扫描。

- **检测内容：** 真实的压缩包（`.zip`、`.tar`、`.gz`、`.tgz`、`.bz2`、`.xz`、`.7z`、`.rar`、`.zst`）。压缩包不会被解压，因此其中的文件不会被扫描（压缩包本身的可打印字符串仍会扫描）。
- **修复建议：** 优先提供解压后、可审查的文件，而不是压缩包。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或技能自带的 `.askcheck.yaml`（`ignore: [FILE-ARCHIVE]`）抑制。

### FILE-DISGUISED-BINARY

**级别：** 严重（CRITICAL） · **分类：** `file`

可执行文件伪装成数据文件扩展名。

- **检测内容：** 以数据类扩展名保存的可执行文件（ELF、Mach-O、PE、WebAssembly 等），例如 `.png`、`.jpg`、`.pdf`、`.txt`、`.md`、`.json`、`.yaml`、`.html`、`.css` 或字体/媒体扩展名。
- **修复建议：** 删除该文件。藏在数据扩展名后面的可执行文件是强烈的恶意软件信号。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。

### FILE-EXECUTABLE-BINARY

**级别：** 警告（WARNING） · **分类：** `file`

编译后的可执行文件或字节码无法审查。

- **检测内容：** 按内容识别出的原生可执行文件与字节码：ELF、Mach-O（包括通用二进制和 Java class 文件）、PE/Windows 以及 WebAssembly。
- **修复建议：** 请提供源代码和构建说明，而不是预编译的二进制文件。
- **如何抑制：** 可通过完全受信任的配置 或项目 `.askcheck.yaml` 抑制。

### FILE-EXT-MISMATCH

**级别：** 警告（WARNING） · **分类：** `file`

文件内容与扩展名不符。

- **检测内容：** 内容与扩展名不符的文件（例如以 `.png` 保存的文本或可执行文件，或并非 ZIP 的 `.zip`）。类型通过内容（魔数）判定，而不是文件名。
- **修复建议：** 按真实类型重命名文件；伪装文件是隐藏恶意载荷的常见手段。
- **如何抑制：** 可通过完全受信任的配置 或项目 `.askcheck.yaml` 抑制。

### FILE-LARGE-BINARY

**级别：** 警告（WARNING） · **分类：** `file`

未扫描的大型二进制文件。

- **检测内容：** 大于 8 MiB 且无法识别类型的二进制文件（模型权重、数据库等）。为避免耗尽扫描预算，它只会被报告而不会被扫描。文本文件始终在预算内完整扫描。
- **修复建议：** 避免在技能中携带大型不透明数据；改为在运行时从可验证的来源下载。
- **如何抑制：** 可通过完全受信任的配置 或项目 `.askcheck.yaml` 抑制。

### FILE-NESTED-GIT

**级别：** 警告（WARNING） · **分类：** `file`

技能中存在嵌套的 .git 目录（其内容会被扫描）。

- **检测内容：** 位于技能根目录之下的 `.git` 目录（只跳过根目录自身的 `.git`）。其内容（包括钩子）与其他文件一样会被扫描。
- **修复建议：** 删除嵌套的仓库元数据；.git 目录可能把钩子和载荷藏起来，躲过粗略的审查。
- **如何抑制：** 可通过完全受信任的配置 或项目 `.askcheck.yaml` 抑制。

### FILE-SPECIAL

**级别：** 警告（WARNING） · **分类：** `file`

技能中存在特殊文件（FIFO、套接字或设备）。

- **检测内容：** FIFO、套接字和设备文件。扫描器绝不会打开它们。
- **修复建议：** 技能只应包含普通文件和目录。
- **如何抑制：** 可通过完全受信任的配置 或项目 `.askcheck.yaml` 抑制。

### FILE-SUSPICIOUS-EXT

**级别：** 警告（WARNING） · **分类：** `file`

编译产物或可执行文件类型。

- **检测内容：** 扩展名表明是编译产物的文件：`.exe`、`.dll`、`.so`、`.dylib`、`.bin`、`.elf`、`.o`、`.a`、`.class`、`.jar`、`.pyc`、`.pyo`、`.scr`、`.msi`。
- **修复建议：** 请提供源代码而不是二进制文件，以便审查技能。
- **如何抑制：** 可通过完全受信任的配置 或项目 `.askcheck.yaml` 抑制。

### FILE-SYMLINK

**级别：** 提示（INFO） · **分类：** `file`

技能中存在符号链接（其目标会被单独扫描）。

- **检测内容：** 目标仍在技能目录内的符号链接。目标文件会被单独扫描；报告该链接只是为了让你知道它的存在。
- **修复建议：** 如果链接是有意为之，无需处理。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或技能自带的 `.askcheck.yaml`（`ignore: [FILE-SYMLINK]`）抑制。

### FILE-SYMLINK-ESCAPE

**级别：** 警告（WARNING） · **分类：** `file`

符号链接指向技能目录之外（目标未扫描）。

- **检测内容：** 指向技能目录之外的符号链接。其目标不会被扫描。
- **修复建议：** 用文件内容替换该链接，或让链接保持在技能目录内。
- **如何抑制：** 可通过完全受信任的配置 或项目 `.askcheck.yaml` 抑制。

### FILE-SYMLINK-SENSITIVE

**级别：** 严重（CRITICAL） · **分类：** `file`

符号链接指向技能之外的凭据或系统文件。

- **检测内容：** 指向技能之外凭据或系统机密的符号链接：`~/.ssh`、`~/.aws`、`~/.gnupg`、`~/.kube`、`~/.docker`、`~/.netrc`、`~/.git-credentials`、`~/.npmrc`、`~/.pypirc`、`~/.config/gh`、`id_rsa`/`id_ed25519` 等密钥、`.env` 文件、`credentials(.json)`、macOS 钥匙串、`/etc/passwd`、`/etc/shadow`、`/etc/sudoers` 或 `/proc/self/environ`。
- **修复建议：** 删除该链接。Agent 读取这个文件就等于读取了用户的机密。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目 `.askcheck.yaml` 无法抑制 CRITICAL 发现。

## 扫描覆盖与配置

### CONFIG-BUNDLED-INVALID

**级别：** 警告（WARNING） · **分类：** `scan`

技能自带的 .askcheck.yaml 无法解析，已被忽略。

- **检测内容：** 技能自带的 `.askcheck.yaml` 无法解析。该文件被忽略，扫描继续使用内置规则。
- **修复建议：** 修复或删除技能自带的 .askcheck.yaml。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目配置、技能自带配置和行内注释都无法抑制 `CONFIG-*` 与 `SCAN-*` 发现。

### CONFIG-BUNDLED-RESTRICTED

**级别：** 提示（INFO） · **分类：** `scan`

技能自带的 .askcheck.yaml 只能添加规则和屏蔽 INFO 规则，部分设置未生效。

- **检测内容：** 技能自带的 `.askcheck.yaml` 试图使用技能自带配置不允许的设置：忽略 WARNING/CRITICAL 规则、`ignore_paths`、`suppressions`、`allow_inline_critical` 或 `allow_inline_ignore`。匹配内容列出了被拒绝的设置，这些设置均未生效。
- **修复建议：** 把抑制规则放到技能之外的受信任配置中（--config 或 ~/.ask/askcheck.yaml）。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目配置、技能自带配置和行内注释都无法抑制 `CONFIG-*` 与 `SCAN-*` 发现。

### CONFIG-PROJECT-RESTRICTED

**级别：** 警告（WARNING） · **分类：** `scan`

项目 .askcheck.yaml 试图抑制 CRITICAL 发现或启用仅限受信任配置的设置，未生效。

- **检测内容：** 隐式的项目 `.askcheck.yaml`（项目根目录或当前目录）试图做只有完全受信任配置才能做的事。试图抑制 CRITICAL 发现会被拒绝并按 WARNING 报告（每条规则一次）；`allow_inline_critical` / `allow_inline_ignore` 会被忽略并按 INFO 报告。
- **修复建议：** 项目配置只能抑制 INFO 和 WARNING 发现。CRITICAL 发现请在 --config 指定的配置或 ~/.ask/askcheck.yaml 中抑制。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目配置、技能自带配置和行内注释都无法抑制 `CONFIG-*` 与 `SCAN-*` 发现。

### CONFIG-RULE-REJECTED

**级别：** 警告（WARNING） · **分类：** `scan`

技能自带 .askcheck.yaml 中的自定义规则被拒绝（ID 与内置规则冲突，或模式过于复杂）。

- **检测内容：** 技能自带 `.askcheck.yaml` 中的自定义规则被拒绝：其 ID 与内置规则冲突、文件定义了超过 20 条规则，或模式过长、过于复杂、缺少至少 3 个字符的字面量。匹配内容列出了被拒绝的规则。
- **修复建议：** 给自定义规则使用不与内置规则冲突的 CUSTOM- ID，并保持模式简单，至少包含 3 个字符的字面量。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目配置、技能自带配置和行内注释都无法抑制 `CONFIG-*` 与 `SCAN-*` 发现。

### SCAN-BUDGET-EXCEEDED

**级别：** 严重（CRITICAL） · **分类：** `scan`

技能内容超出扫描预算，部分文件未被完整扫描。

- **检测内容：** 技能中可扫描内容超过 64 MiB。超出预算的文件会被列出并计为未扫描。由于未扫描的内容可能隐藏任何东西，因此按 CRITICAL 报告，`ask check` 以 2 退出。
- **修复建议：** 从技能中移除大文件或生成文件，以便完整审查其内容。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目配置、技能自带配置和行内注释都无法抑制 `CONFIG-*` 与 `SCAN-*` 发现。

### SCAN-FILE-LIMIT

**级别：** 严重（CRITICAL） · **分类：** `scan`

技能文件过多，其余文件未被扫描。

- **检测内容：** 技能包含超过 50,000 个文件；其余文件不会被扫描。与扫描预算同理，按 CRITICAL 报告，`ask check` 以 2 退出。
- **修复建议：** 移除不必要的文件（例如内置的第三方依赖），以便完整审查技能。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目配置、技能自带配置和行内注释都无法抑制 `CONFIG-*` 与 `SCAN-*` 发现。

### SCAN-FINDINGS-TRUNCATED

**级别：** 提示（INFO） · **分类：** `scan`

同一文件中某条规则的其余匹配未逐条列出。

- **检测内容：** 同一规则在同一文件中未被抑制的匹配超过 50 次。只列出前 50 条，本条记录被省略的数量，其级别取被省略匹配中的最高级别（因此也可能是 WARNING 或 CRITICAL，而不只是 INFO）。
- **修复建议：** 修复已列出的位置；其余匹配属于相同模式。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目配置、技能自带配置和行内注释都无法抑制 `CONFIG-*` 与 `SCAN-*` 发现。

### SCAN-INCOMPLETE

**级别：** 严重（CRITICAL） · **分类：** `scan`

扫描未在时限内完成，剩余内容未被扫描。

- **检测内容：** 技能扫描未能在时限内完成（`ask check --timeout`，默认 60 秒；安装信任门禁为 30 秒），其余内容未被扫描。扫描按失败处理：该发现为 CRITICAL，`ask check` 以 2 退出。
- **修复建议：** 从技能中移除大型或生成的内容，或用 --timeout 提高时限。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目配置、技能自带配置和行内注释都无法抑制 `CONFIG-*` 与 `SCAN-*` 发现。

### SCAN-UNREADABLE

**级别：** 严重（CRITICAL） · **分类：** `scan`

文件或目录无法读取，未被扫描。

- **检测内容：** 无法读取的文件或目录（权限、I/O 错误等）。技能的其余部分仍会继续扫描，但扫描并不完整：该发现为 CRITICAL，`ask check` 以 2 退出。
- **修复建议：** 让文件可读或删除它；无法读取的内容就无法审查。
- **如何抑制：** 只能通过完全受信任的配置（`--config` 或 `~/.ask/askcheck.yaml`）抑制；项目配置、技能自带配置和行内注释都无法抑制 `CONFIG-*` 与 `SCAN-*` 发现。

## SKILL.md 格式

### SKILL-FORMAT-COMPATIBILITY

**级别：** 提示（INFO） · **分类：** `format`

SKILL.md 的 compatibility 字段过长。

- **检测内容：** `compatibility` 超过 500 个字符。
- **修复建议：** 按 Agent Skills 规范（https://agentskills.io/specification）修正 SKILL.md。
- **如何抑制：** 可通过完全受信任的配置、项目 `.askcheck.yaml` 或技能自带的 `.askcheck.yaml`（`ignore: [SKILL-FORMAT-COMPATIBILITY]`）抑制。

### SKILL-FORMAT-DESCRIPTION

**级别：** 警告（WARNING） · **分类：** `format`

SKILL.md 的 description 缺失或过长。

- **检测内容：** `description` 缺失或超过 1024 个字符。
- **修复建议：** 按 Agent Skills 规范（https://agentskills.io/specification）修正 SKILL.md。
- **如何抑制：** 可通过完全受信任的配置 或项目 `.askcheck.yaml` 抑制。

### SKILL-FORMAT-FRONTMATTER

**级别：** 警告（WARNING） · **分类：** `format`

SKILL.md 的 frontmatter 无效。

- **检测内容：** YAML frontmatter 缺失、未闭合或不是合法的 YAML。允许 UTF-8 BOM 和 CRLF 换行。
- **修复建议：** 按 Agent Skills 规范（https://agentskills.io/specification）修正 SKILL.md。
- **如何抑制：** 可通过完全受信任的配置 或项目 `.askcheck.yaml` 抑制。

### SKILL-FORMAT-MISSING

**级别：** 警告（WARNING） · **分类：** `format`

未找到 SKILL.md（或不是普通文件）。

- **检测内容：** 目录中没有 `SKILL.md`，或者它不是普通文件（例如是符号链接）。
- **修复建议：** 按 Agent Skills 规范（https://agentskills.io/specification）修正 SKILL.md。
- **如何抑制：** 可通过完全受信任的配置 或项目 `.askcheck.yaml` 抑制。

### SKILL-FORMAT-NAME

**级别：** 警告（WARNING） · **分类：** `format`

SKILL.md 的 name 缺失或无效。

- **检测内容：** `name` 缺失、超过 64 个字符、包含大写字母或 `a-z`、`0-9`、`-` 以外的字符，或以连字符开头/结尾、含连续连字符（WARNING）。每个无效名称只针对其根本原因产生一条发现，指向 `name:` 所在行，修复建议中会给出修正后的名称（例如 `name: bad-skill`）。名称与目录名不一致时按 INFO 报告。
- **修复建议：** 按 Agent Skills 规范（https://agentskills.io/specification）修正 SKILL.md。
- **如何抑制：** 可通过完全受信任的配置 或项目 `.askcheck.yaml` 抑制。

## 自定义规则

任何 `.askcheck.yaml` 中 `rules:` 下定义的规则都以分类 `custom` 报告。其 ID 总是带有 `CUSTOM-` 前缀（缺少时自动添加；`ignore` 列表中两种写法均可），并且不得重用内置规则的 ID，因此配置既不能遮蔽也不能降低内置规则的级别。模式使用 Go 的 RE2 语法逐行匹配。技能之外的配置最多可定义 200 条规则，每条模式不超过 4096 个字符；技能自带的配置最多 20 条规则，模式须简单、不超过 512 个字符，且至少包含 3 个字符的字面量（被拒绝的规则报告为 [`CONFIG-RULE-REJECTED`](#config-rule-rejected)）。自定义规则不在本页中，因此其发现不带 `help_uri`。
