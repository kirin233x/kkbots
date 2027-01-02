import SwiftUI

/// 一个会话里的任务和定时。
struct TasksView: View {
    var chat: String
    var open = ""
    @Environment(Store.self) private var store
    @State private var path: [String] = []
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let tasks = (store.state?.tasks ?? []).filter { $0.chatId == chat }.sorted { $0.num > $1.num }
        let routines = (store.state?.routines ?? []).filter { $0.chatId == chat }
        let states = Dictionary(tasks.map { ($0.id, store.status($0)) }, uniquingKeysWith: { a, _ in a })
        NavigationStack(path: $path) {
            List {
                if !routines.isEmpty { Section { ForEach(routines) { RoutineRow(r: $0) } } header: { head("定时", routines.count) } }
                ForEach([(Tone.ask, "等你"), (.run, "进行中"), (.plain, "待办"), (.ok, "完成")], id: \.1) { tone, name in
                    let list = tasks.filter { t in let s = states[t.id]!; return (s.key == "dropped" ? .ok : s.tone) == tone }
                    if !list.isEmpty { Section { ForEach(list) { row($0, states[$0.id]!) } } header: { head(name, list.count) } }
                }
            }
            .listStyle(.plain).scrollContentBackground(.hidden).background(Color.sheet)
            .overlay { if tasks.isEmpty, routines.isEmpty { Text("要花时间的事会出现在这里。").foregroundStyle(Color.faint) } }
            .animation(.snappy, value: tasks.map { $0.id + (states[$0.id]?.key ?? "") })
            .navigationTitle("任务").navigationBarTitleDisplayMode(.inline)
            .navigationDestination(for: String.self) { JobView(id: $0) }
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Menu {
                        Button("新建任务", systemImage: "plus") { Root.shared.sheet(NewTaskView(chat: chat)) }
                        Button("新建定时", systemImage: "clock") { Root.shared.sheet(RoutineEditor(chat: chat)) }
                    } label: { Image(systemName: "plus") }.accessibilityLabel("新建")
                }
                ToolbarItem(placement: .topBarTrailing) { Button("关闭") { dismiss() } }
            }
        }
        .onAppear { if !open.isEmpty, path.isEmpty, store.job(open) != nil { path = [open] } }
    }

    private func head(_ s: String, _ n: Int) -> some View {
        HStack(spacing: 6) { Text(s); Text("\(n)").foregroundStyle(Color.faint) }.font(.footnote.weight(.semibold)).foregroundStyle(Color.muted)
    }

    private func row(_ t: Job, _ s: JobState) -> some View {
        NavigationLink(value: t.id) {
            HStack(spacing: 12) {
                Mark(s: s)
                VStack(alignment: .leading, spacing: 3) {
                    Text(t.title).foregroundStyle(s.tone == .ok || s.key == "dropped" ? Color.muted : .ink).lineLimit(2)
                    HStack(spacing: 8) { Text(store.name(t.assignee)).foregroundStyle(Color.faint); Text(s.now ?? s.text).foregroundStyle(s.tone.color) }.font(.footnote).lineLimit(1)
                }
            }.padding(.vertical, 3)
        }
        .listRowBackground(Color.clear).listRowSeparatorTint(Color.hair)
    }
}

/// 一件任务的详情。
struct JobView: View {
    var id: String
    @Environment(Store.self) private var store
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ScrollView {
            if let t = store.job(id) { inside(t, store.status(t)).padding(18).frame(maxWidth: .infinity, alignment: .leading) }
            else { Text("这个任务已经删了。").foregroundStyle(Color.faint).padding(.top, 80) }
        }
        .background(Color.sheet)
        .navigationTitle(store.job(id).map { "#\($0.num)" } ?? "").navigationBarTitleDisplayMode(.inline)
    }

    @ViewBuilder private func inside(_ t: Job, _ s: JobState) -> some View {
        let live = store.state?.runs.contains { $0.taskId == t.id } ?? false
        let card = store.state?.cards.first { $0.taskId == t.id && $0.kind != "review" }
        VStack(alignment: .leading, spacing: 16) {
            Text(t.title).font(.title3.bold()).foregroundStyle(Color.ink)
            HStack(spacing: 10) {
                Face(bot: store.bot(t.assignee), size: 28, mood: s.busy ? "work" : "idle", live: s.busy)
                Text(store.name(t.assignee)).foregroundStyle(Color.muted)
                Mark(s: s)
                Text(s.now ?? s.text).foregroundStyle(s.tone.color).lineLimit(1)
            }.font(.subheadline)
            if !t.detail.isEmpty { Text(t.detail).font(.subheadline).foregroundStyle(Color.words) }
            if !t.note.isEmpty { Text(t.note).font(.subheadline).foregroundStyle(Color.muted) }
            if !t.result.isEmpty { MarkdownView(text: t.result).foregroundStyle(Color.words).textSelection(.enabled) }
            ChangedView(t: t, limit: 8)
            if let c = t.copy { Text("独立副本在 \(c.path)").font(.caption).foregroundStyle(Color.faint) }
            Wrap(gap: 8) {
                if t.status == "review" { ReviewButtons(t: t) }
                else if !live, t.status != "done", !t.changes.isEmpty { Button("不要了") { Actions.discard(t, store) }.buttonStyle(.quiet).disabled(t.merging) }
                if t.status == "done", t.trusted, !t.dropped, !t.changes.isEmpty { Button("退回") { Actions.discard(t, store) }.buttonStyle(.soft).disabled(t.merging) }
                if let card { Button("去处理") { Root.shared.open(chat: t.chatId, message: (card.id, card.seq)) }.buttonStyle(.primary) }
                if !live, t.status == "todo" || t.status == "waiting" {
                    if card == nil { Button("开始") { act("startTask") }.buttonStyle(.soft) }
                    Button("标为完成") { act("approveTask") }.buttonStyle(.soft)
                }
                if live { Button("停止") { act("stopTask") }.buttonStyle(.soft) }
            }
            ForEach(Array(t.merged.enumerated()), id: \.offset) { _, old in
                DisclosureGroup {
                    VStack(alignment: .leading, spacing: 8) {
                        Text("\(old.creator == "user" ? "你" : store.name(old.creator)) · \(Status.stamp(old.created))").font(.caption).foregroundStyle(Color.faint)
                        if !old.detail.isEmpty { Text(old.detail) }
                        if !old.note.isEmpty { Text(old.note) }
                        if !old.result.isEmpty { MarkdownView(text: old.result) }
                        if !old.lastRun.isEmpty { Button("看原执行过程") { Root.shared.sheet(LogView(run: old.lastRun)) }.foregroundStyle(Color.accentText) }
                    }.font(.subheadline).foregroundStyle(Color.words).frame(maxWidth: .infinity, alignment: .leading).padding(.top, 8)
                } label: { Text("\(old.num > 0 ? "已合并 #\(old.num)" : "补充结果") · \(old.title)").font(.subheadline).foregroundStyle(Color.muted).lineLimit(1) }
            }
            HStack {
                Text("\(t.creator == "user" ? "你" : store.name(t.creator))建于 \(Status.stamp(t.created))").font(.footnote).foregroundStyle(Color.faint)
                Spacer()
                if !t.lastRun.isEmpty { Button("过程") { Root.shared.sheet(LogView(run: t.lastRun)) }.buttonStyle(.quiet) }
                Button("删除") { Root.shared.confirm("删除任务", "删除「\(t.title)」？聊天记录保留。", "删除", danger: true) { if await store.act("deleteTask", ["id": t.id]) { dismiss() } } }.buttonStyle(.quiet)
            }
        }
    }

    private func act(_ m: String) {
        Buzz.light()
        Task { await store.act(m, ["id": id]) }
    }
}

struct NewTaskView: View {
    var chat: String
    @Environment(Store.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var title = ""
    @State private var detail = ""
    @State private var who = ""
    @State private var busy = false
    @FocusState private var typing: Bool

    var body: some View {
        NavigationStack {
            Form {
                Section { TextField("要做什么", text: $title, axis: .vertical).focused($typing); TextField("说明和验收标准（选填）", text: $detail, axis: .vertical).lineLimit(3 ... 8) }
                Section { WhoPicker(chat: chat, who: $who) }
            }
            .navigationTitle("新建任务").navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("开工") {
                        busy = true
                        Task {
                            struct Out: Decodable, Sendable { var num: Int?; var existing: Bool? }
                            let out: Out? = await store.get("createTask", ["chatId": chat, "title": title, "detail": detail, "assignee": who])
                            busy = false
                            guard let out else { return }
                            if out.existing == true { store.say("已经有同样的任务 #\(out.num ?? 0)，没有重复建") }
                            dismiss()
                        }
                    }.disabled(busy || title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
        }
        .onAppear { let c = store.chat(chat); who = c.map { $0.leader.isEmpty ? $0.members.first ?? "" : $0.leader } ?? ""; typing = true }
    }
}

/// 交给谁。只有一个成员时不用选。
struct WhoPicker: View {
    var chat: String
    @Binding var who: String
    @Environment(Store.self) private var store
    var body: some View {
        Picker("交给", selection: $who) { ForEach((store.chat(chat)?.members ?? []).compactMap(store.bot)) { Text($0.name).tag($0.id) } }
    }
}

// ---- 定时 ----

struct RoutineRow: View {
    var r: Routine
    @Environment(Store.self) private var store

    var body: some View {
        HStack(spacing: 12) {
            Button { Root.shared.sheet(RoutineEditor(chat: r.chatId, old: r)) } label: {
                HStack(spacing: 12) {
                    Image(systemName: "clock").foregroundStyle(r.on ? Color.accentText : .faint).frame(width: 20)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(r.title).foregroundStyle(r.on ? Color.ink : .muted).lineLimit(1)
                        Text([Status.when(r), store.bot(r.botId)?.name ?? "没有执行者", r.on && r.next.real != nil ? "下次 " + Status.stamp(r.next) : ""].filter { !$0.isEmpty }.joined(separator: " · ")).font(.footnote).foregroundStyle(Color.faint).lineLimit(2)
                    }
                    Spacer(minLength: 0)
                }.contentShape(.rect)
            }.buttonStyle(.plain)
            Toggle("定时「\(r.title)」", isOn: Binding(get: { r.on }, set: { on in Task { await store.act("switchRoutine", ["id": r.id, "yes": on]) } })).labelsHidden()
        }
        .listRowBackground(Color.clear).listRowSeparatorTint(Color.hair)
    }
}

struct RoutineEditor: View {
    var chat: String
    var old: Routine?
    @Environment(Store.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var title = ""
    @State private var detail = ""
    @State private var who = ""
    @State private var mode = "day"
    @State private var days: Set<Int> = []
    @State private var at = Date()
    @State private var date = Date().addingTimeInterval(86400)
    @State private var every = 3
    @State private var busy = false
    private static let week = [(1, "一"), (2, "二"), (3, "三"), (4, "四"), (5, "五"), (6, "六"), (0, "日")]

    var body: some View {
        NavigationStack {
            Form {
                Section { TextField("到点要做什么", text: $title, axis: .vertical); TextField("具体要求：看哪里、写成什么样、发给谁（选填）", text: $detail, axis: .vertical).lineLimit(3 ... 8) }
                Section {
                    WhoPicker(chat: chat, who: $who)
                    Picker("什么时候", selection: $mode) { Text("每天").tag("day"); Text("工作日").tag("work"); Text("每周").tag("week"); Text("每隔几小时").tag("hours"); Text("只做一次").tag("once") }
                    if mode == "week" {
                        HStack(spacing: 6) {
                            ForEach(RoutineEditor.week, id: \.0) { d, name in
                                let on = days.contains(d)
                                Button(name) { if on { days.remove(d) } else { days.insert(d) } }.buttonStyle(.plain).font(.subheadline.weight(.medium))
                                    .frame(maxWidth: .infinity, minHeight: 36).foregroundStyle(on ? Color.white : .muted).background(on ? Color.accent : .fill, in: .circle)
                                    .accessibilityLabel("周" + name).accessibilityAddTraits(on ? .isSelected : [])
                            }
                        }
                    }
                    if mode == "once" { DatePicker("日期", selection: $date, in: Date()..., displayedComponents: .date) }
                    if mode == "hours" { Stepper("每 \(every) 小时", value: $every, in: 1 ... 168) } else { DatePicker("时间", selection: $at, displayedComponents: .hourAndMinute) }
                } footer: { Text("电脑上的应用开着才会做，关掉窗口没关系。错过了，12 小时内打开会补一次。") }
                if let old {
                    Section {
                        Button("现在做一次") { Task { if await store.act("runRoutine", ["id": old.id]) { store.say("开始做了", good: true); dismiss() } } }
                        Button("删除", role: .destructive) { Root.shared.confirm("删除定时", "删除「\(old.title)」？已经做过的任务保留。", "删除", danger: true) { if await store.act("deleteRoutine", ["id": old.id]) { dismiss() } } }
                    }
                }
            }
            .navigationTitle(old == nil ? "新建定时" : "修改定时").navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) { Button("保存", action: save).disabled(busy || title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || mode == "week" && days.isEmpty) }
            }
        }
        .onAppear(perform: load)
    }

    private func load() {
        let c = store.chat(chat)
        who = old?.botId ?? c.map { $0.leader.isEmpty ? $0.members.first ?? "" : $0.leader } ?? ""
        let hm = (old.map(\.time).flatMap { $0.isEmpty ? nil : $0 } ?? "09:00").split(separator: ":").compactMap { Int($0) }
        at = Calendar.current.date(bySettingHour: hm.first ?? 9, minute: hm.last ?? 0, second: 0, of: Date()) ?? Date()
        guard let old else { return }
        (title, detail, days, every) = (old.title, old.detail, Set(old.days), max(1, old.every == 0 ? 3 : old.every))
        mode = old.every > 0 ? "hours" : !old.date.isEmpty ? "once" : old.days.isEmpty || old.days.count == 7 ? "day" : days == [1, 2, 3, 4, 5] ? "work" : "week"
        let p = old.date.split(separator: "-").compactMap { Int($0) }
        if p.count == 3, let d = Calendar.current.date(from: DateComponents(year: p[0], month: p[1], day: p[2])) { date = max(d, Date()) }
    }

    private func save() {
        func two(_ n: Int) -> String { n < 10 ? "0\(n)" : "\(n)" }
        let t = Calendar.current.dateComponents([.hour, .minute], from: at), d = Calendar.current.dateComponents([.year, .month, .day], from: date)
        var plan: [String: Any] = ["id": old?.id ?? "", "chatId": chat, "botId": who, "title": title.trimmingCharacters(in: .whitespacesAndNewlines), "detail": detail]
        if mode == "hours" { plan["every"] = every } else {
            plan["time"] = "\(two(t.hour ?? 9)):\(two(t.minute ?? 0))"
            if mode == "once" { plan["date"] = "\(d.year ?? 0)-\(two(d.month ?? 1))-\(two(d.day ?? 1))" } else { plan["days"] = mode == "work" ? [1, 2, 3, 4, 5] : mode == "week" ? days.sorted() : [] }
        }
        busy = true
        Task {
            let ok = await store.act("saveRoutine", ["routine": plan])
            busy = false
            if ok { store.say(old == nil ? "定好了" : "已保存", good: true); dismiss() }
        }
    }
}

// ---- 看改动 ----

struct ChangesView: View {
    var task: String
    var first = ""
    @Environment(Store.self) private var store
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let t = store.job(task), files = t.map { FileRef.all($0).filter(\.ready) } ?? []
        NavigationStack {
            Group {
                if let t, !files.isEmpty { Files(t: t, files: files, first: first) } else { Text("这次的改动已经处理完了。").foregroundStyle(Color.faint).frame(maxWidth: .infinity, maxHeight: .infinity) }
            }
            .background(Color.sheet)
            .navigationTitle(t?.title ?? "改了什么").navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .topBarTrailing) { Button("关闭") { dismiss() } } }
        }
    }

    private struct Files: View {
        var t: Job
        var files: [FileRef]
        @State var first: String
        @Environment(Store.self) private var store

        var body: some View {
            let f = files.first { $0.id == first } ?? files[0], can = t.status == "review", notes = store.notes[t.id] ?? []
            VStack(spacing: 0) {
                if files.count > 1 {
                    Menu {
                        ForEach(files) { x in Button { first = x.id } label: { Label("\(x.file.path)  +\(x.file.add) −\(x.file.del)", systemImage: x == f ? "checkmark" : notes.contains { $0.key == x.id } ? "text.bubble" : "") } }
                    } label: {
                        HStack { FileLine(f: f); Image(systemName: "chevron.up.chevron.down").font(.caption).foregroundStyle(Color.faint) }.padding(.horizontal, 16).frame(height: 44).contentShape(.rect)
                    }
                } else { FileLine(f: f).padding(.horizontal, 16).frame(height: 44) }
                Rectangle().fill(Color.hair).frame(height: 0.5)
                PatchView(t: t, f: f, can: can).id(f.id + (t.changes.indices.contains(f.index) ? t.changes[f.index].after : ""))
                Rectangle().fill(Color.hair).frame(height: 0.5)
                VStack(alignment: .leading, spacing: 8) {
                    Text((can && notes.isEmpty ? "点一行写意见 · " : "") + (t.copy != nil ? "在独立副本里，通过后合进你的目录" : "已经改在你的目录里")).font(.caption).foregroundStyle(Color.faint)
                    Wrap(gap: 8) {
                        if can { ReviewButtons(t: t) } else if !t.dropped { Button("退回") { Actions.discard(t, store) }.buttonStyle(.soft).disabled(t.merging) }
                    }
                }.padding(.horizontal, 16).padding(.vertical, 10).frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }
}

/// 一个文件的差异。
private struct PatchView: View {
    var t: Job
    var f: FileRef
    var can: Bool
    @Environment(Store.self) private var store
    @State private var lines: [Line]?
    @State private var failed = false

    struct Line: Identifiable {
        enum Kind { case same, add, del, gap }
        var id: Int
        var kind: Kind
        var old: Int?
        var new: Int?
        var text: String
    }

    var body: some View {
        Group {
            if failed { blank("读不出来。") }
            else if f.file.binary { blank("不是文字文件，没法逐行比较。") }
            else if let lines {
                if lines.isEmpty { blank(f.file.status == "R" ? "只改了名字，内容没变。" : "内容没有变化。") } else { page(lines) }
            } else { ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity) }
        }
        .task {
            guard !f.file.binary else { return }
            let p: Patch? = await store.get("diff", ["id": t.id, "before": f.index, "file": f.file.path])
            if let p { lines = PatchView.parse(p.text) } else { failed = true }
        }
    }

    private func blank(_ s: String) -> some View { Text(s).foregroundStyle(Color.faint).frame(maxWidth: .infinity, maxHeight: .infinity) }

    // 长行自动折行。手机上左右来回拖着看代码更累。
    private func page(_ lines: [Line]) -> some View {
        let notes = (store.notes[t.id] ?? []).filter { $0.key == f.id }
        return ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(lines) { l in
                    row(l).contentShape(.rect).onTapGesture { if can, l.kind != .gap { note(l, nil) } }
                    ForEach(notes.filter { $0.old == (l.kind == .del) && $0.line == (l.kind == .del ? l.old : l.new) && l.kind != .gap }) { n in
                        HStack(alignment: .top) {
                            Button { note(l, n) } label: { Text(n.text).font(.subheadline).foregroundStyle(Color.ink).frame(maxWidth: .infinity, alignment: .leading) }.buttonStyle(.plain)
                            Button { store.notes[t.id]?.removeAll { $0.id == n.id } } label: { Image(systemName: "xmark").font(.caption).foregroundStyle(Color.faint).frame(width: 32, height: 28) }.accessibilityLabel("删掉这条意见")
                        }
                        .padding(12).background(Color.wash, in: .rect(cornerRadius: 12, style: .continuous)).padding(.horizontal, 12).padding(.vertical, 6)
                    }
                }
            }.padding(.vertical, 8)
        }
    }

    private func row(_ l: Line) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            if l.kind == .gap { Text(l.text.isEmpty ? "⋯" : l.text).foregroundStyle(Color.faint).padding(.vertical, 6) }
            else {
                Text((l.kind == .del ? l.old : l.new).map(String.init) ?? "").foregroundStyle(Color.faint).frame(width: 34, alignment: .trailing)
                Text(l.kind == .add ? "+" : l.kind == .del ? "−" : " ").foregroundStyle(l.kind == .add ? Color.good : .danger)
                Text(l.text.isEmpty ? " " : l.text).foregroundStyle(Color.words).frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .font(.caption.monospaced())
        .padding(.horizontal, 10).padding(.vertical, 1.5)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(l.kind == .add ? Color.good.opacity(0.12) : l.kind == .del ? Color.danger.opacity(0.1) : l.kind == .gap ? .fill : .clear)
    }

    private func note(_ l: Line, _ old: Store.Note?) {
        let del = l.kind == .del
        var n = old ?? Store.Note(key: f.id, path: f.file.path, old: del, line: (del ? l.old : l.new) ?? 0, code: l.text, text: "")
        Root.shared.write(WriteView(title: n.at, hint: "这里哪不对、想怎么改", action: "记下", text: n.text) { s in
            n.text = s
            var list = store.notes[t.id] ?? []
            if let i = list.firstIndex(where: { $0.id == n.id }) { list[i] = n } else { list.append(n) }
            store.notes[t.id] = list
            return true
        })
    }

    private static let head = try! NSRegularExpression(pattern: #"^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@ ?(.*)"#)

    /// 把差异拆成行，带上行号。
    static func parse(_ text: String) -> [Line] {
        var out: [Line] = [], a = 0, b = 0
        func put(_ k: Line.Kind, _ o: Int?, _ n: Int?, _ s: String) { out.append(Line(id: out.count, kind: k, old: o, new: n, text: s)) }
        for l in text.components(separatedBy: "\n") {
            let s = l as NSString
            if let m = head.firstMatch(in: l, range: NSRange(location: 0, length: s.length)) {
                a = Int(s.substring(with: m.range(at: 1))) ?? 1
                b = Int(s.substring(with: m.range(at: 2))) ?? 1
                if !out.isEmpty || a > 1 || b > 1 { put(.gap, nil, nil, s.substring(with: m.range(at: 3))) }
            } else if l.hasPrefix("+") { put(.add, nil, b, String(l.dropFirst())); b += 1 }
            else if l.hasPrefix("-") { put(.del, a, nil, String(l.dropFirst())); a += 1 }
            else if l.hasPrefix(" ") { put(.same, a, b, String(l.dropFirst())); a += 1; b += 1 }
            else if !l.isEmpty, !l.hasPrefix("\\") { put(.gap, nil, nil, l) }
        }
        return out
    }
}
