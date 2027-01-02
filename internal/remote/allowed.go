package remote

// Allowed 是手机能做的事。手机丢了，捡到的人最多能聊天派活，改不了工作目录、账号和授权。
// 没写在这里的都不行；新加接口时要在这里或 Denied 里表态，测试会查。
var Allowed = set(
	"state", "messages", "search", "since", "skillsFor", "send", "upload", "works", "openWork", "stop", "read",
	"newChat", "renameChat", "pinChat", "moveChat", "newTopic", "setTrust", "answer",
	"createTask", "approveTask", "rejectTask", "discardTask", "diff", "startTask", "stopTask", "deleteTask",
	"saveRoutine", "switchRoutine", "deleteRoutine", "runRoutine",
	"botFiles", "catalog", "common", "sharedSkills", "skill", "look", "quota", "usage", "logs",
)

// Denied 是只能在电脑上做的。
var Denied = set(
	"allowAlways", "removeAllow", "saveSettings", "pairPhone", "stopPairing", "phones", "removePhone", "stayAwake", "savePush", "dropPush", "testPush", "here",
	"createBot", "updateBot", "deleteBot", "inspectBot", "importBot", "exportBot", "templates", "saveBotFile", "saveCommon",
	"saveGroup", "deleteGroup", "deleteChat", "clearGroupHistory", "saveFolder", "deleteFolder",
	"saveSkill", "deleteSkill", "shareSkill", "setLook", "tidy", "undoTidy",
	"accounts", "saveAccount", "useAccount", "deleteAccount", "login", "loginCode", "cancelLogin",
	"listen", "hush", "voice", "openFile", "launchWork", "pickDirectory", "reveal",
)

func set(names ...string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out
}
