# 后端验证程序

两个一次性的小程序，用来确认 Claude Code 和 dsh 的接法。结论写在 `docs/HANDOFF.md` 第 4 节。

需要 Go 1.23 以上，在项目根目录运行。

## 假模型（不花钱、不要密钥）

不碰你的登录和设置。

```bash
go run ./verify/claude
```

```bash
go run ./verify/dsh
```

`dsh` 不在 `PATH` 里时用 `-dsh` 指定路径。安装：`npm install -g @deepseek-ai/dsh`。

## 真实环境（`-real`）

用你自己的 Claude Code、dsh 配置和模型，会消耗额度。

```bash
go run ./verify/claude -real
```

```bash
go run ./verify/dsh -real
```

- 删除、推送只针对程序自己建的测试目录和本地裸仓库（默认在用户缓存目录下的 `kkbots-verify-*`）。`sudo` 只执行 `sudo -n true`。
- Claude Code 这边，hook 会拒绝指定调用以外的任何操作。
- dsh 有两组是全部放行地跑，没有这层保护：真模型如果自作主张执行别的命令，不会被拦。
- 原始收发日志里密钥已打码，但仍含你的环境信息（账号邮箱、路径、设置、模型名）。贴给别人前看一眼。

`-only <项目名>` 只跑一项，`-h` 看全部参数。
