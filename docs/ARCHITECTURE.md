# 架构

## 包

```
main.go              入口：默认开应用；`kkbots tool …` 给 bot 用；`kkbots serve` 只开网页版
internal/model       数据类型
internal/store       SQLite（modernc.org/sqlite，不依赖 cgo）
internal/mention     点名规则
internal/policy      工具调用分类：放行 / 要问 / 拒绝，以及是否改了东西
internal/core        引擎：路由、排队、上限、任务状态、记忆、重启恢复。不依赖 Wails
internal/backend     后端接口；claude、dsh、demo（脚本假后端，测试和演示用）
internal/web         界面接口（HTTP + 事件流）和静态页面；bot 命令行工具的接口也在这里
internal/desktop     Wails 窗口、菜单栏、通知
internal/shellenv    从登录 shell 读环境变量
frontend/            界面（Preact + htm，免构建）
```

## bot 怎么操作应用（不用 MCP）

bot 在 shell 里运行 `"$KKBOTS_BIN" tool <名字> '<JSON>'`。应用每次叫醒 bot 时发一个一次性令牌（环境变量
`KKBOTS_TICKET`），接口靠令牌认出是哪个 bot、哪个会话，不看参数里自报的身份。本轮结束令牌作废。
界面接口和它分开，bot 拿不到界面的凭据，所以不能给自己的任务点「完成」。

## 一次叫醒

1. 用户消息或 bot 的点名、派活，先在数据库记一条「叫醒」（run），状态为排队。
2. 调度器按并发上限、同一会话串行、同一工作目录的任务串行，挑能开工的。
3. 后端启动一个进程，用会话 ID 接上；干完进程退出。
4. 回复、任务状态、下一批叫醒在同一个事务里写入。

## 权限

后端把每一次工具调用交给 `policy`。要问的弹卡片；访问别人的记忆、直接改通识或数据库的拒绝；其余放行。
