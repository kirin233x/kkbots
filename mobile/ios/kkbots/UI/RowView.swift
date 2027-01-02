import SwiftUI

/// 聊天里的一行。shown 是正在一个个放出来时放到第几个字。
/// 高度只能由传进来的东西决定，里面不要放会自己展开的东西（见 ChatController 开头）。
struct RowView: View {
    var row: Row
    var chat: String
    var shown: Int?
    var lit = false
    @Environment(Store.self) private var store

    private var names: [String] { store.chat(chat).map(store.names) ?? [] }
    private var hue: [String: Color] { Dictionary((store.state?.bots ?? []).map { ($0.name, Shapes.color($0)) }, uniquingKeysWith: { a, _ in a }) }

    var body: some View {
        content
            .padding(.horizontal, 14)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(lit ? Color.wash : .clear)
    }

    @ViewBuilder private var content: some View {
        switch row.kind {
        case let .day(s): Text(s).font(.caption).foregroundStyle(Color.faint).frame(maxWidth: .infinity).padding(.vertical, 14)
        case let .notice(s): Text(s).font(.caption).foregroundStyle(Color.faint).multilineTextAlignment(.center).frame(maxWidth: .infinity).padding(.horizontal, 20).padding(.vertical, 8)
        case let .mine(m): mine(m)
        case let .theirs(m, head, near, quote, _, job): theirs(m, head, near, quote, job)
        case let .sheet(by, head, items): sheet(by, head, items)
        case let .busy(bot, text, asking):
            HStack(spacing: 10) {
                Face(bot: store.bot(bot), size: 28, mood: asking ? "wait" : store.mood(bot, in: chat), live: true)
                Text(text).font(.subheadline).foregroundStyle(asking ? Color.alert : .muted).lineLimit(1)
            }
            .padding(.vertical, 8)
        }
    }

    // ---- 我说的 ----

    private func mine(_ m: Message) -> some View {
        VStack(alignment: .trailing, spacing: 6) {
            if !m.quote.isEmpty { quoted(m.quote, m.replyTo) }
            if !m.files.isEmpty { FilesView(files: m.files, right: true) }
            if !m.text.isEmpty {
                MarkdownView(text: m.text, names: names)
                    .foregroundStyle(Color.ink)
                    .padding(.horizontal, 14).padding(.vertical, 9)
                    .background(Color.accent.opacity(0.14), in: .rect(cornerRadius: 18, style: .continuous))
            }
        }
        .frame(maxWidth: .infinity, alignment: .trailing)
        .padding(.leading, 44).padding(.top, 14).padding(.bottom, 4)
        .accessibilityElement(children: .combine)
    }

    private func quoted(_ text: String, _ id: String) -> some View {
        Button {
            if let m = store.messages[chat]?.first(where: { $0.id == id }) { Root.shared.open(chat: chat, message: (m.id, m.seq)) }
        } label: {
            Text(text.replacingOccurrences(of: "\n", with: " ")).font(.footnote).foregroundStyle(Color.faint).lineLimit(1)
                .padding(.leading, 10)
                .overlay(alignment: .leading) { Capsule().fill(Color.fill2).frame(width: 3) }
                .padding(.vertical, 3).contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityLabel("回复的是：\(text)。跳到那条")
    }

    // ---- bot 说的 ----

    private func theirs(_ m: Message, _ head: Bool, _ near: Bool, _ quote: Message?, _ job: Job?) -> some View {
        let asking = m.card?.status == "pending" && m.kind == "permission"
        return said(m.sender, head, asking ? "wait" : m.live ? store.mood(m.sender, in: chat) : "idle", live: m.live || asking) {
            if let q = quote { quoted(q.text.isEmpty ? q.files.first?.name ?? "" : q.text, q.id) }
            if m.card != nil { CardView(m: m, job: job, inChat: true, near: near) }
            else if !m.text.isEmpty {
                let part = shown.map { Markdown.mend(String(m.text.prefix($0))) }
                MarkdownView(text: part ?? m.text, names: names, hue: hue, live: part != nil).foregroundStyle(Color.words)
            }
            if !m.files.isEmpty { FilesView(files: m.files) }
        }
    }

    /// 左边头像、上面名字的骨架。
    private func said(_ who: String, _ head: Bool, _ mood: String, live: Bool, @ViewBuilder _ inside: () -> some View) -> some View {
        HStack(alignment: .top, spacing: 10) {
            Group { if head { Face(bot: store.bot(who), size: 30, mood: mood, live: live) } else { Color.clear.frame(height: 1) } }.frame(width: 30)
            VStack(alignment: .leading, spacing: 8) {
                if head { Text(store.name(who)).font(.subheadline.weight(.semibold)).foregroundStyle(Color.ink).frame(height: 30) }
                inside()
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.top, head ? 14 : 5).padding(.bottom, 4)
    }

    // ---- 分工单 ----

    @ViewBuilder private func sheet(_ by: String, _ head: Bool, _ items: [Dispatch]) -> some View {
        let mine = by == "user", known = store.bot(by) != nil
        let card = VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text(by == "定时" ? "定时任务到点了" : "\(mine ? "你" : "")分派了 \(items.count) 个任务").font(.footnote).foregroundStyle(Color.muted)
                Spacer(minLength: 8)
                let s = sum(items)
                Text(s.1).font(.footnote).foregroundStyle(s.0.color)
            }
            .padding(.horizontal, 14).padding(.top, 12).padding(.bottom, 6)
            ForEach(Array(items.enumerated()), id: \.offset) { _, x in
                Button { Root.shared.sheet(TasksView(chat: chat, open: x.taskId)) } label: {
                    HStack(spacing: 10) {
                        Face(bot: store.bot(x.who), size: 24, mood: x.state?.busy == true ? "work" : x.state?.text == "排队中" ? "sleep" : x.state?.key == "waiting" ? "wait" : "idle", live: x.state?.busy == true)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(x.title).font(.subheadline).foregroundStyle(Color.ink).lineLimit(1)
                            HStack(spacing: 6) {
                                Text(x.name)
                                if let s = x.state { Text(s.now ?? s.text).foregroundStyle(s.tone.color) } else { Text("已删除") }
                            }.font(.caption).foregroundStyle(Color.muted).lineLimit(1)
                        }
                        Spacer(minLength: 4)
                        if let s = x.state { Mark(s: s) }
                    }
                    .padding(.horizontal, 14).padding(.vertical, 8).contentShape(.rect)
                }
                .buttonStyle(.plain).disabled(x.taskId.isEmpty)
            }
        }
        .padding(.bottom, 6)
        .background(Color.fill, in: .rect(cornerRadius: 16, style: .continuous))
        if known { said(by, head, store.mood(by, in: chat), live: true) { card } } else { card.padding(.vertical, 8).padding(.leading, mine ? 0 : 40) }
    }

    private func sum(_ items: [Dispatch]) -> (Tone, String) {
        let s = items.compactMap(\.state)
        func n(_ t: Tone) -> Int { s.filter { $0.tone == t }.count }
        if n(.ask) > 0 { return (.ask, "\(n(.ask)) 件等你") }
        if n(.run) > 0 { return (.run, "\(n(.run)) 件进行中 · 完成 \(n(.ok))/\(s.count)") }
        if s.isEmpty { return (.plain, "已删除") }
        if n(.ok) == s.count { return (.ok, "都完成了") }
        if s.allSatisfy({ $0.key == "done" || $0.key == "dropped" }) { return (.plain, "都处理完了") }
        let stopped = s.filter { $0.text == "已停止" }.count
        return (.plain, stopped > 0 ? "\(stopped) 件已停止" : "完成 \(n(.ok))/\(s.count)")
    }
}

/// 一个小圆表示进度：空圈、转圈、橙圈带点、实心对勾。不靠颜色也分得清。
struct Mark: View {
    var s: JobState
    var body: some View {
        Group {
            if s.busy { ProgressView().controlSize(.small).tint(s.tone.color) }
            else { Image(systemName: ["done": "checkmark.circle.fill", "dropped": "minus.circle", "review": "circle.circle", "waiting": "circle.circle", "doing": "circle.dotted"][s.key] ?? "circle").foregroundStyle(s.tone.color) }
        }
        .frame(width: 20, height: 20)
        .accessibilityLabel(s.text)
    }
}

// ---- 附件 ----

struct FilesView: View {
    var files: [Attachment]
    var right = false

    var body: some View {
        VStack(alignment: right ? .trailing : .leading, spacing: 8) {
            ForEach(files) { f in
                Button { Root.shared.sheet(WorkView(id: "f:" + f.id, name: f.name)) } label: {
                    if f.isImage { Picture(path: "/files/" + f.id).frame(width: 208, height: 156).clipShape(.rect(cornerRadius: 14, style: .continuous)) }
                    else {
                        HStack(spacing: 10) {
                            Image(systemName: WorkKind.icon(f.name)).font(.title3).foregroundStyle(Color.accentText).frame(width: 28)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(f.name).font(.subheadline).foregroundStyle(Color.ink).lineLimit(1).truncationMode(.middle)
                                Text(Status.size(f.size)).font(.caption).foregroundStyle(Color.faint)
                            }
                        }
                        .padding(.horizontal, 12).frame(height: 52).frame(maxWidth: 260, alignment: .leading)
                        .background(Color.fill, in: .rect(cornerRadius: 14, style: .continuous))
                    }
                }
                .buttonStyle(.plain)
                .accessibilityLabel(f.name)
            }
        }
    }
}

/// 从电脑取来的图，取过的留着。
struct Picture: View {
    var path: String
    var fit = false
    @Environment(Store.self) private var store
    @State private var image: UIImage?
    private static let cache: NSCache<NSString, UIImage> = { let c = NSCache<NSString, UIImage>(); c.totalCostLimit = 64 << 20; return c }()

    var body: some View {
        ZStack {
            Color.fill
            if let i = image ?? Picture.cache.object(forKey: path as NSString) { Image(uiImage: i).resizable().aspectRatio(contentMode: fit ? .fit : .fill) }
        }
        .task(id: path) {
            guard Picture.cache.object(forKey: path as NSString) == nil, let d = try? await store.api?.file(path), let full = UIImage(data: d) else { return }
            // 列表里只要缩小的，大图留着占内存。
            let side: CGFloat = 640, k = min(1, side / max(full.size.width, full.size.height, 1))
            let small = await full.byPreparingThumbnail(ofSize: CGSize(width: full.size.width * k, height: full.size.height * k)) ?? full
            Picture.cache.setObject(small, forKey: path as NSString, cost: Int(small.size.width * small.size.height * small.scale * small.scale * 4))
            image = small
        }
    }
}

// ---- 空会话 ----

/// 开场：成员站成一排看着你。
struct HeroView: View {
    var chat: Chat
    var fill: (String) -> Void
    @Environment(Store.self) private var store

    var body: some View {
        let bots = chat.members.compactMap(store.bot), dm = chat.isGroup ? nil : bots.first
        ScrollView {
            VStack(spacing: 14) {
                HStack(spacing: 2) { ForEach(bots.prefix(6)) { Face(bot: $0, size: dm != nil ? 84 : 54, live: true) } }
                Text(!chat.parent.isEmpty ? "新话题" : dm.map { "我是\($0.name)" } ?? "今天想让团队做点什么？").font(.title2.bold()).foregroundStyle(Color.ink).multilineTextAlignment(.center)
                Text(lead(dm)).font(.subheadline).foregroundStyle(Color.muted).multilineTextAlignment(.center)
                VStack(spacing: 8) {
                    ForEach(ideas(dm), id: \.self) { t in
                        Button { fill(t) } label: {
                            Text(t).font(.subheadline).foregroundStyle(Color.muted).multilineTextAlignment(.leading).padding(.horizontal, 14).padding(.vertical, 10)
                                .background(RoundedRectangle(cornerRadius: 14, style: .continuous).strokeBorder(Color.hair))
                        }.buttonStyle(.plain)
                    }
                }.padding(.top, 8)
            }
            .padding(.horizontal, 28)
            .containerRelativeFrame(.vertical, alignment: .center)
        }
        .scrollBounceBehavior(.basedOnSize)
        .scrollDismissesKeyboard(.interactively)
    }

    private func lead(_ dm: Bot?) -> String {
        if !chat.parent.isEmpty { return "从头聊起。\(dm.map { $0.name + "的" } ?? "大家的")记忆还在，别的话题里说过什么看不到。" }
        if let dm { return dm.intro.isEmpty ? "说说看，要做什么？" : dm.intro }
        let end = store.state?.settings.careful == true ? "做完等你点头" : "做完告诉你"
        let rest = chat.members.filter { $0 != chat.leader }.compactMap { store.bot($0)?.name }
        guard let l = store.bot(chat.leader)?.name, !rest.isEmpty else { return "说一句话就行，\(end)。" }
        return "\(l)协调分工，\(rest.count > 3 ? "另外 \(rest.count) 个成员" : rest.joined(separator: "和"))一起做，\(end)。"
    }

    private func ideas(_ dm: Bot?) -> [String] {
        if dm != nil { return ["介绍一下你能做什么", "记住：我喜欢先看结论"] }
        let o = chat.members.filter { $0 != chat.leader }.compactMap { store.bot($0)?.name }
        return ["分工做一个功能：登录页的表单校验，再写一份说明"] + (o.first.map { ["@\($0) 看看工作目录里有什么，哪里值得先改"] } ?? []) + (o.count > 1 ? ["@\(o[1]) 把这个项目的用法写成一页说明"] : [])
    }
}
