import SwiftUI

/// 等用户处理的卡片。处理完收成一行。文案和 frontend/js/cards.js 一致。
struct CardView: View {
    var m: Message
    var job: Job?
    var inChat = true
    var near = false // 正上方就是它的回复，不再重复结果
    @Environment(Store.self) private var store
    @State private var busy = false

    private static let done: [String: [String: String]] = [
        "permission": ["yes": "已允许", "no": "已拒绝"], "question": ["yes": "已回答", "no": "没有回答"], "proposal": ["yes": "已写入通识", "no": "没有写入"],
        "skill": ["yes": "大家都能用了", "no": "没有共享"], "idea": ["yes": "交给它做了", "no": "不用了"], "newbot": ["yes": "建好了", "no": "没有新建"],
        "schedule": ["yes": "定好了", "no": "没有定"], "limit": ["yes": "已放行", "no": "已停在这里"], "timeout": ["yes": "接着做了", "no": "先放着"],
        "review": ["auto": "已合进来", "yes": "已通过", "no": "已打回", "merged": "已合并至", "dropped": "没有采用"],
    ]
    private static let label = ["permission": "需要你点头", "question": "想问你", "proposal": "想写进通识", "schedule": "想定时做", "skill": "想共享一个技能", "newbot": "想新建一个 bot",
                                "idea": "看了一圈，想到这个", "limit": "先停一下", "timeout": "没做完", "review": "等你验收"]

    private var c: Card { m.card ?? Card(status: "", title: "", detail: "", category: "", options: [], answer: "", soul: "", ask: "", tasks: []) }
    private var failed: Bool { c.category == "error" }

    var body: some View {
        if m.kind == "review", c.status == "auto" { landed }
        else if m.kind == "digest" { digest }
        else if c.status != "pending" { closed }
        else { open }
    }

    // ---- 处理完的 ----

    private var closed: some View {
        let yes = c.status == "yes"
        return HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: yes ? "checkmark" : "xmark").font(.caption.bold()).foregroundStyle(yes ? Color.good : .faint)
            VStack(alignment: .leading, spacing: 2) {
                Text((CardView.done[m.kind]?[c.status] ?? "已作废") + (c.answer.isEmpty || m.kind == "proposal" ? "" : "：" + c.answer)).foregroundStyle(Color.words)
                Text(job?.title ?? c.title).foregroundStyle(Color.faint).lineLimit(2)
            }
        }
        .font(.subheadline)
        .padding(.vertical, 4)
    }

    /// 直接合进来的：一行说清改了什么，后悔了点退回。
    private var landed: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: "checkmark").font(.caption.bold()).foregroundStyle(Color.good)
                Text("已合进来" + ((job?.fileCount ?? 0) > 0 ? "，改了 \(job!.fileCount) 个文件" : "")).foregroundStyle(Color.words)
            }
            Text(job?.title ?? c.title).foregroundStyle(Color.faint).lineLimit(2)
            Wrap(gap: 8) {
                ForEach(works, id: \.self) { f in
                    let name = f.split(separator: "/").last.map(String.init) ?? f
                    Button { Root.shared.sheet(WorkView(id: "t:\(job!.id):\(f)", name: name)) } label: { Label(name, systemImage: WorkKind.icon(name)) }.buttonStyle(Chip())
                }
                undo(job)
            }
        }
        .font(.subheadline)
        .padding(.vertical, 4)
    }

    @ViewBuilder private func undo(_ t: Job?) -> some View {
        if let t {
            if t.dropped { Text("已退回").font(.footnote).foregroundStyle(Color.faint) }
            else if t.trusted {
                Button("看改动") { Root.shared.sheet(ChangesView(task: t.id)) }.buttonStyle(Chip())
                Button("退回") { Actions.discard(t, store) }.buttonStyle(Chip()).disabled(t.merging)
            }
        }
    }

    /// 这次新做出来、能直接看的文件，最多列两个。
    private var works: [String] {
        guard let t = job, !t.dropped else { return [] }
        return Array(t.changes.flatMap(\.files).filter { f in
            guard f.status == "A" else { return false }
            let p = f.path.lowercased(), name = p.split(separator: "/").last.map(String.init) ?? p
            return ["html", "htm", "pdf", "png", "jpg", "jpeg", "svg", "gif", "webp", "csv", "tsv", "md"].contains((p as NSString).pathExtension) && !["readme.md", "changelog.md", "agents.md", "claude.md"].contains(name)
        }.map(\.path).prefix(2))
    }

    /// 放手期间的汇总：结果在最前面，替你定的和跳过的单独列出来。
    private var digest: some View {
        let tasks = c.tasks.compactMap(store.job)
        return frame(.asking, c.title) {
            MarkdownView(text: c.detail).font(.subheadline).foregroundStyle(Color.words)
            if !c.options.isEmpty {
                Text("要你知道的").font(.footnote.bold()).foregroundStyle(Color.muted)
                ForEach(c.options, id: \.self) { Text("• " + $0).font(.subheadline).foregroundStyle(Color.words) }
            }
            if !tasks.isEmpty {
                Text("合进来的 \(tasks.count) 件").font(.footnote.bold()).foregroundStyle(Color.muted)
                ForEach(tasks) { t in
                    VStack(alignment: .leading, spacing: 6) {
                        Text(t.title).font(.subheadline).foregroundStyle(Color.ink)
                        Wrap { Text("\(t.fileCount) 个文件").font(.footnote).foregroundStyle(Color.faint); undo(t) }
                    }
                }
            }
        }
    }

    // ---- 等着的 ----

    private var hue: Color {
        if failed { return .danger }
        switch m.kind {
        case "permission", "review", "limit", "timeout": return .alert
        case "idea": return .idea
        default: return .asking
        }
    }

    private func frame(_ hue: Color, _ tag: String, @ViewBuilder _ inside: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 6) {
                Circle().fill(hue).frame(width: 7, height: 7)
                Text(tag).font(.footnote.weight(.semibold)).foregroundStyle(hue)
                if !inChat { Text(store.name(m.sender)).font(.footnote).foregroundStyle(Color.faint) }
            }
            inside()
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.pop, in: .rect(cornerRadius: 18, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 18, style: .continuous).strokeBorder(hue.opacity(0.28)))
    }

    private var open: some View {
        frame(hue, failed ? "出错了" : CardView.label[m.kind] ?? "") {
            Text(m.kind == "proposal" ? "以后所有成员都会记得这条" : m.kind == "review" ? job?.title ?? c.title : c.title).font(.headline).foregroundStyle(Color.ink).fixedSize(horizontal: false, vertical: true)
            inside
            Wrap(gap: 8) { actions }.disabled(busy).padding(.top, 2)
        }
    }

    @ViewBuilder private var inside: some View {
        switch m.kind {
        case "permission": command(c.detail)
        case "question":
            if !c.options.isEmpty {
                VStack(spacing: 8) {
                    ForEach(c.options, id: \.self) { o in
                        Button { answer(true, o) } label: { Text(o).multilineTextAlignment(.leading).frame(maxWidth: .infinity, alignment: .leading).padding(.horizontal, 14).padding(.vertical, 11).background(Color.fill, in: .rect(cornerRadius: 12, style: .continuous)) }
                            .buttonStyle(.plain).font(.subheadline).foregroundStyle(Color.ink)
                    }
                }.disabled(busy)
            }
        case "proposal": Text(c.detail).font(.subheadline).foregroundStyle(Color.words)
        case "timeout" where failed: command(c.detail)
        case "review":
            if let t = job {
                Text([inChat ? "" : store.name(t.assignee), "任务 #\(t.num)", t.creator != "user" && t.creator != t.assignee ? store.name(t.creator) + "派的" : ""].filter { !$0.isEmpty }.joined(separator: " · ")).font(.footnote).foregroundStyle(Color.faint)
                if !t.result.isEmpty, !near { MarkdownView(text: t.result).font(.subheadline).foregroundStyle(Color.words) }
                ChangedView(t: t)
            }
        default:
            if !c.detail.isEmpty || m.kind == "skill" { Text(c.detail.isEmpty ? "没写什么时候用" : c.detail).font(.subheadline).foregroundStyle(Color.muted) }
            if m.kind == "schedule", let d = c.routine?.detail, !d.isEmpty { Text(d).font(.subheadline).foregroundStyle(Color.words) }
        }
    }

    private func command(_ s: String) -> some View {
        Text(s).font(.footnote.monospaced()).foregroundStyle(Color.words).frame(maxWidth: .infinity, alignment: .leading).padding(12)
            .background(Color.fill, in: .rect(cornerRadius: 12, style: .continuous))
    }

    private func pair(_ yes: String, _ no: String) -> some View {
        Group {
            Button(yes) { answer(true) }.buttonStyle(.primary)
            Button(no) { answer(false) }.buttonStyle(.soft)
        }
    }

    @ViewBuilder private var actions: some View {
        switch m.kind {
        case "permission":
            Button("允许这一次") { answer(true) }.buttonStyle(.primary)
            Button("拒绝") { Root.shared.write(WriteView(title: "拒绝", hint: "可以写一句原因或别的做法", action: "拒绝", danger: true, need: false) { await send(false, $0) }) }.buttonStyle(.soft)
        case "question":
            Button(c.options.isEmpty ? "写回答" : "自己写") { Root.shared.write(WriteView(title: c.title, hint: "写下你的回答", action: "回答") { await send(true, $0) }) }.buttonStyle(KKButton(kind: c.options.isEmpty ? .primary : .plain))
            Button("忽略") { answer(false) }.buttonStyle(.quiet)
        case "proposal":
            Button("写入") { answer(true, c.detail) }.buttonStyle(.primary)
            Button("改一改") { Root.shared.write(WriteView(title: "写进通识", hint: "以后所有成员都会记得这条", action: "写入", text: c.detail) { await send(true, $0) }) }.buttonStyle(.soft)
            Button("不用") { answer(false) }.buttonStyle(.soft)
        case "skill": pair("给大家用", "不用")
        case "idea":
            pair("交给它做", "不用")
            if !c.ask.isEmpty { Button("会怎么做") { Root.shared.sheet(ReadView(title: "会怎么做", text: c.ask), half: true) }.buttonStyle(.quiet) }
        case "newbot":
            pair(store.chat(m.chatId)?.isGroup == true ? "新建并拉进群" : "新建", "不用")
            Button("它的人格") { Root.shared.sheet(ReadView(title: "它的人格", text: c.soul), half: true) }.buttonStyle(.quiet)
        case "schedule": pair("就这么定", "不用")
        case "limit": pair("继续", "到此为止")
        case "timeout": pair(failed ? "重试" : "继续做", "先放着")
        case "review": if let t = job { ReviewButtons(t: t) }
        default: EmptyView()
        }
    }

    private func answer(_ yes: Bool, _ text: String = "") {
        Buzz.light()
        busy = true
        Task { _ = await send(yes, text); busy = false }
    }

    private func send(_ yes: Bool, _ text: String) async -> Bool { await store.act("answer", ["id": m.id, "yes": yes, "text": text]) }
}

/// 验收的几个按钮。卡片、任务、看改动三处都用，写好的逐行意见都会带上。
struct ReviewButtons: View {
    var t: Job
    @Environment(Store.self) private var store
    @State private var busy = false

    var body: some View {
        let n = store.notes[t.id]?.count ?? 0
        Group {
            Button(t.merging ? "正在合并…" : "通过") {
                if n > 0 { Root.shared.confirm("还有意见没发出去", "写了 \(n) 条意见。通过的话，这些意见会丢掉。", "还是通过", danger: true) { await approve() } } else { Task { await approve() } }
            }.buttonStyle(.primary)
            Button(n > 0 ? "打回（\(n) 条意见）" : "打回") {
                Root.shared.write(WriteView(title: "打回", hint: n > 0 ? "再总的说一句（可以不写）" : "哪里不行？会带着这句话接着改", action: n > 0 ? "打回，带上 \(n) 条意见" : "打回", danger: true, need: false) { await store.reject(t, $0) })
            }.buttonStyle(.soft)
            if !t.changes.isEmpty { Button("不要了") { Actions.discard(t, store) }.buttonStyle(.quiet) }
        }
        .disabled(busy || t.merging)
    }

    private func approve() async {
        Buzz.light()
        busy = true
        if await store.act("approveTask", ["id": t.id]) { store.notes[t.id] = nil }
        busy = false
    }
}

/// 灰底小按钮。
struct Chip: ButtonStyle {
    @Environment(\.isEnabled) private var on
    func makeBody(configuration c: Configuration) -> some View {
        c.label.font(.footnote.weight(.medium)).lineLimit(1).foregroundStyle(Color.accentText).padding(.horizontal, 12).frame(minHeight: 34)
            .background(Color.wash, in: .capsule).opacity(!on ? 0.4 : c.isPressed ? 0.6 : 1).contentShape(.capsule)
    }
}

/// 改了哪些文件，点一个看差异。
struct ChangedView: View {
    var t: Job
    var limit = 4

    var body: some View {
        let files = FileRef.all(t)
        if files.isEmpty {
            if t.changed, t.status == "review" { Text("没有记到文件改动，可以看过程确认。").font(.footnote).foregroundStyle(Color.muted) }
        } else {
            VStack(alignment: .leading, spacing: 0) {
                HStack {
                    Text("改了 \(t.fileCount) 个文件").foregroundStyle(Color.muted)
                    Spacer()
                    Count(add: files.reduce(0) { $0 + $1.file.add }, del: files.reduce(0) { $0 + $1.file.del })
                }.font(.footnote).padding(.bottom, 4)
                ForEach(files.prefix(limit)) { f in
                    Button { Root.shared.sheet(ChangesView(task: t.id, first: f.id)) } label: { FileLine(f: f).padding(.vertical, 7).contentShape(.rect) }.buttonStyle(.plain).disabled(!f.ready)
                }
                if t.fileCount > limit { Button("还有 \(t.fileCount - limit) 个") { Root.shared.sheet(ChangesView(task: t.id)) }.font(.footnote).foregroundStyle(Color.accentText).buttonStyle(.plain).padding(.vertical, 6) }
            }
            .padding(12)
            .background(Color.fill, in: .rect(cornerRadius: 12, style: .continuous))
        }
    }
}

/// 几轮改动里同一个文件可能出现几次，逐段列。
struct FileRef: Identifiable, Equatable {
    var index: Int
    var file: ChangedFile
    var ready: Bool
    var id: String { "\(index):" + file.path }
    static func all(_ t: Job) -> [FileRef] { t.changes.enumerated().flatMap { i, c in c.files.map { FileRef(index: i, file: $0, ready: !c.after.isEmpty) } } }
}

struct Count: View {
    var add: Int, del: Int
    var body: some View {
        HStack(spacing: 6) {
            if add > 0 { Text("+\(add)").foregroundStyle(Color.good) }
            if del > 0 { Text("−\(del)").foregroundStyle(Color.danger) }
        }.font(.caption.monospacedDigit())
    }
}

struct FileLine: View {
    var f: FileRef
    static let kinds = ["A": "新增", "M": "修改", "D": "删除", "R": "改名"]
    var body: some View {
        HStack(spacing: 8) {
            Circle().fill(["A": Color.good, "D": .danger, "R": .asking][f.file.status] ?? .accentText).frame(width: 6, height: 6)
            Text(f.file.path).font(.footnote).foregroundStyle(Color.words).lineLimit(1).truncationMode(.head)
            Spacer(minLength: 8)
            Count(add: f.file.add, del: f.file.del)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(FileLine.kinds[f.file.status] ?? "修改") \(f.file.path)，看差异")
    }
}
