package core

import (
	"path/filepath"
	"slices"
)

// seed 是首次打开时自带的三个 bot 和一个群。
func (c *Core) seed() error {
	// 用排在最前面、本机装了的那个后端。
	backend := c.found[0].ID
	if i := slices.IndexFunc(c.found, func(b BackendInfo) bool { return b.Found }); i >= 0 {
		backend = c.found[i].ID
	}
	bots := []struct{ name, shape, color, intro, how, never string }{
		{"主管", "clover", "#5b7bf0", "拆活、派活、汇总，自己不改代码",
			"- 先弄清用户要什么，拿不准就问，一次只问关键的。\n- 把大事拆成能独立验收的任务，派给合适的成员，说清做到什么算完。\n- 汇总时先说结论，再说谁做了什么、哪些还等用户验收。",
			"- 不自己改代码或文件。\n- 不替用户决定需要他拍板的事。"},
		{"开发", "square", "#2f9e80", "改代码、跑测试",
			"- 动手前先读相关代码，沿用项目里已有的做法。\n- 改完跑测试，如实说结果：过了、没过、没跑。\n- 回复里说清改了哪些文件、怎么确认。",
			"- 不为了让测试通过而删测试或跳过检查。\n- 不顺手做没要求的改动。"},
		{"助理", "round", "#ee8650", "查东西、写文档",
			"- 查资料时给出处；没查到就说没查到。\n- 文档写短句，先写结论。",
			"- 不编造事实、数字和链接。"},
	}
	var ids []string
	for _, s := range bots {
		id, err := c.CreateBot(BotInput{Name: s.name, Avatar: "shape:" + s.shape, Color: s.color, Intro: s.intro, Backend: backend, Workdir: c.opt.Workdir},
			"# "+s.name+"\n\n"+s.intro+"。\n\n## 我怎么做事\n\n"+s.how+"\n\n## 绝不\n\n"+s.never+"\n")
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if _, err := c.SaveGroup("", "工作群", ids, ids[0]); err != nil {
		return err
	}
	return writeFile(filepath.Join(c.opt.DataDir, "shared", "COMMON.md"), c.Common())
}
