# kkbots

本机的多 bot 群聊应用。在群里说一句话，几个 bot 分工做完，改过东西的事等你点头才算完成。

每个 bot 有自己的人格（`SOUL.md`）、记忆（`MEMORY.md`）和技能目录。后端用你装好的 Claude Code、Codex 或 Google Antigravity（DeepSeek Harness 也能用），应用本身不保存任何密钥。

能做的事：

- 看得见改了什么：代码任务在独立副本里做，你看过差异、点通过才合进来，不要就退回
- 定时做：每天、工作日、每隔几小时，说一句就能定
- 发图片和文件给 bot，bot 也能把做好的发回来
- 把做法存成技能，给一个 bot 用或者大家共用
- 每晚自己整理记忆，能看改了什么，能撤销

## 安装（macOS）

需要先装好并登录 `claude`、`codex` 或 `agy`（Antigravity CLI），有一个就行。终端里能用，应用里就能用：应用启动时会从登录 shell 读环境变量（`PATH`、网关地址等）。

从源码打包（需要 Go 和 Xcode 命令行工具）：

```bash
scripts/build-mac.sh
```

```bash
cp -R build/out/kkbots.app /Applications/
```

也可以从 GitHub Actions 的运行记录里下载打好的 `kkbots-mac-arm64`（Apple 芯片用；下载的 zip 里还有一层 zip，解两次）。下载的包没有经过苹果公证，打开前要去掉隔离标记：

```bash
xattr -dr com.apple.quarantine /Applications/kkbots.app
```

不想装应用，也可以用浏览器访问（只监听本机，启动时打印带令牌的地址）：

```bash
go run . serve
```

## 怎么用

首次打开自带三个成员（主管、开发、助理）和一个「工作群」，工作目录是 `~/kkbots-workspace`。要让它们干你的项目，点成员，在「编辑」里改工作目录。

- **点名**：`@名字` 谁回答；`@所有人` 每个都回答；不点名由主 bot 回答。输入 `@` 有补全。
- **任务**：大一点的事会拆成任务在后台做，聊天随时能回。改过东西的任务停在「待验收」，你通过或打回（打回会带着原因接着改）。
- **卡片**：要授权、要你拿主意、互相点名到上限、超时、出错，都会弹卡片，侧栏顶上的「等你处理」里能集中看（没有事时不显示）。
- **授权**：删工作目录以外的文件、推送代码、用 sudo、把密钥发出去，一定会问你。
- **记忆**：对 bot 说「记住……」。通识（所有 bot 共享）只有你确认后才写入。
- **模型和思考强度**：每个 bot 单独设。点私聊标题旁边的后端名字，或在详情里点「资料」。
- **停止**：有人在忙时，发送按钮会变成停止，或 `⌘.`。
- **快捷键**：`⌘K` 查找会话，`⌘1`–`⌘9` 切换，`⌘,` 设置，`⌘\` 收起侧栏。

关掉窗口（`⌘W` 或红色按钮）后应用留在菜单栏继续干活。退出应用时正在做的事会停下，下次打开接着做。合盖后电脑睡眠，任务也会停。

数据在 `~/Library/Application Support/kkbots`。删掉的 bot 文件夹挪到里面的 `trash`。

隔离是尽力而为：bot 读别人记忆的常见办法会被拦下，但它们以你的身份在本机运行，不是沙箱。

## 开发

```bash
go test ./...
```

```bash
KKBOTS_E2E=claude go test ./e2e/
```

用脚本假后端看界面（不调用任何模型；发「排版」看 Markdown 样例）：

```bash
KKBOTS_DEMO=1 KKBOTS_DATA=/tmp/kkbots-demo go run . serve
```

需求见 [docs/HANDOFF.md](docs/HANDOFF.md)，结构见 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)。
