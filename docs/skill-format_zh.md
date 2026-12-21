# SKILL.md 格式

每个技能都是一个包含 `SKILL.md` 文件的目录，该文件描述技能的用途。ASK 遵循 [Agent Skills 规范](https://agentskills.io/specification)：`ask install` 会拒绝没有 `SKILL.md` 的目标，`ask check` 会报告格式问题。

---

## 基本结构

`SKILL.md` 由两部分组成：
1. **YAML frontmatter** —— 位于两行 `---` 之间的结构化元数据
2. **Markdown 正文** —— Agent 阅读的使用说明

```markdown
---
name: my-skill
description: Extracts tables from PDF invoices and exports them as CSV. Use when the user asks to process invoices.
version: 1.0.0
---

# My Skill

详细说明写在这里……
```

支持 UTF-8 字节序标记（BOM）和 Windows（CRLF）换行。

---

## Frontmatter 字段

### 必填字段

| 字段 | 规则 |
| :--- | :--- |
| `name` | 1–64 个字符：小写字母、数字和单个连字符；不能以连字符开头或结尾。应与目录名一致。 |
| `description` | 1–1024 个字符。说明技能做什么、**以及何时使用**；Agent 据此决定何时加载该技能。 |

### 可选字段

| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `version` | string | 语义化版本（`1.0.0`、`v1.2.3-rc.1`） |
| `author` | string | 技能作者或组织 |
| `license` | string | 许可证标识（如 `MIT`） |
| `tags` | list | 可搜索的标签 |
| `compatibility` | string | 运行环境要求，最多 500 个字符 |
| `allowed-tools` | string 或 list | 技能预期 Agent 使用的工具，如 `Read Grep Bash(git:*)` |
| `metadata` | map | 其他字符串键值对（可接受嵌套值，以 JSON 文本保留） |
| `dependencies` | list | 技能需要的软件包或工具（仅供参考；`ask skill info` 会显示，ASK 不会安装） |

---

## 完整示例

````markdown
---
name: browser-use
description: Automates web browsers with Playwright. Use when the user asks to open, read or interact with a web page.
version: 1.2.0
author: browser-use
license: MIT
compatibility: Requires Python 3.10+ and Playwright
tags:
  - browser
  - automation
dependencies:
  - playwright
---

# Browser Use

让 AI Agent 能够操作网页浏览器的技能。

## 准备

```bash
pip install playwright
playwright install chromium
```

## 用法

逐步说明 Agent 应如何使用 `scripts/` 中的脚本。
````

---

## 校验

`ask check`（以及 `ask skill test`）会校验 `SKILL.md`。问题以 `format` 分类报告；它们只影响信任评分中的质量部分，且永远不会是 CRITICAL：

| 规则 | 级别 | 触发条件 |
| :--- | :--- | :--- |
| [`SKILL-FORMAT-MISSING`](security-rules_zh.md#skill-format-missing) | WARNING | 没有 `SKILL.md`，或它不是普通文件 |
| [`SKILL-FORMAT-FRONTMATTER`](security-rules_zh.md#skill-format-frontmatter) | WARNING | frontmatter 缺失、未闭合或不是合法 YAML |
| [`SKILL-FORMAT-NAME`](security-rules_zh.md#skill-format-name) | WARNING / INFO | 名称缺失或无效（WARNING）；与目录名不一致（INFO） |
| [`SKILL-FORMAT-DESCRIPTION`](security-rules_zh.md#skill-format-description) | WARNING | 描述缺失或超过 1024 个字符 |
| [`SKILL-FORMAT-COMPATIBILITY`](security-rules_zh.md#skill-format-compatibility) | INFO | `compatibility` 超过 500 个字符 |

此外，描述短于 40 个字符、正文几乎为空或缺少 `version` 时，信任评分也会扣减质量分。

---

## 创建新技能

```bash
ask skill create my-new-skill
```

名称必须符合上述规则。命令会在当前目录中创建：

```
my-new-skill/
├── SKILL.md           # 元数据与说明
├── README.md          # 面向人的文档
├── prompts/           # 提示词模板（example.md）
├── scripts/           # 辅助脚本（hello.sh）
├── references/        # 参考资料（ref.md）
├── assets/            # 静态资源
├── .env.example       # 技能所需的环境变量
└── .askcheck.yaml     # 技能自带的扫描配置（只能添加规则和屏蔽 INFO 规则）
```

之后运行 `ask check my-new-skill/` 和 `ask skill test my-new-skill/`。

---

## 最佳实践

1. **写好描述**：说明技能做什么、何时使用，至少 40 个字符。
2. **使用语义化版本**并打标签，方便用户固定版本 `source@v1.2.0`。
3. **提供源码而非二进制**：编译产物、压缩包和大型数据块无法审查，会被扫描器标记。
4. **绝不提交密钥**：从环境变量读取凭据，并在 `.env.example` 中说明。
5. **避免高风险写法**：`curl | sh`、`sudo`、修改 Shell 配置文件或指示 Agent 跳过权限确认，都会降低信任评分。详见[安全规则](security-rules_zh.md)。
