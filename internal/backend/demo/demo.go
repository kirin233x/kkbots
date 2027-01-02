// Package demo 是脚本假后端：不调用任何模型，按消息里的关键词演各种情况。
// 用来演示界面和做界面走查。
package demo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/policy"
)

// Backend 是演示后端。
type Backend struct {
	Delay time.Duration
	info  backend.Info
}

// New 返回演示后端。
func New(name string, order int) *Backend {
	return &Backend{Delay: 25 * time.Millisecond, info: backend.Info{Name: name, Order: order}}
}

// Info 实现 backend.Backend。
func (d *Backend) Info() backend.Info { return d.info }

// Locate 实现 backend.Backend。
func (*Backend) Locate(string) (string, error) { return "demo", nil }

// Catalog 给一份编出来的目录，看界面用。
func (d *Backend) Catalog(ctx context.Context, _ backend.Request) (backend.Catalog, error) {
	if err := pause(ctx, 20*d.Delay); err != nil {
		return backend.Catalog{}, err
	}
	all := []string{"low", "medium", "high", "xhigh", "max"}
	return backend.Catalog{Models: []backend.Model{
		{Name: "默认", Note: "跟随 " + d.info.Name + " 自己的设置", Efforts: all},
		{ID: "big", Name: "演示 大", Note: "最聪明，适合难题", Efforts: all, Effort: "medium"},
		{ID: "mid", Name: "演示 中", Note: "日常干活", Efforts: all[:4], Effort: "medium"},
		{ID: "small", Name: "演示 小", Note: "最快，适合简单问答"},
		{ID: "old", Name: "演示 旧版", Note: "上一代", Efforts: all[:3], Effort: "low", More: true},
	}}, nil
}

var nameRe = regexp.MustCompile(`你是「([^」]+)」`)

func env(list []string, key string) string {
	for _, e := range list {
		if v, ok := strings.CutPrefix(e, key+"="); ok {
			return v
		}
	}
	return ""
}

func tool(req backend.Request, name string, args any) error {
	b, _ := json.Marshal(args)
	r, err := http.NewRequest(http.MethodPost, env(req.Env, "KKBOTS_URL")+"/tool/"+name, bytes.NewReader(b))
	if err != nil {
		return err
	}
	r.Header.Set("authorization", "Bearer "+env(req.Env, "KKBOTS_TICKET"))
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return err
	}
	if !out.OK {
		return errors.New(out.Error)
	}
	return nil
}

func (d *Backend) say(ctx context.Context, obs backend.Observer, text string) (backend.Result, error) {
	r := []rune(text)
	for i := 0; i < len(r); i += 3 {
		select {
		case <-ctx.Done():
			return backend.Result{}, ctx.Err()
		case <-time.After(d.Delay):
		}
		obs.Delta(string(r[i:min(i+3, len(r))]))
	}
	return backend.Result{Text: text, Tokens: backend.Tokens{In: 18200, Cached: 15100, Out: int64(len(r))}}, nil
}

// hi 用户在等的时候先回一句，再动手。
func (d *Backend) hi(ctx context.Context, req backend.Request, obs backend.Observer, text string) error {
	if !strings.Contains(req.Prompt, "等你回应") {
		return nil
	}
	if _, err := d.say(ctx, obs, text); err != nil {
		return err
	}
	obs.Reset()
	return nil
}

func pause(ctx context.Context, t time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(t):
		return nil
	}
}

// Run 实现 backend.Backend。
func (d *Backend) Run(ctx context.Context, req backend.Request, obs backend.Observer) (backend.Result, error) {
	var none backend.Result
	if req.SessionID == "" {
		obs.Session("demo-" + strconv.FormatInt(time.Now().UnixNano(), 36))
	}
	name := "bot"
	if m := nameRe.FindStringSubmatch(req.SystemPrompt); m != nil {
		name = m[1]
	}
	in := req.Trigger
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(in, w) {
				return true
			}
		}
		return false
	}
	act := func(c policy.Call) (bool, error) {
		v := obs.Check(c)
		if v.Action == policy.Deny && strings.Contains(v.Reason, "等你回应") { // 忘了先开口
			if _, err := d.say(ctx, obs, "好，我来处理。"); err != nil {
				return false, err
			}
			obs.Reset()
			v = obs.Check(c)
		}
		switch v.Action {
		case policy.Allow:
			return true, nil
		case policy.Deny:
			return false, nil
		}
		ok, _ := obs.Confirm(ctx, c, v)
		return ok, ctx.Err()
	}

	if err := pause(ctx, 12*d.Delay); err != nil {
		return none, err
	}
	switch {
	case strings.Contains(req.Prompt, "你手上的活"):
		_, asked, _ := strings.Cut(req.Prompt, "还没人回")
		if err := pause(ctx, 12*d.Delay); err != nil {
			return none, err
		}
		switch {
		case strings.Contains(asked, "别做了"):
			return d.say(ctx, obs, "[停]\n好，停下了。做到一半的先放着。")
		case strings.ContainsAny(asked, "？?") || strings.Contains(asked, "哪了"):
			return d.say(ctx, obs, "[答]\n代码翻完了，现在在跑测试，跑完就收尾。")
		}
		return d.say(ctx, obs, "[转]\n行，这条我加进去，和手上的一起做。")
	case strings.Contains(req.SystemPrompt, "用户放手了"):
		write := func(file, text string) error {
			if ok, err := act(policy.Call{Tool: "Write", Path: filepath.Join(req.Workdir, file)}); err != nil || !ok {
				return err
			}
			return os.WriteFile(filepath.Join(req.Workdir, file), []byte(text), 0o644)
		}
		if !strings.Contains(req.Prompt, "对照用户的原话") {
			if err := d.hi(ctx, req, obs, "好，你去睡，我从第一件开始，做完一件接一件。"); err != nil {
				return none, err
			}
			_ = tool(req, "ask_user", map[string]any{"question": "锁定时间用 15 分钟还是 30 分钟？"})
			_, _ = act(policy.Call{Tool: "Bash", Command: "git push origin main"})
			if err := errors.Join(pause(ctx, 30*d.Delay), write("登录限制.md", "连续输错 5 次锁定 15 分钟\n")); err != nil {
				return none, err
			}
			return d.say(ctx, obs, "第一件做完了，接着做第二件。")
		}
		if _, err := os.Stat(filepath.Join(req.Workdir, "用法.md")); err != nil {
			if err := errors.Join(pause(ctx, 30*d.Delay), write("用法.md", "# 用法\n\n先登录，再操作。\n")); err != nil {
				return none, err
			}
			return d.say(ctx, obs, "第二件也好了。")
		}
		if err := tool(req, "all_done", map[string]string{"text": "**两件都做完了，测试全过。**\n\n- 登录失败 5 次会锁定 15 分钟\n- 补了一页用法说明\n\n没做的：没有推送，你没说过可以推。"}); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "[静默]")
	case req.Trigger == "看一圈":
		time.Sleep(600 * time.Millisecond)
		if strings.Contains(req.Prompt, "- 改登录：限制失败次数") {
			return d.say(ctx, obs, "<ideas>[]</ideas>")
		}
		return d.say(ctx, obs, `<ideas>[{"title":"改登录：限制失败次数","why":"昨天聊到 5 次就锁定，代码里还没有。","task":"连续输错 5 次锁定 15 分钟，提示还剩几次。"},{"title":"清掉没人用的旧接口","why":"v1 登录接口已经没有调用方了。","task":"删掉 v1 登录接口和它的测试。"}]</ideas>`)
	case req.Trigger == "整理记忆":
		// 去掉重复的，再补一条。
		_, now, _ := strings.Cut(req.Prompt, "# 现在的 MEMORY.md\n\n")
		now, _, _ = strings.Cut(now, "\n\n# 新的对话")
		var keep []string
		for _, l := range strings.Split(now, "\n") {
			if strings.HasPrefix(l, "- ") && !slices.Contains(keep, l) {
				keep = append(keep, l)
			}
		}
		return d.say(ctx, obs, "<memory>\n"+strings.Join(append(keep, "- 用户习惯先看结论，再看细节"), "\n")+"\n</memory>")
	case strings.Contains(req.Prompt, "都有结果了"):
		return d.say(ctx, obs, "汇总一下：\n\n- **开发**：改好了，在等你验收\n- **助理**：资料整理完了\n\n验收通过就算收工。")
	case strings.Contains(req.Prompt, "用户请求跟进已有工作。应用已安排回报"):
		return d.say(ctx, obs, "好，我会跟进这件事，有结果就告诉你。")
	case strings.Contains(req.Prompt, "简短汇报进展"):
		return d.say(ctx, obs, "跟进到了：那边已经有结果，你看一下。")
	case strings.Contains(req.Prompt, "用户回答"):
		return d.say(ctx, obs, "明白了，就按你说的做。")
	case has("出错"):
		return none, errors.New("模型接口返回 502 Bad Gateway（演示）")
	case has("排版"):
		return d.say(ctx, obs, sample)
	case has("分工", "一起做"):
		if err := d.hi(ctx, req, obs, "好，这事能拆开，我分给两个人一起做。"); err != nil {
			return none, err
		}
		for _, t := range []struct{ who, title string }{{"开发", "实现登录页的表单校验"}, {"助理", "整理校验规则的说明文档"}} {
			obs.Check(policy.Call{Tool: "Bash", Command: `"$KKBOTS_BIN" tool create_task`})
			if err := tool(req, "create_task", map[string]string{"title": t.title, "assignee": t.who}); err != nil {
				return d.say(ctx, obs, "派活失败："+err.Error())
			}
		}
		return d.say(ctx, obs, "拆成两件事派出去了，做完我来汇总。")
	case has("转派"):
		// 主管派给开发，开发把慢的那部分再派给助理。
		next := map[string][2]string{"主管": {"开发", "转派：对接新接口"}, "开发": {"助理", "慢慢核对接口字段"}}[name]
		if next[0] == "" {
			return d.say(ctx, obs, "收到。")
		}
		if err := tool(req, "create_task", map[string]string{"title": next[1], "assignee": next[0]}); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "这部分交给"+next[0]+"。")
	case has("接力"):
		next := map[string]string{"开发": "助理", "助理": "开发"}[name]
		if next == "" {
			next = "开发"
		}
		return d.say(ctx, obs, "收到。@"+next+" 接力")
	case has("画"):
		path := filepath.Join(req.Workdir, "草图.png")
		if ok, err := act(policy.Call{Tool: "Write", Path: path}); err != nil || !ok {
			return none, err
		}
		if err := os.WriteFile(path, sketch(), 0o644); err != nil {
			return none, err
		}
		if err := tool(req, "share_file", map[string]string{"path": path, "text": "画好了，你看看。"}); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "[静默]")
	case has("附件", "看图"):
		return d.say(ctx, obs, fmt.Sprintf("收到 %d 个附件，其中 %d 张图。", strings.Count(req.Prompt, "附件「"), len(req.Images)))
	case has("技能"):
		if req.Dirs == nil {
			return d.say(ctx, obs, "这里存不了技能。")
		}
		dir := filepath.Join(req.Dirs[0], "skills", "检查表单")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return none, err
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\ndescription: 改了表单、要确认校验规则时用\n---\n\n1. 每个输入框试空值、太长、格式不对\n2. 看错误提示是不是在输入框下面\n"), 0o600); err != nil {
			return none, err
		}
		if err := tool(req, "propose_skill", map[string]string{"name": "检查表单"}); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "存好了，也可以给大家用。")
	case has("报告"):
		if err := d.hi(ctx, req, obs, "好，我把数据整理成一页网页，再附一张表。"); err != nil {
			return none, err
		}
		for file, text := range map[string]string{"报告/index.html": page, "报告/style.css": css, "报告/数据.csv": "月份,新增用户,留存\n10 月,1280,41%\n11 月,1730,44%\n\"12 月, 含元旦\",2210,47%\n"} {
			at := filepath.Join(req.Workdir, filepath.FromSlash(file))
			if ok, err := act(policy.Call{Tool: "Write", Path: at}); err != nil || !ok {
				return none, err
			}
			_ = os.MkdirAll(filepath.Dir(at), 0o755)
			if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
				return none, err
			}
		}
		if err := tool(req, "share_file", map[string]string{"path": "报告/数据.csv", "text": "原始数据在这里。"}); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "报告做好了，点下面的 index.html 直接看。")
	case has("撤掉"):
		if err := tool(req, "undo_task", map[string]any{"num": 1}); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "好，退回去了。")
	case has("招人", "新建一个"):
		if err := tool(req, "propose_bot", map[string]string{"name": "翻译", "intro": "中英互译", "soul": "# 翻译\n\n只翻译，不发挥。\n\n## 绝不\n\n- 不改原意。"}); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "这类活以后还会有，建一个专门的成员更合适。")
	case has("每天", "定时"):
		if err := tool(req, "propose_routine", map[string]string{"title": "整理昨天的变化", "detail": "看看工作目录昨天改了什么，写成三句话。", "time": "09:00", "days": "工作日", "assignee": "助理"}); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "可以，点一下就定好了。")
	case has("问我"):
		if err := tool(req, "ask_user", map[string]any{"question": "登录失败几次后锁定账号？", "options": []string{"3 次", "5 次", "不锁定"}}); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "[静默]")
	case has("记住"):
		if err := tool(req, "remember", map[string]string{"text": strings.TrimLeft(in[strings.Index(in, "记住")+len("记住"):], " ：:，")}); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "记下了。")
	case has("通识"):
		if err := tool(req, "propose_common", map[string]string{"text": "用户喜欢先看结论，回答要短"}); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "我提议了一条通识，等你确认。")
	case has("删除", "推送"):
		c := policy.Call{Tool: "Bash", Command: "rm -rf ~/Downloads/old-build"}
		if has("推送") {
			c.Command = "git push origin main"
		}
		ok, err := act(c)
		if err != nil {
			return none, err
		}
		if !ok {
			return d.say(ctx, obs, "好的，没有执行。")
		}
		return d.say(ctx, obs, "已经执行：`"+c.Command+"`（演示，没有真的跑）")
	case has("慢"):
		if err := d.hi(ctx, req, obs, "好，我先翻一下校验那块代码，再跑一遍测试。"); err != nil {
			return none, err
		}
		for _, s := range []string{"grep -rn validate src/", "npm test", "cat src/login.ts"} {
			obs.Check(policy.Call{Tool: "Bash", Command: s})
			if err := pause(ctx, 100*d.Delay); err != nil {
				return none, err
			}
			// 做的过程中用户补充的话，在两步之间看到，先回一句。
			for n := len(req.Followups); n > 0; n-- {
				f := <-req.Followups
				f.Accept()
				_, text, _ := strings.Cut(f.Text, "：")
				if strings.Contains(f.Text, "不用再回应") {
					_, text, _ = strings.Cut(f.Text, "不重做）：")
				}
				if _, err := d.say(ctx, obs, "「"+strings.TrimSpace(text)+"」也处理好了。"); err != nil {
					return none, err
				}
				obs.Reset()
			}
		}
		return d.say(ctx, obs, "这件慢活做完了。")
	case has("整理", "文档"):
		obs.Check(policy.Call{Tool: "Read", Path: filepath.Join(req.Workdir, "README.md")})
		if err := pause(ctx, 40*d.Delay); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "整理好了：\n\n| 字段 | 规则 |\n| --- | --- |\n| 邮箱 | 必须带 @ |\n| 密码 | 至少 8 位 |")
	case has("改", "实现", "写"):
		if err := d.hi(ctx, req, obs, "行，我直接改，改完给你看差异。"); err != nil {
			return none, err
		}
		path := filepath.Join(req.Workdir, "demo-"+name+".md")
		ok, err := act(policy.Call{Tool: "Write", Path: path})
		if err != nil {
			return none, err
		}
		if ok {
			_ = os.WriteFile(path, []byte("# 登录页表单校验\n\n- 邮箱要带 @\n- 密码至少 8 位\n- 错误显示在输入框下面\n"), 0o644)
			// 有 README 就顺手改一行，看得到修改的差异。
			readme := filepath.Join(req.Workdir, "README.md")
			if b, err := os.ReadFile(readme); err == nil && obs.Check(policy.Call{Tool: "Write", Path: readme}).Action == policy.Allow {
				lines := strings.Split(string(b), "\n")
				lines[len(lines)/2] += "（" + name + "改过）"
				_ = os.WriteFile(readme, []byte(strings.Join(lines, "\n")), 0o644)
			}
		}
		if err := pause(ctx, 40*d.Delay); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "改好了。\n\n```ts\nif (!email.includes('@')) return '邮箱格式不对'\n```\n\n改动在 `"+filepath.Base(path)+"`，跑过一遍没问题。")
	}
	return d.say(ctx, obs, "我是"+name+"，收到。\n\n试试这些说法：\n\n1. **分工**做一个功能\n2. 帮我**改**点东西\n3. **问我**一个问题\n4. **删除**旧的构建产物\n5. 让大家**接力**\n6. 来个**慢**活")
}

// page 是一页带脚本的报告。末尾那段想连应用的接口，用来确认预览关得住它。
const page = `<!DOCTYPE html><html lang="zh"><head><meta charset="utf-8"><title>四季度报告</title><link rel="stylesheet" href="style.css"></head><body>
<h1>四季度新增用户</h1><p>三个月连续上涨，12 月最高。</p><div class="bars" id="bars"></div><p id="probe"></p>
<script>
for (const [m, n] of [["10 月", 1280], ["11 月", 1730], ["12 月", 2210]]) bars.insertAdjacentHTML("beforeend", '<div><i style="height:' + n / 12 + 'px"></i><b>' + n + '</b><span>' + m + '</span></div>')
fetch("/api/state", { method: "POST", headers: { "content-type": "application/json" }, body: "{}" }).then(() => { probe.textContent = "连上了" }, () => { probe.textContent = "连不上应用" })
</script></body></html>`

const css = `body{font:16px/1.7 system-ui,sans-serif;margin:48px auto;max-width:640px;color:#1b2030}h1{font-weight:600}.bars{display:flex;gap:40px;align-items:flex-end;height:230px;margin-top:32px}.bars div{text-align:center}.bars i{display:block;width:72px;background:#4466ee;border-radius:8px 8px 0 0}.bars b{display:block}#probe{color:#98a0b0;font-size:13px}`

// sketch 画一张渐变图。
func sketch() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 480, 270))
	for y := range 270 {
		for x := range 480 {
			img.Set(x, y, color.RGBA{uint8(70 + x/4), uint8(110 + y/3), 235, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// sample 把各种 Markdown 写法放在一起，看排版用。
const sample = "## 登录校验改好了\n\n把校验挪到**提交之前**，错误直接显示在输入框下面。规则参考 [OWASP 备忘单](https://cheatsheetseries.owasp.org)，入口在 `src/login.ts`。\n\n" +
	"### 改了什么\n\n1. 邮箱格式不对时不再发请求\n2. 密码规则抽成一个函数\n   - 至少 8 位\n   - 数字和字母都要有\n3. 补了 6 条测试，全部通过\n\n" +
	"```ts\n// 返回错误说明，没问题返回 null\nexport function checkPassword(value: string): string | null {\n  if (value.length < 8) return '至少 8 位'\n  return /\\d/.test(value) ? null : '要有数字'\n}\n```\n\n" +
	"| 场景 | 以前 | 现在 |\n| --- | --- | --- |\n| 邮箱少了 `@` | 请求后报错 | 立即提示 |\n| 密码 6 位 | 能提交 | 拦下 |\n\n" +
	"> 旧账号的短密码不受影响，下次改密码时才会检查。\n\n### 还差什么\n\n- [x] 表单校验\n- [x] 单元测试\n- [ ] 后端同样的规则\n\n" +
	"```diff\n- const ok = email.includes('@')\n+ const ok = emailRe.test(email)\n```\n\n---\n\n要不要我接着让 @助理 更新文档？"
