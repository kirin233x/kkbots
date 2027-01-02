// iPhone 应用里不带界面的那部分，对着真的连接程序和演示电脑跑一遍。由 native.js 开起来。
import Foundation

var bad = 0
@MainActor func check(_ what: String, _ v: Bool) { print(v ? "  ✓" : "  ✗", what); if !v { bad += 1 } }
@MainActor func until(_ what: String, _ f: @MainActor () -> Bool) async { for _ in 0..<150 { if f() { check(what, true); return }; try? await Task.sleep(for: .milliseconds(100)) }; check(what, false) }
@MainActor func words() {
    let b = Markdown.parse("# 标题\n你好 **粗 @开发** 和 `a*b`\n第二行\n\n- 一\n  - 里面\n- [x] 做了\n\n|a|b|\n|-|-|\n|1|2|\n```go\nx := 1\n```\n> 引\n---", names: ["开发"])
    check("拆出 7 段", b.count == 7)
    check("点名在粗体里也认得", b[1] == .para([.text("你好 "), .bold([.text("粗 "), .mention("开发")]), .text(" 和 "), .code("a*b"), .br, .text("第二行")]))
    if case let .list(ordered, _, items) = b[2] { check("列表套一层、勾认得", !ordered && items.count == 2 && items[0].inside.count == 1 && items[1].checked == true) } else { check("列表", false) }
    check("邮箱不是点名", Markdown.mentions("a@开发", ["开发"]) == [.text("a@开发")])
    check("没写完的星号补上、刚开头的藏着", Markdown.mend("说 **重点") == "说 **重点**" && Markdown.mend("说 **") == "说 " && Markdown.mend("一\n- ") == "一\n")
    check("一半的表格先不画", Markdown.mend("前\n\n|a|b|") == "前\n\n")
    check("CSV 引号里的逗号和换行不拆", Sheet.rows("a,b\r\n\"1,\"\"2\n3\",4\n") == [["a", "b"], ["1,\"2\n3", "4"]])
    check("时间", Clock.parse("2027-01-02T14:09:05.5+08:00") == Date(timeIntervalSince1970: 1_798_870_145.5) && Clock.parse("0001-01-01T00:00:00Z") == nil)
    check("定时怎么说", Status.when(Routine(id: "", chatId: "", botId: "", title: "", detail: "", time: "09:00", days: [5, 1, 2, 3, 4], date: "", every: 0, on: true)) == "工作日 09:00")
    check("命令行不露出来", Status.plain("运行命令 \"$KKBOTS_BIN\" tool create_task '{}'") == "在派活" && Status.plain("运行命令 ls") == "正在执行命令")
}

@MainActor func go() async {
    words()
    let s = Store()
    await s.start(Api(link: CommandLine.arguments[1])!)
    check("连上并取到状态 \(s.phase)", s.phase == .ready)
    guard let g = s.state?.chats.first(where: { $0.isGroup }), let dm = s.state?.chats.first(where: { !$0.isGroup }) else { return }
    s.open = g.id
    await until("取好聊天") { s.messages[g.id] != nil }
    s.setDraft("@开发 做个报告", for: g.id); await s.send(g.id)
    await until("做完了") { s.messages[g.id]!.contains { $0.card?.status == "auto" } && s.state!.runs.isEmpty }
    check("没有流留着", s.streams.isEmpty)
    await s.attach("要求.txt", Data("第一条".utf8), to: g.id)
    check("附件传好", s.trays[g.id]?.first?.file != nil)
    s.quote(s.messages[g.id]!.last { $0.kind == "text" }!)
    s.setDraft("@开发 看附件", for: g.id); await s.send(g.id)
    await until("收到附件") { s.messages[g.id]!.contains { $0.text.contains("收到 1 个附件") } }
    check("引用带上了", s.messages[g.id]!.last { $0.isMine }?.quote.isEmpty == false)
    s.setDraft("@开发 来个慢活", for: g.id); await s.send(g.id)
    await until("顶上说它在忙") { s.activity(g).caption == "1 人执行中" && s.activity(g).people.first?.tone == .run }
    await s.act("stop", ["chatId": g.id])
    await until("停下来") { s.state!.runs.isEmpty }
    s.setDraft("@开发 推送一下", for: g.id); await s.send(g.id)
    await until("等点头") { s.waiting.contains { $0.kind == "permission" } }
    await s.act("answer", ["id": s.waiting[0].id, "yes": true, "text": ""])
    await until("点头后接着做") { s.waiting.isEmpty && s.state!.runs.isEmpty }
    check("已读", s.chat(g.id)!.readSeq == s.chat(g.id)!.lastSeq)
    let bad = await s.act("saveSettings", ["settings": [:]])
    check("改设置被挡：\(s.toast?.text ?? "")", !bad)
    let w: [Work]? = await s.get("works", ["chatId": g.id]); check("成果 \(w?.map(\.name) ?? [])", w?.isEmpty == false)
    if let id = w?.first(where: { $0.kind == "page" })?.id, let o: Opened = await s.get("openWork", ["id": id]) { let d = try? await s.api!.file(o.url); check("成果打得开 \(o.url.prefix(12)) \(d?.count ?? 0)", (d?.count ?? 0) > 0) }
    if let t = s.state!.tasks.first(where: { !$0.changes.isEmpty }) { let p: Patch? = await s.get("diff", ["id": t.id, "before": 0, "file": t.changes[0].files[0].path]); check("看改动", p?.text.contains("@@") == true); check("任务状态", s.status(t).key == "done") }
    let f: BotFiles? = await s.get("botFiles", ["id": dm.members[0]]); check("人格", f?.soul.isEmpty == false)
    let h: [Hit]? = await s.get("search", ["text": "附件"]); check("搜到 \(h?.count ?? 0)", h?.isEmpty == false)
    let k: [Skill]? = await s.get("skillsFor", ["chatId": g.id, "text": "/"]); check("技能 \(k?.count ?? -1)", k != nil)
    await s.act("createTask", ["chatId": g.id, "title": "试试", "detail": "", "assignee": dm.members[0]])
    print("KILL"); fflush(stdout)
    await until("断了会说") { s.late }
    await until("回来自己连上") { s.online && s.phase == .ready }
    print("REMOVE"); fflush(stdout)
    await until("电脑上断开，马上知道") { s.phase == .unpaired }
}
setvbuf(stdout, nil, _IONBF, 0)
await go()
exit(bad > 0 ? 1 : 0)
