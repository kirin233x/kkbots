package mention

import (
	"slices"
	"testing"
)

func TestParse(t *testing.T) {
	ms := []Member{{"lead", "主管"}, {"dev", "开发"}, {"dev2", "开发二号"}, {"tom", "Tom"}}
	cases := []struct {
		text     string
		ids      []string
		everyone bool
	}{
		{"@开发 看下", []string{"dev"}, false},
		{"@开发看下这个", []string{"dev"}, false},
		{"@开发二号 看下", []string{"dev2"}, false},
		{"请 @主管、@开发 一起", []string{"lead", "dev"}, false},
		{"@所有人 开会", nil, true},
		{"@all go", nil, true},
		{"`@开发` 和\n```\n@主管\n```", nil, false},
		{"> @开发 说过\n好的", nil, false},
		{"mail a@Tom.com src/@Tom/x @Tom/y https://x.com/@Tom", nil, false},
		{"@tom, hi", []string{"tom"}, false},
		{"@Tomato", nil, false},
		{"＠开发 全角", []string{"dev"}, false},
		{"@开发 @开发", []string{"dev"}, false},
		{"没有点名", nil, false},
	}
	for _, c := range cases {
		got := Parse(c.text, ms)
		if !slices.Equal(got.IDs, c.ids) || got.Everyone != c.everyone {
			t.Errorf("%q: got %v %v, want %v %v", c.text, got.IDs, got.Everyone, c.ids, c.everyone)
		}
	}
}

func TestTrimLead(t *testing.T) {
	ms := []Member{{ID: "a", Name: "开发"}, {ID: "b", Name: "开发二"}}
	for in, want := range map[string]string{
		"@开发 改一下":     "改一下",
		"＠开发二，@开发 看看": "看看",
		"@所有人 介绍自己":   "介绍自己",
		"让 @开发 改":     "让 @开发 改",
		"@陌生人 你好":     "@陌生人 你好",
		"@开发":         "",
	} {
		if got := TrimLead(in, ms); got != want {
			t.Errorf("%q => %q，应为 %q", in, got, want)
		}
	}
}
