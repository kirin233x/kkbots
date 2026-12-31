// Package mention 从消息里找出被点名的成员。代码、引用、链接和文件路径里的 @ 不算。
package mention

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Member 是可以被点名的成员。
type Member struct{ ID, Name string }

// Result 是一条消息里的点名情况。
type Result struct {
	IDs      []string // 按出现顺序，不重复
	Everyone bool
}

var (
	fence  = regexp.MustCompile("(?s)(```|~~~).*?(```|~~~|$)")
	inline = regexp.MustCompile("`[^`\n]*`")
	quote  = regexp.MustCompile(`(?m)^\s*>.*$`)
	link   = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://\S+`)
)

func mask(s string) string {
	blank := func(m string) string { return strings.Repeat(" ", len(m)) }
	for _, re := range []*regexp.Regexp{fence, inline, quote, link} {
		s = re.ReplaceAllStringFunc(s, blank)
	}
	return strings.ReplaceAll(s, "＠", "@ ") // 全角 @
}

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

func isASCIIWord(r rune) bool { return r < utf8.RuneSelf && isWord(r) }

var everyoneWords = []string{"所有人", "全体", "all", "everyone"}

// Parse 找出 text 里点到的成员。名字取最长匹配，名字后面可以直接接中文。
func Parse(text string, members []Member) Result {
	s := mask(text)
	var res Result
	for i := 0; i < len(s); i++ {
		if s[i] != '@' {
			continue
		}
		if i > 0 {
			prev, _ := utf8.DecodeLastRuneInString(s[:i])
			// 邮箱、包名、路径：@ 前面紧挨着字母数字或斜杠。
			if isASCIIWord(prev) || prev == '/' || prev == '.' {
				continue
			}
		}
		rest := strings.TrimPrefix(s[i+1:], " ")
		match := func(name string) bool {
			if len(rest) < len(name) || !strings.EqualFold(rest[:len(name)], name) {
				return false
			}
			last, _ := utf8.DecodeLastRuneInString(name)
			next, _ := utf8.DecodeRuneInString(rest[len(name):])
			after := rest[len(name):]
			// "@Tom/main.go" 是路径。
			if strings.HasPrefix(after, "/") {
				return false
			}
			return !(isASCIIWord(last) && isASCIIWord(next))
		}
		var id string
		best := 0
		for _, m := range members {
			if m.Name != "" && len(m.Name) > best && match(m.Name) {
				id, best = m.ID, len(m.Name)
			}
		}
		if best > 0 {
			if !slices.Contains(res.IDs, id) {
				res.IDs = append(res.IDs, id)
			}
			continue
		}
		if slices.ContainsFunc(everyoneWords, match) {
			res.Everyone = true
		}
	}
	return res
}

// TrimLead 去掉开头的点名，剩下的就是要做的事。
func TrimLead(text string, members []Member) string {
	names := slices.Clone(everyoneWords)
	for _, m := range members {
		names = append(names, m.Name)
	}
	slices.SortFunc(names, func(a, b string) int { return len(b) - len(a) })
	for {
		text = strings.TrimLeft(text, " \t\n，,、：:")
		rest, ok := strings.CutPrefix(text, "@")
		if !ok {
			rest, ok = strings.CutPrefix(text, "＠")
		}
		i := slices.IndexFunc(names, func(n string) bool { return strings.HasPrefix(rest, n) })
		if !ok || i < 0 {
			return text
		}
		text = rest[len(names[i]):]
	}
}
