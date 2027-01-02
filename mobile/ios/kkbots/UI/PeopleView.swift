import SwiftUI

// 成员：会话详情、单个 bot 的资料、群里谁在忙。

struct InfoView: View {
    var chat: String
    @Environment(Store.self) private var store

    var body: some View {
        if let c = store.chat(chat) {
            if c.isGroup { group(c) } else { BotView(id: c.members.first ?? "") }
        }
    }

    private func group(_ c: Chat) -> some View {
        Page(title: c.name) {
            List {
                Section {
                    ForEach(c.members.compactMap(store.bot)) { b in
                        Button { Root.shared.sheet(BotView(id: b.id)) } label: {
                            HStack(spacing: 12) {
                                Face(bot: b, size: 40, mood: store.mood(b.id), live: true)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(b.name).font(.body.weight(.medium)).foregroundStyle(Color.ink)
                                    Text((b.id == c.leader ? "牵头 · " : "") + b.intro).font(.footnote).foregroundStyle(Color.muted).lineLimit(2)
                                }
                                Spacer(minLength: 0)
                                Image(systemName: "chevron.right").font(.footnote).foregroundStyle(Color.faint)
                            }.contentShape(.rect)
                        }
                    }
                } footer: { Text("不点名时由牵头的回答；@名字 找某一个，@所有人 每个都回答。") }
                Section {
                    LinkRow("工作动态") { Root.shared.sheet(ActivityView(chat: chat), half: true) }
                    LinkRow("任务") { Root.shared.sheet(TasksView(chat: chat)) }
                    LinkRow("这里的成果") { Root.shared.sheet(WorksView(chat: chat)) }
                }
            }
            .buttonStyle(.borderless).scrollContentBackground(.hidden).background(Color.canvas)
        }
    }
}

struct LinkRow: View {
    var title: String
    var more: String
    var go: () -> Void
    init(_ title: String, _ more: String = "", go: @escaping () -> Void) { self.title = title; self.more = more; self.go = go }

    var body: some View {
        Button(action: go) {
            HStack {
                Text(title).foregroundStyle(Color.ink)
                Spacer()
                Text(more).foregroundStyle(Color.faint)
                Image(systemName: "chevron.right").font(.footnote).foregroundStyle(Color.faint)
            }.contentShape(.rect)
        }
    }
}

/// 一个 bot 的资料。只能看，改在电脑上。
struct BotView: View {
    var id: String
    @Environment(Store.self) private var store
    @State private var files: BotFiles?
    @State private var model = ""

    private struct Catalog: Decodable, Sendable {
        struct Model: Decodable, Sendable { var id: String?; var name: String? }
        var models: [Model]?
    }

    var body: some View {
        if let b = store.bot(id) {
            Page(title: b.name) {
                List {
                    Section {
                        VStack(spacing: 10) {
                            Face(bot: b, size: 92, mood: store.mood(id), live: true)
                            Text(b.intro).font(.subheadline).foregroundStyle(Color.muted).multilineTextAlignment(.center)
                        }.frame(maxWidth: .infinity).listRowBackground(Color.clear)
                    }
                    Section {
                        LinkRow("人格") { Root.shared.sheet(ReadView(title: "人格", text: files?.soul.isEmpty == false ? files!.soul : "还没写")) }
                        LinkRow("记忆", memory) {
                            Root.shared.sheet(ReadView(title: "记忆", text: files?.memory.isEmpty == false ? files!.memory : "还没有记下什么"))
                        }
                        LinkRow("成果") { Root.shared.sheet(WorksView(bot: id)) }
                    }
                    if let s = files?.skills, !s.isEmpty {
                        Section("技能") {
                            ForEach(s) { k in
                                Button { Task { await open(k) } } label: {
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(k.name).foregroundStyle(Color.ink)
                                        Text(k.summary.isEmpty ? "没写什么时候用" : k.summary).font(.footnote).foregroundStyle(Color.muted).lineLimit(2)
                                    }.frame(maxWidth: .infinity, alignment: .leading).contentShape(.rect)
                                }
                            }
                        }
                    }
                    Section {
                        HStack { Text("后端"); Spacer(); Text(brain(b)).foregroundStyle(Color.muted).multilineTextAlignment(.trailing) }
                        VStack(alignment: .leading, spacing: 4) { Text("工作目录"); Text(b.workdir).font(.footnote.monospaced()).foregroundStyle(Color.muted).textSelection(.enabled) }
                    } footer: { Text("要改在电脑上。") }
                }
                .buttonStyle(.borderless).foregroundStyle(Color.ink).scrollContentBackground(.hidden).background(Color.canvas)
            }
            .task {
                files = await store.get("botFiles", ["id": id])
                if !b.model.isEmpty, let api = store.api, let c: Catalog = try? await api.call("catalog", ["id": b.backend]) { model = c.models?.first { $0.id == b.model }?.name ?? "" }
            }
        }
    }

    private var memory: String {
        guard let m = files?.memory else { return "" }
        let n = m.components(separatedBy: "\n").map { $0.trimmingCharacters(in: .whitespaces) }.filter { $0.hasPrefix("-") || $0.hasPrefix("*") }.count
        return n > 0 ? "\(n) 条" : m.isEmpty ? "还没有" : ""
    }

    private func brain(_ b: Bot) -> String {
        let effort = ["none": "不想", "off": "不想", "minimal": "极少", "low": "低", "medium": "中", "high": "高", "xhigh": "很高", "max": "最高", "ultra": "极限", "persistent": "不停"][b.effort] ?? b.effort
        return [store.state?.backends.first { $0.id == b.backend }?.name ?? b.backend, model.isEmpty ? b.model : model, b.effort.isEmpty ? "" : "思考" + effort].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private func open(_ k: Skill) async {
        guard let w: Words = await store.get("skill", ["id": id, "name": k.name]) else { return }
        Root.shared.sheet(ReadView(title: k.name, text: w.text.replacingOccurrences(of: #"^---[\s\S]*?\n---\n"#, with: "", options: .regularExpression)))
    }
}

// ---- 工作动态 ----

struct ActivityView: View {
    var chat: String
    @Environment(Store.self) private var store

    var body: some View {
        Page(title: "工作动态") {
            TimelineView(.periodic(from: .now, by: 1)) { at in
                if let c = store.chat(chat) { inside(store.activity(c), at.date) }
            }
        }
    }

    private func inside(_ a: Activity, _ now: Date) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                if !store.online { Label("没连上电脑，下面是断开前的样子", systemImage: "wifi.slash").font(.subheadline).foregroundStyle(Color.alert) }
                if a.people.isEmpty { Text("当前没有进行中的工作").foregroundStyle(Color.faint).frame(maxWidth: .infinity).padding(.top, 60) }
                else { Text(a.title).font(.headline).foregroundStyle(Color.ink).lineLimit(3) }
                ForEach(a.people) { p in
                    Button { go(p) } label: {
                        HStack(alignment: .top, spacing: 12) {
                            Face(bot: store.bot(p.id), size: 36, mood: p.card != nil ? "wait" : p.tone == .run ? "work" : "idle", live: true)
                            VStack(alignment: .leading, spacing: 3) {
                                HStack { Text(store.name(p.id)).font(.subheadline.weight(.semibold)).foregroundStyle(Color.ink); Spacer(); Text(p.label).font(.footnote).foregroundStyle(p.tone.color) }
                                if !p.note.isEmpty { Text(p.note).font(.footnote).foregroundStyle(Color.muted) }
                                if let t = timing(p, now) { Text(t).font(.caption.monospacedDigit()).foregroundStyle(Color.faint) }
                            }
                        }
                        .padding(14).background(Color.fill, in: .rect(cornerRadius: 16, style: .continuous)).contentShape(.rect)
                    }.buttonStyle(.plain)
                }
                if !a.history.isEmpty {
                    Text("活动记录").font(.footnote.weight(.semibold)).foregroundStyle(Color.muted).padding(.top, 8)
                    ForEach(a.history) { h in
                        HStack { Text(h.text).foregroundStyle(Color.words); Spacer(); Text(h.at, format: .dateTime.hour().minute().second()).monospacedDigit().foregroundStyle(Color.faint) }.font(.footnote)
                    }
                }
            }.padding(18)
        }
    }

    private func timing(_ p: Activity.Person, _ now: Date) -> String? {
        guard let from = p.since.real else { return nil }
        if p.card != nil { return "已等待 " + Status.duration(now.timeIntervalSince(p.last.real ?? from)) }
        if p.tone == .ok || p.label == "已停止" || p.label == "执行中断" { return "用时 " + Status.duration((p.last.real ?? now).timeIntervalSince(from)) }
        if p.label == "等待启动" { return "已等待 " + Status.duration(now.timeIntervalSince(from)) }
        let ago = now.timeIntervalSince(p.last.real ?? from)
        return "已用 " + Status.duration(now.timeIntervalSince(from)) + " · " + (ago < 2 ? "刚刚更新" : "最近进展 " + Status.duration(ago) + "前")
    }

    private func go(_ p: Activity.Person) {
        if let k = p.card { Root.shared.open(chat: chat, message: (k.id, k.seq)) }
        else if !p.taskId.isEmpty { Root.shared.sheet(TasksView(chat: chat, open: p.taskId)) }
        else if !p.runId.isEmpty { Root.shared.sheet(LogView(run: p.runId)) }
    }
}
