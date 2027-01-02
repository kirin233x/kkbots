// Package policy 对 bot 的每一次工具调用分类：放行、要问用户、拒绝，以及是否改了东西。
// 靠识别命令来判断，能挡住常见情况，不是绝对安全。
package policy

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Action 是处理方式。
type Action string

// 处理方式。
const (
	Allow Action = "allow"
	Ask   Action = "ask"
	Deny  Action = "deny"
)

// 必须问用户的四类操作。
const (
	CatDelete = "删除工作目录以外的文件"
	CatPush   = "推送代码"
	CatSudo   = "使用 sudo"
	CatSecret = "把密钥发到外部"
)

// Call 是一次工具调用，各后端都归一成这个样子。
type Call struct {
	Tool    string
	Command string // shell 类
	Path    string // 读写文件类
	Edits   []Edit // 一次改多个文件的补丁
	Hold    bool   // 规则放行了也还要问用户，点头之后才算改动
}

// Edit 是补丁里对一个文件的改动。
type Edit struct {
	Path   string
	Delete bool
}

var patchLine = regexp.MustCompile(`(?m)^\*\*\* (Add File|Update File|Delete File|Move to): (.+?)\s*$`)

// Patch 从 apply_patch 的内容里取出要动的文件。移动会删掉原文件。
func Patch(text string) []Edit {
	var out []Edit
	for _, m := range patchLine.FindAllStringSubmatch(text, -1) {
		if m[1] == "Move to" && len(out) > 0 {
			out[len(out)-1].Delete = true
		}
		out = append(out, Edit{Path: m[2], Delete: m[1] == "Delete File"})
	}
	return out
}

// Env 是判断时需要的目录。
type Env struct {
	Workdir string
	Origin  string // 在独立副本里干活时，原来的仓库，不能直接改
	DataDir string // 应用数据目录
	BotDir  string // 这个 bot 自己的文件夹
	Home    string
	Temp    string // 系统给这个用户的临时目录，没有就空着
	ToolBin string // kkbots 可执行文件
}

// Verdict 是判断结果。
type Verdict struct {
	Action   Action
	Category string
	Reason   string
	Mutates  bool
	Asks     []Need // 要问的每一件；一条命令里可能有几件
}

// Need 是要用户同意的一件事。Key 是它的范围，「总是允许」按范围记；空着表示只能一次次问。
type Need struct {
	Category string `json:"category"`
	Key      string `json:"key"`
	Text     string `json:"text"` // 用人话说范围，接在「以后」后面
}

// Covers 说同意过的范围包不包括这一件。
func (n Need) Covers(x Need) bool {
	if n.Key == "" || x.Key == "" || n.Category != x.Category {
		return false
	}
	// dir:X 是「X 里的东西」，at:X 就是 X 这一个。同意删里面的，不等于同意把 X 整个删掉。
	dir, in := strings.CutPrefix(n.Key, "dir:")
	one, just := strings.CutPrefix(n.Key, "at:")
	sub, xin := strings.CutPrefix(x.Key, "dir:")
	item, xjust := strings.CutPrefix(x.Key, "at:")
	switch {
	case in && xin:
		return within(sub, dir)
	case in && xjust:
		return item != dir && within(item, dir)
	case just && xin:
		return within(sub, one)
	case just && xjust:
		return within(item, one)
	}
	return n.Key == x.Key
}

type kind int

const (
	kOther kind = iota
	kShell
	kWrite
	kRead
	kExternal // 不认识的外部工具，当作会改东西
)

func kindOf(tool string) kind {
	t := strings.ToLower(tool)
	switch t {
	case "bash", "pwsh", "shell", "terminal":
		return kShell
	case "write", "edit", "multiedit", "notebookedit", "str_replace", "create_file", "apply_patch":
		return kWrite
	case "read", "glob", "grep", "ls", "notebookread", "read_file", "list":
		return kRead
	}
	if strings.HasPrefix(t, "mcp__") {
		return kExternal
	}
	return kOther
}

// Check 判断一次调用。补丁里的每个文件都要看，取最严的结果。
func Check(c Call, e Env) Verdict {
	v := check(c, e)
	for _, f := range c.Edits {
		w := check(Call{Tool: "write", Path: f.Path}, e)
		if p := resolve(f.Path, e.Workdir, e); f.Delete && w.Action == Allow && !within(p, e.BotDir) && !within(p, e.Workdir) && !e.scratch(f.Path, e.Workdir) {
			w.Action, w.Category, w.Asks = Ask, CatDelete, []Need{e.deletion(f.Path, e.Workdir)}
		}
		rank := map[Action]int{Allow: 0, Ask: 1, Deny: 2}
		mutates, asks := v.Mutates || w.Mutates, append(v.Asks, w.Asks...)
		if rank[w.Action] > rank[v.Action] {
			v = w
		}
		v.Mutates, v.Asks = mutates, asks
	}
	return v
}

// ReadOnly 只放行看得出不改东西的调用，别的一律拒绝。自己的文件夹也不能写。
func ReadOnly(c Call, e Env) Verdict {
	v := Check(c, e)
	if v.Action == Deny {
		return v
	}
	if v.Action == Ask || v.Mutates || kindOf(c.Tool) == kWrite || len(c.Edits) > 0 || kindOf(c.Tool) == kShell && writesAny(c.Command, e) {
		return Verdict{Action: Deny, Reason: "现在只能看，不能改东西，也不能跑会改东西的命令"}
	}
	return v
}

// writesAny 把自己的文件夹也当成不能写的地方再看一遍。
func writesAny(command string, e Env) bool {
	e.BotDir = filepath.Join(e.DataDir, "没有这个目录")
	v := checkShell(command, e)
	return v.Action != Allow || v.Mutates
}

func check(c Call, e Env) Verdict {
	switch kindOf(c.Tool) {
	case kShell:
		return checkShell(c.Command, e)
	case kWrite:
		if c.Path == "" && len(c.Edits) > 0 {
			return Verdict{Action: Allow}
		}
		p := resolve(c.Path, e.Workdir, e)
		if p == "" {
			return Verdict{Action: Allow, Mutates: true}
		}
		if within(p, e.BotDir) {
			return Verdict{Action: Allow}
		}
		if within(p, e.DataDir) {
			return Verdict{Action: Deny, Reason: "不能直接改应用数据、通识或别的成员的文件"}
		}
		if e.outside(p) {
			return Verdict{Action: Deny, Reason: e.copyReason()}
		}
		return Verdict{Action: Allow, Mutates: true}
	case kRead:
		if p := resolve(c.Path, e.Workdir, e); p != "" && forbiddenRead(p, e) {
			return Verdict{Action: Deny, Reason: "不能读别的成员的文件或应用数据"}
		}
		return Verdict{Action: Allow}
	case kExternal:
		return Verdict{Action: Allow, Mutates: true}
	}
	return Verdict{Action: Allow}
}

// outside 判断是不是绕过副本去改原目录。
func (e Env) outside(p string) bool {
	return e.Origin != "" && within(p, e.Origin) && !within(p, e.Workdir)
}

func (e Env) copyReason() string {
	return "你在独立副本里干活，用户通过后才合进原目录。改 " + e.Workdir + " 里对应的文件，不要动 " + e.Origin
}

func forbiddenRead(p string, e Env) bool {
	return within(p, e.DataDir) && !within(p, e.BotDir) && !within(p, filepath.Join(e.DataDir, "shared"))
}

// resolve 把命令里的路径变成绝对路径。带变量的返回空串。
func resolve(p, cwd string, e Env) string {
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		p = e.Home + p[1:]
	}
	for _, v := range []string{"$HOME", "${HOME}"} {
		p = strings.ReplaceAll(p, v, e.Home)
	}
	if e.Temp != "" {
		for _, v := range []string{"${TMPDIR:-/tmp}", "${TMPDIR}", "$TMPDIR"} {
			p = strings.ReplaceAll(p, v, strings.TrimRight(e.Temp, "/"))
		}
	}
	if strings.Contains(p, "$") {
		return ""
	}
	// 通配符只看它前面的目录。
	if i := strings.IndexAny(p, "*?["); i >= 0 {
		p = filepath.Dir(p[:i] + "x")
	}
	if !filepath.IsAbs(p) {
		if cwd == "" {
			return ""
		}
		p = filepath.Join(cwd, p)
	}
	return realPath(filepath.Clean(p))
}

// realPath 解开已存在部分的符号链接。
func realPath(p string) string {
	rest := ""
	for q := p; ; q = filepath.Dir(q) {
		if r, err := filepath.EvalSymlinks(q); err == nil {
			return filepath.Join(r, rest)
		}
		if filepath.Dir(q) == q {
			return p
		}
		rest = filepath.Join(filepath.Base(q), rest)
	}
}

func within(p, dir string) bool {
	if dir == "" || p == "" {
		return false
	}
	r, err := filepath.Rel(realPath(filepath.Clean(dir)), p)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}

var (
	assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	secretVar  = regexp.MustCompile(`(?i)\$\{?[A-Z0-9_]*(KEY|TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIAL)[A-Z0-9_]*`)
	secretFile = regexp.MustCompile(`(?i)(^|[/=@<])(\.env(\.[a-z]+)?|id_rsa|id_ed25519|\.netrc|\.npmrc|credentials(\.json)?)$|\.pem$|/\.ssh/|/\.aws/`)
)

var readOnly = map[string]bool{}

func init() {
	for _, n := range strings.Fields(`ls cat grep egrep fgrep rg head tail wc pwd echo printf which whereis whoami id
		stat file du df date uname printenv true false test [ cd sort uniq cut tr diff cmp comm jq tree less more
		type command sleep seq basename dirname realpath readlink ps pgrep hostname nl column od xxd md5sum sha1sum
		sha256sum shasum md5 sw_vers uptime free nproc man`) {
		readOnly[n] = true
	}
}

type shellState struct {
	env     Env
	cwd     string
	v       Verdict
	network bool
	secrets bool
	vars    map[string]string // 命令里自己定义的变量
	made    bool              // 上一条是在临时目录里 mktemp
}

var variable = regexp.MustCompile(`\$(?:\{([A-Za-z_]\w*)\}|([A-Za-z_]\w*))`)

// expand 换掉命令里自己定义过的变量。先把路径存进变量再用，也要看得出来是哪里。
func (s *shellState) expand(word string) string {
	return variable.ReplaceAllStringFunc(word, func(m string) string {
		if v, ok := s.vars[strings.Trim(m, "${}")]; ok {
			return v
		}
		return m
	})
}

func (s *shellState) expandAll(words []string) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = s.expand(w)
	}
	return out
}

func (s *shellState) ask(category, key, text string) {
	if s.v.Action == Deny {
		return
	}
	if s.v.Action == Allow {
		s.v.Action, s.v.Category = Ask, category
	}
	s.v.Asks = append(s.v.Asks, Need{category, key, text})
}

// deletion 说删这个算哪个范围：它所在的文件夹。太大的范围（家目录、盘根、工作目录的上层）只认这一个。
func (e Env) deletion(word, cwd string) Need {
	p := resolve(word, cwd, e)
	if p == "" {
		return Need{Category: CatDelete}
	}
	dir := filepath.Dir(p)
	if strings.ContainsAny(word, "*?[") { // 通配符解析出来的就是文件夹
		dir = p
	}
	for _, big := range []string{e.Home, e.Workdir, e.Origin, e.DataDir} {
		if big != "" && within(realPath(filepath.Clean(big)), dir) {
			return Need{CatDelete, "at:" + p, "删 " + e.short(p)}
		}
	}
	if e.vital(dir) {
		return Need{CatDelete, "at:" + p, "删 " + e.short(p)}
	}
	return Need{CatDelete, "dir:" + dir, "删 " + e.short(dir) + " 里的东西"}
}

// vital 认出不能整个放行的文件夹：盘根和它下面一层、系统目录、外接硬盘的根、家目录里的 Library 和隐藏文件夹。
func (e Env) vital(dir string) bool {
	d := filepath.ToSlash(dir)
	d = strings.TrimPrefix(d, filepath.ToSlash(filepath.VolumeName(dir)))
	if r := strings.TrimPrefix(d, "/private/"); r != d { // macOS 的 /etc、/var 其实在 /private 里
		d = "/" + r
	}
	parts := strings.FieldsFunc(d, func(r rune) bool { return r == '/' })
	if len(parts) < 2 {
		return true
	}
	switch strings.ToLower(parts[0]) {
	case "etc", "usr", "bin", "sbin", "lib", "boot", "dev", "var", "library", "system", "applications", "windows", "program files", "program files (x86)", "programdata":
		return true
	case "volumes", "mnt":
		return len(parts) == 2
	case "media":
		return len(parts) <= 3
	}
	if e.Home == "" {
		return false
	}
	r, err := filepath.Rel(realPath(filepath.Clean(e.Home)), dir)
	return err == nil && !strings.Contains(filepath.ToSlash(r), "/") && (r == "Library" || strings.HasPrefix(r, ".") && r != "..")
}

func (e Env) short(p string) string {
	if e.Home != "" {
		if r, err := filepath.Rel(realPath(filepath.Clean(e.Home)), p); err == nil && !strings.HasPrefix(r, "..") {
			return "~/" + filepath.ToSlash(r)
		}
	}
	return p
}

func (s *shellState) deny(reason string) {
	s.v.Action, s.v.Reason, s.v.Category = Deny, reason, ""
}

func checkShell(command string, e Env) Verdict {
	s := &shellState{env: e, cwd: e.Workdir, v: Verdict{Action: Allow}}
	s.script(command, 0)
	if s.network && s.secrets {
		s.ask(CatSecret, "", "")
	}
	return s.v
}

func (s *shellState) script(src string, depth int) {
	for _, c := range parseShell(src) {
		s.command(c, depth)
	}
}

// touches 检查一个词是否指向应用数据里不该碰的地方。
func (s *shellState) touches(word string, writing bool) {
	if !strings.ContainsAny(word, "/.~$") {
		return
	}
	if i := strings.Index(word, "="); i >= 0 && strings.HasPrefix(word, "-") {
		word = word[i+1:]
	}
	p := resolve(word, s.cwd, s.env)
	if writing && p != "" && s.env.outside(p) {
		s.deny(s.env.copyReason())
		return
	}
	if p == "" || !within(p, s.env.DataDir) || within(p, s.env.BotDir) {
		return
	}
	if writing || !within(p, filepath.Join(s.env.DataDir, "shared")) {
		s.deny("不能读写别的成员的文件、通识或应用数据")
	}
}

func (s *shellState) command(c simple, depth int) {
	before := s.v.Mutates
	s.v.Mutates = false
	s.single(c, depth)
	if s.v.Mutates && s.cwd != "" && s.env.outside(s.cwd) { // cd 到原目录再改
		s.deny(s.env.copyReason())
	}
	s.v.Mutates = s.v.Mutates || before
}

func (s *shellState) single(c simple, depth int) {
	c.words, c.reads, c.writes = s.expandAll(c.words), s.expandAll(c.reads), s.expandAll(c.writes)
	words, made := c.words, s.made
	s.made = len(words) > 0 && s.mktemp(words)
	set := func(w string) {
		if s.vars == nil {
			s.vars = map[string]string{}
		}
		name, value, _ := strings.Cut(w, "=")
		if made && (value == "$" || strings.HasPrefix(value, "$/")) { // d=$(mktemp -d)
			value = "/tmp/mktemp-result" + value[1:]
		}
		s.vars[name] = value
	}
	var assigned []string
	for len(words) > 0 && assignment.MatchString(words[0]) {
		assigned, words = append(assigned, words[0]), words[1:]
	}
	if len(words) == 0 { // 带着命令的赋值只对那条命令有效
		for _, w := range assigned {
			set(w)
		}
	} else if words[0] == "export" || words[0] == "local" || words[0] == "readonly" || words[0] == "declare" {
		for _, w := range words[1:] {
			if assignment.MatchString(w) {
				set(w)
			}
		}
	}
	for _, w := range append(append([]string{}, c.reads...), words...) {
		if secretVar.MatchString(w) || secretFile.MatchString(w) {
			s.secrets = true
		}
	}
	for _, f := range c.writes {
		if f == "/dev/null" || f == "/dev/stderr" || f == "/dev/stdout" {
			continue
		}
		s.touches(f, true)
		if p := resolve(f, s.cwd, s.env); p == "" || !within(p, s.env.BotDir) {
			s.v.Mutates = true
		}
	}
	for _, f := range c.reads {
		s.touches(f, false)
	}
	if len(words) == 0 {
		return
	}
	name, args := words[0], words[1:]

	// 应用自己的命令：只放行 tool 子命令。
	if (name == "$KKBOTS_BIN" || name == "${KKBOTS_BIN}" || s.env.ToolBin != "" && name == s.env.ToolBin) && len(args) > 0 && args[0] == "tool" {
		return
	}
	base := filepath.Base(name)
	paths := nonFlags(args)

	// 剥掉包在外面的命令。
	rest := func(skip int) {
		if depth < 5 && skip < len(args) {
			s.command(simple{words: args[skip:]}, depth+1)
		}
	}
	switch base {
	case "sudo", "doas", "su":
		line := strings.Join(words, " ")
		s.ask(CatSudo, "cmd:"+line, "运行 "+line)
		s.v.Mutates = true
		rest(flagsLen(args, "-u", "-g", "-h", "-p", "-C", "-T", "-r", "-t"))
		return
	case "env", "nohup", "nice", "time", "command", "stdbuf", "caffeinate", "exec", "setsid":
		if i := flagsLen(args, "-n", "-u"); i < len(args) {
			rest(i)
			return
		}
	case "timeout", "gtimeout":
		rest(flagsLen(args, "-s", "-k", "--signal", "--kill-after") + 1)
		return
	case "xargs":
		i := flagsLen(args, "-I", "-n", "-P", "-L", "-d", "-E", "-s")
		if i < len(args) && (args[i] == "rm" || args[i] == "rmdir") {
			s.ask(CatDelete, "", "") // 删什么要等运行时才知道
		}
		rest(i)
		return
	case "bash", "sh", "zsh", "dash", "fish":
		for i, a := range args {
			if strings.HasPrefix(a, "-") && strings.Contains(a, "c") && i+1 < len(args) && depth < 5 {
				s.script(args[i+1], depth+1)
				return
			}
		}
		s.v.Mutates = true
	case "eval":
		if depth < 5 {
			s.script(strings.Join(args, " "), depth+1)
		}
		return
	}

	writes := func() {
		for _, a := range paths {
			p := resolve(a, s.cwd, s.env)
			if p == "" || !within(p, s.env.BotDir) {
				s.v.Mutates = true
			}
		}
		if len(paths) == 0 {
			s.v.Mutates = true
		}
	}
	removes := func(list []string) {
		for _, a := range list {
			p := resolve(a, s.cwd, s.env)
			switch {
			case p != "" && within(p, s.env.BotDir):
			case s.env.scratch(a, s.cwd): // 临时文件随便删
			case p == "" || !within(p, s.env.Workdir) || p == realPath(s.env.Workdir):
				n := s.env.deletion(a, s.cwd)
				s.ask(CatDelete, n.Key, n.Text)
			}
		}
	}
	isWrite := false
	switch base {
	case "rm", "rmdir", "unlink", "shred", "srm", "trash":
		removes(paths)
		writes()
		isWrite = true
	case "mv":
		if len(paths) > 1 {
			removes(paths[:len(paths)-1])
		}
		writes()
		isWrite = true
	case "mkdir", "touch", "chmod", "tee":
		writes()
		isWrite = true
	case "cp", "ln", "install":
		if len(paths) > 1 { // 前面的只是读
			paths = paths[len(paths)-1:]
		}
		writes()
		isWrite = true
	case "cd", "pushd":
		if len(paths) == 0 {
			s.cwd = s.env.Home
		} else {
			s.cwd = resolve(paths[0], s.cwd, s.env)
		}
		return
	case "git":
		s.git(args)
		return
	case "find":
		s.find(args, removes)
	case "curl", "wget", "http", "https", "xh":
		s.network = true
		for i, a := range args {
			switch {
			case a == "-o" || a == "-O" || a == "--output" || a == "--remote-name" || base == "wget" && a != "-qO-" && !slices.Contains(args, "--spider"),
				a == "-d" || strings.HasPrefix(a, "--data") || a == "-F" || a == "--form" || a == "-T" || a == "--upload-file",
				(a == "-X" || a == "--request") && i+1 < len(args) && args[i+1] != "GET" && args[i+1] != "HEAD":
				s.v.Mutates = true
			}
		}
	case "scp", "sftp", "rsync", "nc", "ncat", "netcat", "ssh", "telnet", "ftp":
		s.network = true
		s.v.Mutates = true
	case "sed", "yq", "perl", "ruby":
		inPlace := slices.ContainsFunc(args, func(a string) bool {
			return strings.HasPrefix(a, "-i") || strings.HasPrefix(a, "--in-place")
		})
		if inPlace || base == "perl" || base == "ruby" {
			s.v.Mutates = true
			isWrite = true
		}
	case "awk":
		if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, ">") || strings.Contains(a, "system(") }) {
			s.v.Mutates = true
		}
	case "go":
		if len(args) == 0 || !slices.Contains([]string{"version", "env", "list", "vet", "doc", "help"}, args[0]) || slices.Contains(args, "-w") {
			s.v.Mutates = true
		}
	default:
		versionOnly := len(args) == 1 && (args[0] == "--version" || args[0] == "-v" || args[0] == "-V" || args[0] == "--help")
		if !readOnly[base] && !versionOnly {
			s.v.Mutates = true
			isWrite = true
		}
	}
	for _, a := range args {
		s.touches(a, isWrite)
	}
}

func (s *shellState) git(args []string) {
	cwd := s.cwd
	i := 0
	for i < len(args) && strings.HasPrefix(args[i], "-") {
		if (args[i] == "-C" || args[i] == "-c" || args[i] == "--git-dir" || args[i] == "--work-tree") && i+1 < len(args) {
			if args[i] == "-C" {
				cwd = resolve(args[i+1], cwd, s.env)
			}
			i++
		}
		i++
	}
	if i >= len(args) {
		return
	}
	sub, rest := args[i], args[i+1:]
	if cwd != s.cwd && cwd != "" { // git -C 别处
		old := s.cwd
		s.cwd = cwd
		defer func() {
			if s.v.Mutates && s.env.outside(cwd) {
				s.deny(s.env.copyReason())
			}
			s.cwd = old
		}()
	}
	for _, a := range rest {
		s.touches(a, false)
	}
	switch sub {
	case "push", "send-pack":
		if slices.ContainsFunc(rest, forced) {
			s.ask(CatPush, "force", "强制推送、删远端分支")
		} else {
			s.ask(CatPush, "push", "推送")
		}
		s.v.Mutates = true
	case "status", "log", "diff", "show", "rev-parse", "ls-files", "ls-tree", "blame", "describe", "cat-file", "shortlog", "grep", "reflog", "fetch", "ls-remote", "help", "version":
	case "branch", "tag", "remote", "stash", "config", "worktree":
		readForm := len(rest) == 0 && sub != "stash" || len(rest) > 0 && slices.Contains([]string{"-v", "-a", "-r", "-l", "--list", "--get", "list", "show", "-vv"}, rest[0])
		if !readForm {
			s.v.Mutates = true
		}
	default:
		s.v.Mutates = true
	}
}

func (s *shellState) find(args []string, removes func([]string)) {
	var roots []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") || a == "(" || a == "!" {
			break
		}
		roots = append(roots, a)
	}
	if len(roots) == 0 {
		roots = []string{"."}
	}
	for i, a := range args {
		switch a {
		case "-delete":
			removes(roots)
			s.v.Mutates = true
		case "-exec", "-execdir", "-ok", "-okdir":
			if i+1 < len(args) {
				switch filepath.Base(args[i+1]) {
				case "rm", "rmdir", "unlink", "shred", "mv":
					removes(roots)
					s.v.Mutates = true
				case "sudo":
					s.ask(CatSudo, "", "")
					s.v.Mutates = true
				default:
					if !readOnly[filepath.Base(args[i+1])] {
						s.v.Mutates = true
					}
				}
			}
		case "-fprint", "-fprintf", "-fls":
			s.v.Mutates = true
		}
	}
}

func nonFlags(args []string) []string {
	var out []string
	done := false
	for _, a := range args {
		switch {
		case a == "--":
			done = true
		case !done && strings.HasPrefix(a, "-") && len(a) > 1:
		default:
			out = append(out, a)
		}
	}
	return out
}

// flagsLen 返回开头的选项（和环境变量赋值）占了几个词。withValue 里的选项还带一个值。
func flagsLen(args []string, withValue ...string) int {
	i := 0
	for i < len(args) && (strings.HasPrefix(args[i], "-") || assignment.MatchString(args[i])) {
		if slices.Contains(withValue, args[i]) {
			i++
		}
		i++
	}
	return i
}

// Describe 把调用说成一行话，给「正在做什么」和日志用。
func Describe(c Call) string {
	clip := func(s string) string {
		s = strings.Join(strings.Fields(s), " ")
		if r := []rune(s); len(r) > 120 {
			return string(r[:120]) + "…"
		}
		return s
	}
	switch kindOf(c.Tool) {
	case kShell:
		return "运行命令 " + clip(c.Command)
	case kWrite:
		if c.Path == "" && len(c.Edits) > 0 {
			names := make([]string, len(c.Edits))
			for i, f := range c.Edits {
				names[i] = f.Path
			}
			return "修改文件 " + clip(strings.Join(names, "、"))
		}
		return "修改文件 " + clip(c.Path)
	case kRead:
		if c.Path != "" {
			return "查看 " + clip(c.Path)
		}
		return "搜索文件"
	}
	switch strings.ToLower(c.Tool) {
	case "websearch", "web_search":
		return "搜索网页"
	case "webfetch", "web_fetch":
		return "看网页"
	}
	return "使用工具 " + c.Tool
}

// Outside 说这次调用可能动了文件以外的东西：外部工具、推送、往网上发数据。这些比较文件看不出来。
func Outside(c Call) bool {
	return kindOf(c.Tool) == kExternal || outsideWords.MatchString(c.Command)
}

var outsideWords = regexp.MustCompile(`\b(push|publish|deploy|release|scp|rsync|ssh|sftp|docker|kubectl|terraform|aws|gcloud|gh|systemctl|launchctl|crontab|kill|pkill|psql|mysql|redis-cli|osascript)\b|\bcurl\b.*(-X|-d|--data|-F|-T)`)

var absolute = regexp.MustCompile(`(?:^|[\s'"=>(])(~?/[^\s'";|&)]+)`)

// Beyond 说这次改动碰到了工作目录以外的地方。那里没有留底，比不出来。
func Beyond(c Call, e Env) bool {
	paths := []string{c.Path}
	for _, x := range c.Edits {
		paths = append(paths, x.Path)
	}
	for _, m := range absolute.FindAllStringSubmatch(c.Command, -1) {
		paths = append(paths, m[1])
	}
	for _, p := range paths {
		if p == "" {
			continue
		}
		p = resolve(p, e.Workdir, e)
		if p == "" || within(p, e.Workdir) || within(p, e.BotDir) || strings.HasPrefix(p, "/dev/") || strings.HasPrefix(p, "/usr/") || strings.HasPrefix(p, "/bin/") || strings.HasPrefix(p, "/opt/homebrew/") || e.inTemp(p) {
			continue
		}
		return true
	}
	return false
}

// inTemp 说一个地方在不在临时目录里。临时目录本身不算。
func (e Env) inTemp(p string) bool {
	for _, dir := range []string{"/tmp", "/private/tmp", "/var/tmp", e.Temp} {
		if dir != "" && within(p, dir) && p != realPath(filepath.Clean(dir)) {
			return true
		}
	}
	return false
}

// scratch 说删这个是不是只动了临时文件。整个临时目录、/tmp/* 这种一锅端的不算，
// 工作目录、应用数据碰巧放在临时目录里时也不算。
func (e Env) scratch(word, cwd string) bool {
	p := resolve(word, cwd, e)
	if i := strings.IndexAny(word, "*?["); i >= 0 && !e.inTemp(p) {
		// /tmp/build-* 说清了删谁，/tmp/* 没有。
		if name := filepath.Base(word[:i] + "x"); len(name) < 4 {
			return false
		}
		p = resolve(word[:i]+"x", cwd, e)
	}
	if p == "" || !e.inTemp(p) || within(p, e.Home) {
		return false
	}
	for _, mine := range []string{e.Workdir, e.Origin, e.DataDir, e.Home} {
		if mine != "" && within(realPath(filepath.Clean(mine)), p) {
			return false
		}
	}
	return true
}

// mktemp 说这条命令是不是在临时目录里建了个东西。
func (s *shellState) mktemp(words []string) bool {
	if filepath.Base(words[0]) != "mktemp" {
		return false
	}
	named := slices.Contains(words, "-t")
	for _, w := range words[1:] {
		switch {
		case strings.HasPrefix(w, "-p") || strings.HasPrefix(w, "--tmpdir="):
			return false
		case strings.HasPrefix(w, "-") || named:
		case !s.env.inTemp(resolve(w, s.cwd, s.env)):
			return false
		}
	}
	return true
}

// forced 认出会改写或删掉远端历史的推送。
func forced(a string) bool {
	return strings.HasPrefix(a, "--force") || a == "--mirror" || a == "--delete" || a == "--prune" || strings.HasPrefix(a, "+") || strings.HasPrefix(a, ":") ||
		len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.ContainsAny(a, "fd")
}

// Secret 说一个文件像不像密钥、密码。
func Secret(p string) bool { return secretFile.MatchString(filepath.ToSlash(p)) }
