# 技能来源

ASK 可以从多个来源搜索和安装技能。本文介绍来源的工作原理、如何配置，以及安装参数如何被解析为精确的来源。

---

## 默认来源

ASK 预置了六个来源：

| 名称 | 类型 | URL | 说明 |
| :--- | :--- | :--- | :--- |
| `featured` | registry | `yeasy/awesome-agent-skills/registry/index.json` | 精选技能注册表 |
| `anthropics` | dir | `anthropics/skills/skills` | Anthropic 官方技能 |
| `openai` | dir | `openai/skills/skills` | OpenAI 官方技能 |
| `composio` | dir | `ComposioHQ/awesome-claude-skills` | Awesome Claude Skills |
| `vercel` | dir | `vercel-labs/agent-skills` | Vercel AI SDK 技能 |
| `openclaw` | dir | `openclaw/openclaw/skills` | OpenClaw 技能 |

---

## 来源类型

### 目录来源（`dir`）

Git 仓库中的一个路径。`ask repo add` 创建的就是这种来源。

```yaml
repos:
  - name: anthropics
    type: dir
    url: anthropics/skills/skills   # owner/repo[/path]
```

- 由 `ask repo sync` 克隆一次到本地缓存（`~/.ask/repos/`），之后的搜索和名称解析都可以离线完成，不受 API 限流影响。缓存只下载 `SKILL.md` 文件（需 git 2.35 或更高版本），安装时再获取完整技能
- 会发现嵌套的技能（任何包含 `SKILL.md` 的目录）
- 可以是私有仓库（`private: true`），也可以托管在 GitHub Enterprise 上（`base_url`）

### 注册表来源（`registry`）

一个列出精选技能及其元数据的 JSON 索引文件。

```yaml
repos:
  - name: featured
    type: registry
    url: yeasy/awesome-agent-skills/registry/index.json
```

索引文件从仓库的 `main` 或 `master` 分支获取。

### 主题来源（`topic`）

在 GitHub 上搜索带有特定主题标签的仓库。

```yaml
repos:
  - name: community
    type: topic
    url: "agent-skill OR topic:agent-skills"
```

主题搜索使用 GitHub Search API，限额较低（见[下文](#github-api-限流)）；结果质量参差不齐。

### SkillHub（`skillhub`）

`skillhub` 类型的来源会搜索 [SkillHub](https://www.skillhub.club)。此外，无论是否配置了该来源，安装时如果本地索引和已配置的注册表中都没有该技能名，都可能通过 SkillHub 的 API 解析；这类安装需要确认（交互式提示或 `--yes`），因为名称是远程匹配的，而不是由您明确指定的。

---

## 添加自定义来源

```bash
ask repo add my-org/agent-skills                    # 名称为 "my-org/agent-skills"
ask repo add https://github.com/my-org/agent-skills # 也支持完整 URL
ask repo add my-org/agent-skills/skills --name team # 指定更短的名称
ask repo add my-org/private-skills --private --sync # 私有仓库，并立即同步
```

仓库默认命名为 `owner/repo`；用 `ask install <name>/<skill>` 安装其中的技能（例如 `ask install team/pdf`）。`ask repo add` 会校验仓库、识别技能所在位置，并拒绝重复添加。您也可以直接编辑 `ask.yaml`：

```yaml
repos:
  - name: team
    type: dir
    url: my-org/agent-skills/skills
```

### 私有仓库与 GitHub Enterprise

ASK 永远不会保存令牌。请在运行时提供凭据：

```bash
export GITHUB_TOKEN=ghp_...        # 或 GH_TOKEN、ASK_GITHUB_TOKEN，或者：gh auth login
ask repo add my-org/private-skills --private

export GH_ENTERPRISE_TOKEN=...     # 或者：gh auth login --hostname ghe.example.com
export ASK_GIT_HOSTS=ghe.example.com
ask repo add platform/skills --base-url https://ghe.example.com/api/v3
```

`--token` 只对单条命令有效，不会被保存。Enterprise 凭据只会发送给您明确信任的主机：全局 `~/.ask/config.yaml` 中的 `base_url`、`ASK_GIT_HOSTS`，或在当前命令行中输入的主机。完整规则见[配置](configuration_zh.md#环境变量)。

---

## 安装参数如何解析

`ask install` 的每个参数都会由同一个解析器转换为规范的来源（克隆 URL、仓库内路径、ref），按以下顺序匹配：

1. **本地目录** —— `./path`、`../path`、`~/path` 或绝对路径；必须包含 `SKILL.md`。
2. **URL** —— `https://github.com/owner/repo[.git]`、`…/tree/<ref>/<path>`、`…/blob/<ref>/<path>/SKILL.md`、`git@github.com:owner/repo.git`、`github.com/owner/repo/path`，或其他 HTTPS Git 主机。
3. **已配置的仓库** —— `<repo-name>/<skill>[@ref]`，例如 `anthropics/pdf`。仓库名称精确匹配（由于名称可能包含 `/`，优先匹配最长的名称）；技能通过本地索引或仓库目录树定位。
4. **GitHub 路径** —— `owner/repo[/path][@ref]`。
5. **单独的技能名** —— `<skill>[@ref]`：必须在本地索引（`ask repo sync`）中恰好匹配一个技能。名称有歧义时会列出候选项。索引中没有的名称依次到已配置的注册表和 SkillHub 查找。只能在 SkillHub 上找到的名称需要确认。

只有当参数与某个已配置仓库的名称或 URL 完全一致时（例如 `ask install anthropics`），才会安装整个仓库，绝不会按前缀匹配。您请求的内容记录在 `ask.yaml` 中；解析出的提交和内容哈希记录在 `ask.lock` 中（见[配置](configuration_zh.md#asklock)）。

---

## 查看与移除来源

```bash
ask repo list               # 所有已配置的来源
ask repo list <name>        # 某个来源中可用的技能
ask repo remove my-team     # 移除来源
```

移除内置默认来源会记录在 `ask.yaml`（`disabled_default_repos`）中，之后保持移除状态。以相同名称重新添加即可再次启用，例如 `ask repo add anthropics/skills/skills --name anthropics`。

---

## 搜索优先级

`ask search` 优先使用本地缓存（快速、可离线），没有结果时再实时查询缓存未覆盖的来源，最多 5 个并行。同一技能存在于多个来源时，每条结果都会标明来源。运行 `ask repo sync` 可刷新缓存；缓存超过三天时会在后台自动刷新。

---

## GitHub API 限流

主题搜索使用 GitHub Search API，目录列举使用 Git Trees API。未认证的请求限额很低。触发限流时，ASK 会报告重置时间并给出解决建议。避免限流的方法：

```bash
export GITHUB_TOKEN=your_token_here   # 或者：gh auth login
ask repo sync                         # 之后从本地缓存搜索和解析
```

API 调用结果（包括“未找到”）会缓存在 `~/.ask/cache/` 中。
