// Package demo 是脚本假后端：不调用任何模型，按消息里的关键词演各种情况。
// 用来演示界面和做界面走查。
package demo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/policy"
)

// Backend 是演示后端。
type Backend struct{ Delay time.Duration }

// New 返回演示后端。
func New() *Backend { return &Backend{Delay: 25 * time.Millisecond} }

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
	return backend.Result{Text: text}, nil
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
		obs.Session("demo-" + env(req.Env, "KKBOTS_TICKET")[:8])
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
	case strings.Contains(req.Prompt, "都有结果了"):
		return d.say(ctx, obs, "汇总一下：\n\n- **开发**：改好了，在等你验收\n- **助理**：资料整理完了\n\n验收通过就算收工。")
	case strings.Contains(req.Prompt, "用户回答"):
		return d.say(ctx, obs, "明白了，就按你说的做。")
	case has("出错"):
		return none, errors.New("模型接口返回 502 Bad Gateway（演示）")
	case has("分工", "一起做"):
		for _, t := range []struct{ who, title string }{{"开发", "实现登录页的表单校验"}, {"助理", "整理校验规则的说明文档"}} {
			obs.Check(policy.Call{Tool: "Bash", Command: `"$KKBOTS_BIN" tool create_task`})
			if err := tool(req, "create_task", map[string]string{"title": t.title, "assignee": t.who}); err != nil {
				return d.say(ctx, obs, "派活失败："+err.Error())
			}
		}
		return d.say(ctx, obs, "拆成两件事派出去了，做完我来汇总。")
	case has("接力"):
		next := map[string]string{"开发": "助理", "助理": "开发"}[name]
		if next == "" {
			next = "开发"
		}
		return d.say(ctx, obs, "收到。@"+next+" 接力")
	case has("问我"):
		if err := tool(req, "ask_user", map[string]any{"question": "登录失败几次后锁定账号？", "options": []string{"3 次", "5 次", "不锁定"}}); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "[静默]")
	case has("记住"):
		if err := tool(req, "remember", map[string]string{"text": strings.TrimSpace(in[strings.Index(in, "记住")+len("记住"):])}); err != nil {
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
		for _, s := range []string{"grep -rn validate src/", "npm test", "cat src/login.ts"} {
			obs.Check(policy.Call{Tool: "Bash", Command: s})
			if err := pause(ctx, 100*d.Delay); err != nil {
				return none, err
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
		path := filepath.Join(req.Workdir, "demo-"+name+".md")
		ok, err := act(policy.Call{Tool: "Write", Path: path})
		if err != nil {
			return none, err
		}
		if ok {
			_ = os.WriteFile(path, []byte("# 演示改动\n"), 0o644)
		}
		if err := pause(ctx, 40*d.Delay); err != nil {
			return none, err
		}
		return d.say(ctx, obs, "改好了。\n\n```ts\nif (!email.includes('@')) return '邮箱格式不对'\n```\n\n改动在 `"+filepath.Base(path)+"`，跑过一遍没问题。")
	}
	return d.say(ctx, obs, "我是"+name+"，收到。\n\n试试这些说法：\n\n1. **分工**做一个功能\n2. 帮我**改**点东西\n3. **问我**一个问题\n4. **删除**旧的构建产物\n5. 让大家**接力**\n6. 来个**慢**活")
}
