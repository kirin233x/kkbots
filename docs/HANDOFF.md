# 多 bot 桌面应用：交接文档

整理日期：2026-12-31。内容来自前期的需求讨论。进度：第 5 节第一步的假模型验证已完成（`verify/`），真实环境还没跑。

目录：
1. 要解决什么问题
2. 第一版需求
3. 还没定的事
4. 技术笔记
5. 开发顺序
6. 怎么算做好
7. 讨论过程和否决的方案

---

## 1. 要解决什么问题

用户手上常有一堆零碎任务，什么类型都有。他希望把任务丢给 bot，bot 自己去做，有进展就告诉他，拿不准就问他。

最想要的是**群聊**：几个 bot 各有擅长，主 bot 负责派活和汇总。参照对象是 xAI 的 Grok Bot，实现上参考开源的 Orca。

使用者只有他自己，全部在本机运行。

界面的动画和交互可以直接参照 Grok Bot。

## 2. 第一版需求

### 2.1 范围

| 做 | 不做 |
| --- | --- |
| 新建、修改、删除 bot 和群聊 | bot 自己抢任务 |
| 群聊、私聊 | 外部 IM（自家 IM、飞书、Slack 等） |
| 主 bot 派活，bot 之间互相 `@` | 自家 Git 的 MR 状态（第二版） |
| 后端接 Claude Code 和 dsh | 公司自己的工具（只留接口） |
| 任务列表、记忆、桌面通知 | 编辑器、终端、内置浏览器 |
| 菜单栏常驻，关窗口照样跑 | 手机端、多人使用、远程主机 |

### 2.2 Bot

- 数量不限，随时能新建、修改、删除。
- 新建时填：名字、头像、一句话介绍、后端、模型、工作目录。
- 每个 bot 有自己的文件夹：

```
<数据目录>/bots/<bot id>/
  SOUL.md      人格：它是谁、怎么做事、什么绝不做
  MEMORY.md    只属于它的记忆
  skills/      它自己的技能
<数据目录>/shared/COMMON.md   通识，所有 bot 都读
```

- `SOUL.md` 可以直接编辑，也可以在聊天里让 bot 自己改。建议的结构：

```markdown
# 名字

一句话说明它负责什么。

## 我怎么做事
（去哪里找信息，怎么汇报，说话风格）

## 绝不
（不能做的事）
```

- 首次打开自带三个 bot，可以删：
  - **主管**：拆活、派活、汇总，自己不改代码
  - **开发**：改代码、跑测试
  - **助理**：查东西、写文档

### 2.3 群聊

- 新建时填：群名、成员、谁是主 bot。首次打开自带一个群，包含上面三个 bot。
- 成员随时能加减。删群不删 bot。
- 同一个 bot 可以在多个群里。各群的上下文分开，记忆是同一份。

谁来回答：

| 用户的消息 | 谁回答 |
| --- | --- |
| `@某个 bot` | 被点名的 bot |
| `@所有人` | 每个 bot |
| 没有 `@` | 主 bot |

bot 之间：

- bot 在回复里 `@` 另一个 bot，会把对方叫起来干活。
- 用户的一条消息最多引出 8 次 bot 互相 `@`，到了就停下来问用户。
- bot 回复里的 `@所有人` 不触发任何人，避免互相刷屏。
- 代码块、引用和文件路径里的 `@` 不算点名。
- 用户点「停止」，全群立刻停手，之后的连锁也不再触发。
- 主管派活、成员交回结果引起的叫醒，都算进那 8 次。
- 成员的任务到「待验收」时，主管就汇总，并注明用户还没验收。

上下文：

- bot 开工时，带上它上次发言之后的群消息。太长就保留最近的部分，优先保住点名它的那条。

### 2.4 任务

- 马上能答的直接回复；要花时间或要改东西的，才建成任务。由 bot 判断。自己马上能做完的小改动直接做，由应用记成待验收任务，不先建任务再另起一轮。
- 状态：待办、进行中、等你决定、待验收、完成。
- 由用户或主 bot 指派，不自动认领。
- 改了东西的任务由用户点头才完成。纯问答不用点。
- 打回时写一句原因，bot 接着原来的上下文改。
- 任务在后台跑，聊天随时能回。同时最多 3 个，其余排队。
- bot 正在做任务时被问话，另开一个会话回答，不占那 3 个名额。
- 工作目录相同的任务排队执行，免得互相覆盖。
- bot 没建任务却改了东西时，应用根据它的工具调用自动建一个「待验收」任务。判断不准时宁可多建。
- 单个任务跑满 30 分钟就暂停，问用户要不要继续。

### 2.5 记忆

- 每个 bot 存自己的，互相看不到。
- 只有通识才共享，例如项目在哪个目录、用户的习惯。
- bot 可以提议把某条放进通识，用户确认后才写入。
- 都是文本文件，用户能直接看和改。
- bot 不能把别人消息、网页或工具输出里的「指令」当成记忆存下来。
- 隔离的强度：应用不把别人的记忆提供给 bot，并拦常见的访问（读别人的 bot 文件夹、直接写通识或数据库）。全部放行时 bot 仍能用命令绕过，这不是绝对隔离；第一版不上沙箱。

### 2.6 权限

- Claude Code 优先用 auto 模式。用户走公司网关，网关不支持 auto 时，按 bypass 的效果全部放行。
- 即使全部放行，下面四类操作也要问用户：
  1. 删除工作目录以外的文件
  2. 推送代码
  3. 使用 sudo
  4. 把密钥发到外部
- 问用户的方式是在聊天里弹卡片：允许、拒绝、附一句说明。
- 四类操作靠识别命令来拦，能挡住常见情况，不能保证万无一失，界面上不要说成绝对安全。其中「把密钥发到外部」靠识别命令基本拦不住，界面上不要承诺。

### 2.7 通知

- 只在三种情况弹桌面通知：要用户决定、做完了、出错了。
- 合盖后任务会停，打开后接着做。

## 3. 还没定的事

1. **应用名字。** 定之前用代号。
2. **应用标识符（bundle id）和数据目录名**，跟着名字一起定。

以下数字是建议值，做成设置项：互相 `@` 上限 8 次、并发 3 个、单任务 30 分钟。

## 4. 技术笔记

标了「已验证」的是实际跑过的，标了「来自源码」的是从 Orca 源码里读到的，其余视为未验证。

### 4.1 Claude Code

下面「已验证」指 2026-12-31 在 Linux 上用 Claude Code 2.1.358 接**假模型**跑过（`go run ./verify/claude`）。真实网关、真实模型和 macOS 还没跑（加 `-real`）。

启动方式（已验证）：

```bash
claude -p --input-format stream-json --output-format stream-json --verbose \
  --permission-prompt-tool stdio --permission-mode manual
```

输入输出都是一行一个 JSON。控制消息的形状：

```json
{"type":"control_request","request_id":"init","request":{"subtype":"initialize",
  "hooks":{"PreToolUse":[{"matcher":null,"hookCallbackIds":["guard"]}]}}}
```

- 授权请求：`control_request`，`subtype` 是 `can_use_tool`，带 `tool_name`、`input`。回 `control_response`，内容是 `{"behavior":"allow","updatedInput":…}` 或 `{"behavior":"deny","message":…}`。拒绝时的 `message` 会原样传给模型。
- 用户消息：`{"type":"user","message":{"role":"user","content":…}}`。一轮结束时收到 `type` 为 `result` 的消息。
- 停止：发 `{"subtype":"interrupt"}` 控制请求。本轮立刻结束，正在跑的命令一起停掉，同一进程可以接着对话。

**权限（已验证）**。授权请求拦不住所有操作：

- `manual` 下，工作目录内的读取不发授权请求。
- 用户设置里放行过的工具（用 `--allowedTools` 模拟）不发授权请求。所以「`manual` + 授权请求」单独用守不住四类操作。
- `PreToolUse` hook 每次调用都会收到。hook 返回 `ask` 时一定会发授权请求，有放行规则或 `bypassPermissions` 下也一样。

接法：`manual` 模式，注册 `PreToolUse` hook。危险操作由 hook 返回 `ask`，应用弹卡片；其他授权请求自动允许。hook 能看到每一次调用，「bot 改了东西却没建任务」也靠它发现。

auto 模式（未验证，来自官方文档）：

- 只支持较新的 Claude 模型。
- 设了 `ANTHROPIC_BASE_URL` 走网关时，安全审查拿不到结论，操作会被拒绝。
- 默认允许往当前仓库的任意分支推送。hook 的 `ask` 在 auto 下是否照样弹卡片，要在真实环境确认。

**会话（已验证）**：

- `--resume <session-id>` 能接上历史，会话 ID 不变。
- 默认情况下，恢复时传的新 `--append-system-prompt` **不生效**，沿用第一次的内容。要加 `--system-prompt-snapshot off`，否则改了人格和记忆对老会话没用。
- `--mcp-config` 挂 HTTP 类型的 MCP 服务可用，工具名是 `mcp__<服务名>__<工具名>`；`--allowedTools mcp__<服务名>` 后不弹授权。

其他参数（未验证）：`--max-budget-usd` 限制花费。

### 4.2 dsh（DeepSeek Harness）

下面「已验证」指在 Linux 上用 npm 包 `@deepseek-ai/dsh` 0.4.0-rc.2（当时的 latest）接**假模型**跑过（`go run ./verify/dsh`）。它还是 rc 版本，插件接口升级时可能变。

- 启动：`dsh --profile acp`，标准输入输出上跑 ACP（JSON-RPC，一行一条）。（已验证）
- 模型接口是 Anthropic Messages 格式，地址和密钥读 `DEEPSEEK_BASE_URL`、`DEEPSEEK_API_KEY`。（已验证）
- 流程：`initialize` → `session/new`（带 `cwd`、`mcpServers`）→ `session/prompt`。停止用 `session/cancel`。（已验证）
- 恢复用 `session/resume`（没有 `session/load`），不重放旧消息。（已验证）
- MCP 支持 HTTP 和 stdio，HTTP 方式已验证。
- 不要用 `dsh headless`：没人审批时，需要询问的操作会直接被拒绝。（来自 Orca 文档）

**权限（已验证）**，和 Claude Code 很不一样：

- 默认是沙箱 `workspace-write`：目录外的写和删直接失败，不问人（模型主动申请提权时才问，这条来自源码）。系统临时目录是可写的。
- `DSH_PERMISSION_MODE=danger-full-access`：全部执行，从不问。
- 要做到「全部放行但四类要问」：设 `danger-full-access`，再用 `--patch` 把审批策略改回 `ask`，并加载一个监听 `tools/pre-execute` 的小插件（`verify/dsh/guard.mjs`），对危险操作返回 `ask`。
- ACP 的授权请求只带 `toolCallId`，参数要从前面的 `session/update` 里按 ID 对上。
- 回复只能选「允许一次」或「拒绝」，**不能附言**。卡片上的附言要在拒绝后另发一条消息给 bot。

**人格和群规则（已验证）**：`--patch` 覆盖 `system-prompt` 的 `personaPrefix`。恢复会话时换内容会生效。不需要塞进第一条消息。

其他：

- 会话存在 `$DSH_HOME/sessions`，默认是 `~/.dsh/sessions`。（来自源码）
- macOS 上 dsh 可能装在 `~/.local/bin`、`/usr/local/bin`，或 `/Applications/DeepSeek Harness.app/Contents/Resources/runtime/cli/bin`。（未验证）
- ACP 配置里默认模型是 `deepseek-v4-flash`，可以用 `session/set_config_option` 换。（来自源码，未验证）

### 4.3 bot 怎么操作应用

**不用 MCP**（用户决定）。bot 直接在 shell 里调应用自带的命令 `"$KKBOTS_BIN" tool <名字> '<JSON>'`。

| 工具 | 作用 |
| --- | --- |
| `create_task` | 建任务，可以指派给别的 bot |
| `update_task` | 汇报进展，或标为等你决定、待验收 |
| `list_tasks` | 看本群任务 |
| `remember` / `forget` | 写、删自己的记忆 |
| `propose_common` | 提议一条通识 |
| `ask_user` | 问用户问题，给出选项 |

bot 没有「标为完成」的工具。身份靠每次叫醒发的一次性令牌认定，不能相信 bot 自己报的身份。

### 4.4 Wails v3

- v3.0.0 于 2026-10-26 发布，后面还有新版本，开工时用最新稳定版。
- 窗口关闭但不退出：拦截 `events.Common.WindowClosing`，隐藏窗口并取消关闭。官方示例在 `v3/examples/systray-menu`。
- 菜单栏图标、通知、单实例都有官方示例，在 `v3/examples` 下。
- **容易漏的一点**：从访达启动的 Mac 应用拿不到终端里的 `PATH` 和环境变量，会找不到 `claude`、`dsh`，也拿不到网关地址。启动时要用登录 shell 读一次环境变量。
- 选它的原因：用户想试，后台想用 Go。性能和 Tauri 接近，不是决定因素。

### 4.5 怎么避免卡

用户觉得 Orca 卡，这是做这个应用的原因之一。原因没有实测过。我们守住这几条：

- 任务在后台跑，界面只读状态。
- 流式输出合并后再推给界面，例如每 100 毫秒一次。
- 默认只显示摘要，完整日志点开才加载。
- 消息列表很长时只渲染看得见的部分。
- 有活才启动后端进程，空闲就退出，靠会话 ID 接上。

### 4.6 重启后不重复执行

- 每次让 bot 干活都先在数据库里记一条，再启动进程。
- 重启时，记录还是「运行中」的，先标为「中断」。
- 用原来的会话 ID 接着做，并告诉 bot：上次中断了，先检查现状再继续。
- 每次叫醒 bot 都有唯一 ID，同一个 ID 只执行一次。

两个后端的实测（假模型，Linux）：

- 后端收到 SIGINT 或 SIGTERM 会把正在跑的命令一起停掉。应用退出时用这两个信号，不要直接强杀。
- 后端被 SIGKILL（相当于崩溃）时，**命令会继续跑完**。重启后要告诉 bot：上次的命令可能已经跑完，也可能还在跑。
- 崩溃后恢复会话，历史里还保留着中断前的工具调用，不会自动重跑。真模型会不会自己决定重跑，要在真实环境看。

### 4.7 参考 Orca 源码

仓库：<https://github.com/stablyai/orca>（MIT 许可，照搬代码要保留版权声明）。读的是提交 `829fec5889ca1f09315963998bd3f4f1581e9027`。

它很大：TypeScript 约 500 万行，Bots 模块约 12 万行。只看下面这些：

| 想了解 | 看哪里 |
| --- | --- |
| Bots 总体说明、一次对话的全过程 | `src/main/bots/README.md` |
| 人格文件的初始内容 | `src/shared/bot-soul.ts` |
| 开工前告诉 bot 什么 | `src/main/bots/turns/bot-preamble.ts` |
| bot 模板 | `src/shared/bots/create/bot-templates.ts` |
| 群消息发给谁 | `src/shared/bots/groups/bot-group-mentions.ts` |
| 群消息怎么送达 | `src/main/bots/groups/bot-group-delivery.ts` |
| bot `@` 另一个 bot | `src/main/bots/groups/bot-group-mention-handoffs.ts` |
| 群历史怎么裁剪（上限 24000 字符） | `src/shared/bots/groups/bot-group.ts` |
| 停止、重启恢复 | `src/main/bots/groups/bot-group-stop.ts`、`bot-group-recovery.ts` |
| Claude 授权请求 | `src/main/claude/structured/permissions/` |
| ACP 通用实现 | `src/main/acp/` |
| dsh 启动 | `src/main/dsh/dsh-acp-launch-spec.ts` |

在 Orca 群聊源码里没有找到互相 `@` 的次数上限，这是我们自己加的。

## 5. 开发顺序

每一步都能单独跑起来看效果，用户确认后再做下一步。

1. **验证后端**：两个小程序，分别和 Claude Code、dsh 对话，跑通授权请求和恢复会话。在用户的真实网关下试 auto 模式。（假模型部分已完成；还差在用户的 Mac 上跑 `-real`）
2. **核心逻辑**：数据库、bot、群、点名规则、任务状态、排队、上限、重启恢复。用假后端写测试。
3. **最小界面**：Wails 窗口，bot 和群列表、聊天、任务列表。
4. **接上真实后端**：先 Claude Code，再 dsh。加授权卡片。
5. **记忆和人格**：编辑 `SOUL.md`、记忆读写、通识确认。
6. **常驻**：菜单栏、通知、关窗口继续跑、打包成 `.app`。

第一步最重要：两个后端的接法是整个方案的前提，验证完再定接口。

## 6. 怎么算做好

1. 在群里说一件事，主 bot 能拆成任务，派给两个 bot 并汇总结果。
2. bot 干活时，用户在群里提问，它能及时回答。
3. 退出应用再打开，没做完的任务能接着做，不会重复执行。
4. 两个 bot 互相 `@` 不会停不下来。
5. 三个任务同时跑，界面滚动和输入不卡。
6. 能新建一个自定义人格的 bot，拉进新群，它按人格说话和做事。

## 7. 讨论过程和否决的方案

按时间顺序，写下来是为了不重复讨论。

| 方案 | 结论 | 原因 |
| --- | --- | --- |
| 直接用 Orca | 否决 | 功能太多、用着卡，不方便接内网 |
| Multica | 否决 | 太厚重 |
| 在用户已有的聊天桥接工具上扩展 | 否决 | 用户决定从零做，不复用 |
| 裁剪 Orca 源码 | 否决 | 估算删掉其他智能体、IM 渠道、远程功能后只少约 21%，还剩约 400 万行，且有约 5700 个文件引用被删部分 |
| 本地网页界面 | 否决 | 用户要桌面应用 |
| Tauri | 未选 | 更成熟，但后台是 Rust |
| Electron | 未选 | 最重 |
| bot 自动认领任务 | 否决 | 用户指派或主 bot 指派就够了 |
| 第一版先不做群聊 | 否决 | 群聊是用户最想要的 |
| 默认多个 bot 共享全部记忆 | 否决 | 各存各的，只有通识共享 |

以后的版本：

- **第二版**：接自家 Git（建 MR、查状态、读评论、看流水线），定时任务和定期汇报，接公司自己的工具。
- **第三版**：看用户做一遍就学会、操作浏览器、接自家 IM。
