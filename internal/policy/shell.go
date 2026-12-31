package policy

import "strings"

// simple 是一条简单命令。
type simple struct {
	words  []string // 去掉引号后的词
	writes []string // 输出重定向的目标
	reads  []string // 输入重定向的目标
}

// parseShell 把一行 shell 拆成简单命令。只求够用来分类：引号、转义、注释、
// heredoc、分隔符、重定向和命令替换。
func parseShell(src string) []simple {
	p := &parser{src: []rune(src)}
	p.run()
	return p.out
}

type parser struct {
	src      []rune
	pos      int
	cur      simple
	word     strings.Builder
	hasWord  bool
	redirect rune // '>' 或 '<'，下一个词是重定向目标
	heredocs []heredoc
	out      []simple
}

type heredoc struct {
	end    string
	quoted bool
}

func (p *parser) peek(n int) rune {
	if p.pos+n < len(p.src) {
		return p.src[p.pos+n]
	}
	return 0
}

func (p *parser) endWord() {
	if !p.hasWord {
		return
	}
	w := p.word.String()
	p.word.Reset()
	p.hasWord = false
	switch p.redirect {
	case '>':
		p.cur.writes = append(p.cur.writes, w)
	case '<':
		p.cur.reads = append(p.cur.reads, w)
	default:
		p.cur.words = append(p.cur.words, w)
	}
	p.redirect = 0
}

func (p *parser) endCommand() {
	p.endWord()
	if len(p.cur.words)+len(p.cur.writes)+len(p.cur.reads) > 0 {
		p.out = append(p.out, p.cur)
	}
	p.cur = simple{}
	p.redirect = 0
}

func (p *parser) add(r rune) { p.word.WriteRune(r); p.hasWord = true }

// substitution 读出 $( ) 或反引号里的内容，单独当命令分析。
func (p *parser) substitution(close rune) {
	depth, start := 1, p.pos
	for p.pos < len(p.src) {
		switch c := p.src[p.pos]; {
		case c == close && close == '`':
			depth = 0
		case c == '(' && close == ')':
			depth++
		case c == ')' && close == ')':
			depth--
		}
		if depth == 0 {
			break
		}
		p.pos++
	}
	inner := string(p.src[start:min(p.pos, len(p.src))])
	p.pos++
	p.out = append(p.out, parseShell(inner)...)
	p.add('$') // 标记这个词是动态的
}

func (p *parser) skipHeredocs() {
	for _, h := range p.heredocs {
		var body []string
		for p.pos < len(p.src) {
			end := p.pos
			for end < len(p.src) && p.src[end] != '\n' {
				end++
			}
			line := string(p.src[p.pos:end])
			p.pos = end + 1
			if strings.TrimSpace(line) == h.end {
				break
			}
			body = append(body, line)
		}
		// 不带引号的 heredoc 里，命令替换会被执行。
		if text := strings.Join(body, "\n"); !h.quoted {
			if i := strings.Index(text, "$("); i >= 0 {
				p.out = append(p.out, parseShell(text[i+2:])...)
			}
			if parts := strings.Split(text, "`"); len(parts) > 2 {
				p.out = append(p.out, parseShell(parts[1])...)
			}
		}
	}
	p.heredocs = nil
}

func (p *parser) run() {
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		p.pos++
		switch c {
		case ' ', '\t':
			p.endWord()
		case '\n':
			p.endCommand()
			p.skipHeredocs()
		case ';', '(', ')':
			p.endCommand()
		case '|':
			p.endCommand()
			if p.peek(0) == '|' || p.peek(0) == '&' {
				p.pos++
			}
		case '&':
			if p.peek(0) == '>' { // &> 文件
				continue
			}
			p.endCommand()
			if p.peek(0) == '&' {
				p.pos++
			}
		case '#':
			if p.hasWord {
				p.add(c)
				continue
			}
			for p.pos < len(p.src) && p.src[p.pos] != '\n' {
				p.pos++
			}
		case '>':
			// "2>" 里的 2 是描述符，不是参数。
			if w := p.word.String(); p.hasWord && len(w) == 1 && w >= "0" && w <= "9" {
				p.word.Reset()
				p.hasWord = false
			}
			p.endWord()
			if p.peek(0) == '>' || p.peek(0) == '|' {
				p.pos++
			}
			if p.peek(0) == '&' { // 2>&1
				p.pos++
				for p.pos < len(p.src) && (p.src[p.pos] >= '0' && p.src[p.pos] <= '9' || p.src[p.pos] == '-') {
					p.pos++
				}
				continue
			}
			p.redirect = '>'
		case '<':
			p.endWord()
			if p.peek(0) == '<' && p.peek(1) == '<' { // here-string
				p.pos += 2
				p.redirect = 0
				continue
			}
			if p.peek(0) == '<' {
				p.pos++
				p.readHeredocTag()
				continue
			}
			p.redirect = '<'
		case '\'':
			p.hasWord = true
			for p.pos < len(p.src) && p.src[p.pos] != '\'' {
				p.add(p.src[p.pos])
				p.pos++
			}
			p.pos++
		case '"':
			p.hasWord = true
			for p.pos < len(p.src) && p.src[p.pos] != '"' {
				d := p.src[p.pos]
				p.pos++
				switch {
				case d == '\\' && p.pos < len(p.src):
					p.add(p.src[p.pos])
					p.pos++
				case d == '$' && p.peek(0) == '(':
					p.pos++
					p.substitution(')')
				case d == '`':
					p.substitution('`')
				default:
					p.add(d)
				}
			}
			p.pos++
		case '\\':
			if p.pos < len(p.src) {
				if p.src[p.pos] != '\n' {
					p.add(p.src[p.pos])
				}
				p.pos++
			}
		case '$':
			if p.peek(0) == '(' {
				p.pos++
				p.substitution(')')
				continue
			}
			p.add(c)
		case '`':
			p.substitution('`')
		default:
			p.add(c)
		}
	}
	p.endCommand()
}

func (p *parser) readHeredocTag() {
	if p.peek(0) == '-' {
		p.pos++
	}
	for p.peek(0) == ' ' {
		p.pos++
	}
	var tag strings.Builder
	quoted := false
	for p.pos < len(p.src) && !strings.ContainsRune(" \t\n;|&<>()", p.src[p.pos]) {
		if r := p.src[p.pos]; r == '\'' || r == '"' || r == '\\' {
			quoted = true
		} else {
			tag.WriteRune(r)
		}
		p.pos++
	}
	if tag.Len() > 0 {
		p.heredocs = append(p.heredocs, heredoc{tag.String(), quoted})
	}
}
