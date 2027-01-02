// Package model 是各层共用的数据类型。
package model

import "time"

// UserID 和 SystemID 是消息发送者里的两个特殊值，其余都是 bot id。
const (
	UserID   = "user"
	SystemID = "system"
)

// Bot 是一个成员。
type Bot struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Avatar  string    `json:"avatar"` // shape:形状名，或一个表情；空着由界面分一个形状
	Color   string    `json:"color"`
	Intro   string    `json:"intro"`
	Backend string    `json:"backend"`
	Model   string    `json:"model"`  // 空表示跟随后端默认
	Effort  string    `json:"effort"` // 思考强度，空表示跟随模型默认
	Workdir string    `json:"workdir"`
	Created time.Time `json:"created"`
}

// ChatKind 区分群聊和私聊。
type ChatKind string

// 会话类型。
const (
	Group  ChatKind = "group"
	Direct ChatKind = "dm"
)

// Chat 是一个群或一个私聊。
type Chat struct {
	ID         string    `json:"id"`
	Kind       ChatKind  `json:"kind"`
	Name       string    `json:"name"`
	Members    []string  `json:"members"`
	Leader     string    `json:"leader"`
	Created    time.Time `json:"created"`
	ReadSeq    int64     `json:"readSeq"` // 用户读到哪条
	ClearedSeq int64     `json:"clearedSeq,omitempty"`
	LastSeq    int64     `json:"lastSeq"`
	LastAt     time.Time `json:"lastAt"`
	Preview    string    `json:"preview"`
	Parent     string    `json:"parent,omitempty"`   // 话题挂在哪个会话下面，成员跟着它
	AutoName   bool      `json:"autoName,omitempty"` // 名字还没定，用第一句话起
	Folder     string    `json:"folder,omitempty"`
	Pinned     time.Time `json:"pinned,omitzero"`
}

// Folder 是侧栏里的文件夹。
type Folder struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Created time.Time `json:"created"`
}

// MessageKind 决定消息怎么显示。
type MessageKind string

// 消息类型。除 Text 和 Notice 外都是等用户操作的卡片。
const (
	Text       MessageKind = "text"
	Notice     MessageKind = "notice"
	Permission MessageKind = "permission"
	Question   MessageKind = "question"
	Proposal   MessageKind = "proposal"
	Schedule   MessageKind = "schedule" // 提议一个定时任务
	ShareSkill MessageKind = "skill"    // 提议把自己的技能给大家用
	NewBot     MessageKind = "newbot"   // 提议新建一个 bot
	Digest     MessageKind = "digest"   // 放手期间做了什么
	Idea       MessageKind = "idea"     // 主动看一圈之后的建议
	Limit      MessageKind = "limit"
	Timeout    MessageKind = "timeout"
	Review     MessageKind = "review"
)

// 卡片状态。
const (
	CardPending = "pending"
	CardYes     = "yes"
	CardNo      = "no"
	CardExpired = "expired"
	CardAuto    = "auto"    // 用户放手了，直接合进来的
	CardDropped = "dropped" // 不要这次的改动
)

// Card 是卡片消息的内容。
type Card struct {
	Status   string   `json:"status"`
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	Category string   `json:"category,omitempty"`
	Always   string   `json:"always,omitempty"` // 能选「总是允许」时，说清是什么范围
	Options  []string `json:"options,omitempty"`
	Answer   string   `json:"answer,omitempty"`
	Routine  *Routine `json:"routine,omitempty"`
	Soul     string   `json:"soul,omitempty"`  // 提议的新 bot 的人格
	Ask      string   `json:"ask,omitempty"`   // 建议交给它做时的说明
	Tasks    []string `json:"tasks,omitempty"` // 汇总里的几件事
}

// Routine 是定时任务。Every、Date、Days+Time 三选一。
type Routine struct {
	ID       string    `json:"id"`
	ChatID   string    `json:"chatId"`
	BotID    string    `json:"botId"`
	Title    string    `json:"title"`
	Detail   string    `json:"detail"`
	Time     string    `json:"time,omitempty"`  // 09:00，本机时间
	Days     []int     `json:"days,omitempty"`  // 0 是周日，空表示每天
	Date     string    `json:"date,omitempty"`  // 只做一次的日期
	Every    int       `json:"every,omitempty"` // 每隔几小时
	On       bool      `json:"on"`
	Next     time.Time `json:"next,omitzero"`
	Last     time.Time `json:"last,omitzero"`
	LastTask string    `json:"lastTask,omitempty"`
	Created  time.Time `json:"created"`
}

// Attachment 是一个图片或文件。
type Attachment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Type string `json:"type"` // 按内容认出来的类型，如 image/png
}

// Message 是聊天里的一条。
type Message struct {
	Seq     int64        `json:"seq"`
	ID      string       `json:"id"`
	ChatID  string       `json:"chatId"`
	Sender  string       `json:"sender"`
	Kind    MessageKind  `json:"kind"`
	Text    string       `json:"text"`
	Files   []Attachment `json:"files,omitempty"`
	Card    *Card        `json:"card,omitempty"`
	TaskID  string       `json:"taskId,omitempty"`
	RunID   string       `json:"runId,omitempty"`
	RootID  string       `json:"rootId,omitempty"`
	ReplyTo string       `json:"replyTo,omitempty"` // 回的是哪条消息
	Quote   string       `json:"quote,omitempty"`   // 用户回复时带上的原话
	Aside   bool         `json:"aside,omitempty"`   // 忙的时候抽空回的，原来的会话里没有
	Live    bool         `json:"live,omitempty"`    // 还在往下写
	Created time.Time    `json:"created"`
}

// File 是改动里的一个文件。
type File struct {
	Path   string `json:"path"`
	Old    string `json:"old,omitempty"` // 改名前的路径
	Status string `json:"status"`        // A 新增、M 修改、D 删除、R 改名
	Add    int    `json:"add"`
	Del    int    `json:"del"`
	Binary bool   `json:"binary,omitempty"`
}

// Change 是一个目录从 Base 到 After 的改动。
type Change struct {
	Dir   string `json:"dir"`
	Base  string `json:"base"`
	After string `json:"after,omitempty"`
	Files []File `json:"files,omitempty"`
	More  int    `json:"more,omitempty"`  // 太多没列出来的个数
	Mixed bool   `json:"mixed,omitempty"` // 期间别的成员也在同一个目录里改
}

// Copy 是任务的独立副本。改动通过后才合进 Dir。
type Copy struct {
	Path string   `json:"path"`
	Dir  string   `json:"dir"`           // 原来的仓库
	Sub  string   `json:"sub,omitempty"` // 工作目录在仓库里的位置
	Base string   `json:"base"`          // 开工时的样子
	On   []string `json:"on,omitempty"`  // 开工时叠上了哪些还没验收的任务
}

// TaskStatus 是任务状态。
type TaskStatus string

// 任务状态。Done 只能由用户给出，没改东西的问答任务除外。
const (
	Todo    TaskStatus = "todo"
	Doing   TaskStatus = "doing"
	Waiting TaskStatus = "waiting"
	InCheck TaskStatus = "review"
	Done    TaskStatus = "done"
)

// Task 是一件要花时间或要改东西的事。
type Task struct {
	Merged      []Task     `json:"merged,omitempty"`
	ParentID    string     `json:"parentId,omitempty"`
	ChildStatus TaskStatus `json:"childStatus,omitempty"` // 只在界面快照中计算
	ID          string     `json:"id"`
	Num         int        `json:"num"`
	ChatID      string     `json:"chatId"`
	Title       string     `json:"title"`
	Detail      string     `json:"detail"`
	Assignee    string     `json:"assignee"`
	Creator     string     `json:"creator"` // "user" 或 bot id
	Status      TaskStatus `json:"status"`
	RootID      string     `json:"rootId"`
	Result      string     `json:"result"`
	Note        string     `json:"note"`
	Session     string     `json:"session"` // 会话键
	LastRun     string     `json:"lastRun,omitempty"`
	Changed     bool       `json:"changed"` // 改过东西，必须用户验收
	Auto        bool       `json:"auto"`    // 应用自动建的
	Reported    bool       `json:"reported"`
	Changes     []Change   `json:"changes,omitempty"` // 改了哪些文件
	Copy        *Copy      `json:"copy,omitempty"`    // 在独立副本里做
	Routine     string     `json:"routine,omitempty"` // 哪个定时任务建的
	Dropped     bool       `json:"dropped,omitempty"` // 用户没有采用，改动退回了
	Trusted     bool       `json:"trusted,omitempty"` // 用户事先放了手，没有逐个看，还能退回
	InPlace     bool       `json:"inPlace,omitempty"` // 建不了副本，直接在原目录做
	Merging     bool       `json:"merging,omitempty"` // 正在合进去或退回来，只在界面快照里有
	Created     time.Time  `json:"created"`
	Updated     time.Time  `json:"updated"`
}

// RunKind 是叫醒的原因。
type RunKind string

// 叫醒原因。
const (
	ChatRun   RunKind = "chat"
	TaskRun   RunKind = "task"
	ReportRun RunKind = "report"
	AsideRun  RunKind = "aside" // 忙着的时候抽空回一句
)

// RunStatus 是一次叫醒的状态。
type RunStatus string

// 叫醒状态。Held 表示到了互相点名上限，等用户决定。
const (
	Queued      RunStatus = "queued"
	Running     RunStatus = "running"
	Held        RunStatus = "held"
	Finished    RunStatus = "done"
	Failed      RunStatus = "failed"
	Stopped     RunStatus = "stopped"
	Interrupted RunStatus = "interrupted"
)

// Run 是让一个 bot 干一次活。同一个 ID 只执行一次。
type Run struct {
	Following []string  `json:"following,omitempty"` // 本次追问要跟进的执行者
	Watcher   string    `json:"watcher,omitempty"`
	WatchedAt time.Time `json:"watchedAt,omitzero"`
	ID        string    `json:"id"`
	BotID     string    `json:"botId"`
	ChatID    string    `json:"chatId"`
	TaskID    string    `json:"taskId,omitempty"`
	RootID    string    `json:"rootId"`
	Trigger   string    `json:"trigger,omitempty"` // 触发它的消息 id
	Kind      RunKind   `json:"kind"`
	Status    RunStatus `json:"status"`
	Note      string    `json:"note,omitempty"` // 给 bot 的附加说明
	Attempt   int       `json:"attempt,omitempty"`
	Tries     int       `json:"tries,omitempty"` // 放手时自己重试了几次
	After     time.Time `json:"after,omitzero"`  // 到这时候才开工
	Asks      []string  `json:"asks,omitempty"`  // 要回的是哪几条；对话轮次里有，说明已经先回过了
	Greet     bool      `json:"greet,omitempty"` // 用户在等，动手之前先回一句
	Error     string    `json:"error,omitempty"`
	Activity  string    `json:"activity,omitempty"` // 正在做什么，一行
	Changed   bool      `json:"changed,omitempty"`
	Before    []Change  `json:"before,omitempty"`  // 第一次动手前的样子
	Changes   []Change  `json:"changes,omitempty"` // 没做完就停了，但已经改了的
	Order     int64     `json:"order"`
	Created   time.Time `json:"created"`
	Started   time.Time `json:"started,omitzero"`
	Ended     time.Time `json:"ended,omitzero"`
}

// Root 记一条用户消息引出的连锁。
type Root struct {
	ID      string `json:"id"`
	ChatID  string `json:"chatId"`
	Count   int    `json:"count"` // bot 引起的叫醒次数
	Limit   int    `json:"limit"`
	Stopped bool   `json:"stopped"`
	Card    string `json:"card,omitempty"` // 到上限的卡片消息 id
	From    string `json:"from,omitempty"` // 回答提问后接着做时，最初那条用户消息
}

// Account 是一个后端的另一份登录。这里只有名字，登录信息在命令行自己手里。
type Account struct {
	ID      string    `json:"id"`
	Backend string    `json:"backend"`
	Name    string    `json:"name"`
	Created time.Time `json:"created"`
}

// Settings 是用户可改的设置。
type Settings struct {
	ChainLimit     int               `json:"chainLimit"`
	Concurrency    int               `json:"concurrency"`
	TimeoutMinutes int               `json:"timeoutMinutes"`
	PermissionMode string            `json:"permissionMode"` // "auto" 或 "all"
	Paths          map[string]string `json:"paths"`          // 后端 → 可执行文件的完整路径，没填就自动找
	Notify         bool              `json:"notify"`
	UserName       string            `json:"userName"`
	NoCopy         bool              `json:"noCopy"`             // 代码任务也直接在原目录里做
	NoUpkeep       bool              `json:"noUpkeep"`           // 不要每晚整理记忆
	Careful        bool              `json:"careful"`            // 每件都等用户点头；默认直接做完，搞不定才找他
	Version        int               `json:"version"`            // 设置的版本，默认值变过以后用来迁移
	Theme          string            `json:"theme"`              // "system"、"dark"、"light"
	Accounts       map[string]string `json:"accounts,omitempty"` // 后端 → 正在用的账号，没有就是默认那份
}
