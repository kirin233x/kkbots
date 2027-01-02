# 架构

## 包

```
main.go              入口：默认开应用；`kkbots tool …` 给 bot 用；`kkbots serve` 只开网页版
desktop_gui.go       Wails 窗口、菜单栏、通知（darwin、windows，Linux 要加 -tags gui）
internal/model       数据类型
internal/store       SQLite（modernc.org/sqlite，不依赖 cgo）
internal/mention     点名规则
internal/policy      工具调用分类：放行 / 要问 / 拒绝，以及是否改了东西
internal/core        引擎：路由、排队、上限、任务状态、记忆、重启恢复。不依赖 Wails
internal/core        另外：copies.go 副本和验收，files.go 附件，routines.go 定时，skills.go 技能，upkeep.go 整理记忆，
                     topics.go 话题和文件夹，packs.go 模板和导入导出，looks.go 主动看一圈，accounts.go 额度、用量和账号，
                     saying.go bot 说的话怎么进聊天、先开口再动手，aside.go 忙的时候抽空回话，trust.go 放手，allow.go 总是允许，works.go 成果，search.go 搜索
internal/change      留底、副本、差异、合并和退回（用 git 命令）
internal/backend     后端接口；claude、codex、antigravity、dsh、demo（脚本假后端，测试和演示用）；acp（ACP 收发）和 gate（授权口）是几个后端共用的
internal/web         界面接口（HTTP + 事件流）和静态页面；bot 命令行工具的接口也在这里；view.go 把 bot 做的网页关在沙箱里给用户看
internal/link、remote、phone  手机应用：两头共用的、电脑这头、手机这头。见 MOBILE.md
mobile               iPhone 应用（原生界面）、安卓的薄壳、gomobile 入口
internal/app         把引擎、后端、接口装起来，两种入口共用
internal/awake        有活在做时不让电脑自动睡眠
internal/voice       启动语音助手、转发它听到的字；助手本身是 mac/listen.swift
internal/lock        同一个数据目录只让一个进程干活
internal/fakellm     假的模型接口，端到端测试用
e2e/                 真的应用和后端程序接假模型的端到端测试
internal/shellenv    从登录 shell 读环境变量
frontend/            界面（Preact + htm，免构建）
  js/motion.js       动效底座：弹簧曲线、进出场、滑动高亮、高度过渡
  js/shape.js        bot 的样子：形状、眼睛、各种状态的动作
  js/brain.js        选后端、模型、思考强度
  js/highlight.js    代码高亮（自己写的小分词器）
  js/create.js       新建 bot 的全屏页
```

## bot 怎么操作应用（不用 MCP）

bot 在 shell 里运行 `"$KKBOTS_BIN" tool <名字> '<JSON>'`。应用每次叫醒 bot 时发一个一次性令牌（环境变量
`KKBOTS_TICKET`；名字里不能带 TOKEN、KEY，dsh 会把这类变量从子进程里去掉），接口靠令牌认出是哪个 bot、哪个会话，不看参数里自报的身份。本轮结束令牌作废。
界面接口和它分开，bot 拿不到界面的凭据，所以不能给自己的任务点「完成」。

## 加一个后端

实现 `backend.Backend` 的四个方法，在 `internal/app` 里登记：

- `Info`：显示名和先后。
- `Locate`：找可执行文件。
- `Catalog`：报出能选的模型和每个模型支持的思考强度，不能调用模型。界面照着显示，核心和界面里都不写死型号。
- `Info` 里的 `Curt`：拒绝工具时带不了原因的后端要设上，应用就不用「拦一次」的办法提醒它先开口。
- `Run`：跑一轮。每次工具调用都要经过 `Observer.Check`，做不到就不能接。`ReadOnly` 为真时，有只读沙箱就打开。

还有两个可选的：`backend.Metered`（查额度）和 `backend.Accounts`（存几份登录）。实现了，设置里就会出现。

## 一次叫醒

1. 用户消息或 bot 的点名、派活，先在数据库记一条「叫醒」（run），状态为排队。
2. 调度器按并发上限、同一会话串行、同一工作目录的任务串行，挑能开工的。
3. 后端启动一个进程，用会话 ID 接上；干完进程退出。
4. 回复、任务状态、下一批叫醒在同一个事务里写入。

## 权限

后端把每一次工具调用交给 `policy`。要问的弹卡片；访问别人的记忆、直接改通识或数据库的拒绝；其余放行。

## 测试

| 层 | 命令 | 用什么 |
| --- | --- | --- |
| 引擎、点名、权限判断 | `go test ./...` | 脚本假后端 |
| 端到端 | `KKBOTS_E2E=claude go test ./e2e/`（或 `codex`、`antigravity`、`dsh`） | 真的应用和后端程序，假模型 |
| 界面走查 | `node e2e/ui/walk.js`（要装 playwright） | 演示模式，点一遍常见操作，页面报错也算失败 |
| 手机走查 | `node e2e/phone/run.js web`（或 `android`、`ios`，要先开模拟器） | 演示模式的电脑，手机去绑定和使用它 |
| 界面演示 | `KKBOTS_DEMO=1 go run . serve` | 脚本假后端，按关键词演各种情况 |

CI（`.github/workflows/ci.yml`）在 Linux 上跑测试和端到端，在 macOS 上编出 `.app`、启动一次并截图，在两种手机的模拟器里走一遍。
