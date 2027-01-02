import SwiftUI
import UIKit

// 从下面升起来的几个小页：写一段话、读一段话、选文字、查找、等你处理、执行过程、设置。

/// 每一页的壳：标题和关闭。
struct Page<Inside: View>: View {
    var title: String
    @ViewBuilder var inside: () -> Inside
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            inside()
                .navigationTitle(title).navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .topBarTrailing) { Button("关闭") { dismiss() } } }
                .background(Color.sheet)
        }
    }
}

/// 写一段话。成了才收起来，没成字还在。
struct WriteView: View {
    var title: String
    var hint: String
    var action: String
    var danger = false
    var need = true // 空着不让发
    var text = ""
    var go: @MainActor (String) async -> Bool
    @State private var now = ""
    @State private var busy = false
    @FocusState private var typing: Bool
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            TextField(hint, text: $now, axis: .vertical).focused($typing).lineLimit(3 ... 12)
                .padding(14).background(Color.fill, in: .rect(cornerRadius: 14, style: .continuous))
                .padding(16)
                .frame(maxHeight: .infinity, alignment: .top)
                .navigationTitle(title).navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                    ToolbarItem(placement: .confirmationAction) {
                        Button(action) {
                            busy = true
                            Task { if await go(now.trimmingCharacters(in: .whitespacesAndNewlines)) { Buzz.light(); dismiss() }; busy = false }
                        }
                        .tint(danger ? Color.danger : .accentText)
                        .disabled(busy || need && now.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    }
                }
                .background(Color.sheet)
        }
        .onAppear { now = text; typing = true }
    }
}

struct ReadView: View {
    var title: String
    var text: String
    var body: some View {
        Page(title: title) { ScrollView { MarkdownView(text: text).foregroundStyle(Color.words).textSelection(.enabled).padding(18).frame(maxWidth: .infinity, alignment: .leading) } }
    }
}

/// 把一条消息摊开，好选其中一段。
struct PickTextView: View {
    var message: Message
    var quote: (String) -> Void
    @State private var picked = ""
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            Selectable(text: message.text, picked: $picked)
                .navigationTitle("选一段文字").navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) { Button("关闭") { dismiss() } }
                    ToolbarItemGroup(placement: .confirmationAction) {
                        Button("复制") { UIPasteboard.general.string = picked.isEmpty ? message.text : picked; Buzz.light(); dismiss() }
                        Button("引用") { dismiss(); quote(picked) }.disabled(picked.isEmpty)
                    }
                }
                .background(Color.sheet)
        }
    }

    struct Selectable: UIViewRepresentable {
        var text: String
        var mono = false
        @Binding var picked: String

        func makeUIView(context: Context) -> UITextView {
            let v = UITextView()
            v.isEditable = false
            v.backgroundColor = .clear
            v.textColor = .kkBody
            v.font = mono ? .monospacedSystemFont(ofSize: 13, weight: .regular) : .preferredFont(forTextStyle: .body)
            v.textContainerInset = UIEdgeInsets(top: 16, left: 14, bottom: 40, right: 14)
            v.delegate = context.coordinator
            v.text = text
            return v
        }

        func updateUIView(_ v: UITextView, context _: Context) { if v.text != text { v.text = text } }
        func makeCoordinator() -> Watcher { Watcher(picked: $picked) }

        final class Watcher: NSObject, UITextViewDelegate {
            @Binding var picked: String
            init(picked: Binding<String>) { _picked = picked }
            func textViewDidChangeSelection(_ v: UITextView) {
                let s = (v.text as NSString).substring(with: v.selectedRange)
                DispatchQueue.main.async { if self.picked != s { self.picked = s } }
            }
        }
    }
}

// ---- 查找 ----

struct SearchView: View {
    @Environment(Store.self) private var store
    @State private var text = ""
    @State private var hits: [Hit] = []
    @State private var searched = ""
    @FocusState private var typing: Bool
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let q = text.trimmingCharacters(in: .whitespaces)
        let chats = (store.state?.chats ?? []).filter { q.isEmpty || store.title($0).localizedCaseInsensitiveContains(q) }
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                HStack(spacing: 8) {
                    Image(systemName: "magnifyingglass").foregroundStyle(Color.faint)
                    TextField("找会话、聊天记录", text: $text).focused($typing).submitLabel(.search).autocorrectionDisabled().textInputAutocapitalization(.never).accessibilityLabel("查找")
                    if !text.isEmpty { Button { text = "" } label: { Image(systemName: "xmark.circle.fill").foregroundStyle(Color.faint) }.accessibilityLabel("清掉") }
                }
                .padding(.horizontal, 12).frame(height: 42).background(Color.fill, in: .rect(cornerRadius: 12, style: .continuous))
                Button("取消") { dismiss() }
            }
            .padding(.horizontal, 16).padding(.top, 22).padding(.bottom, 8)
            List {
                ForEach(chats) { c in
                    Button { Root.shared.open(chat: c.id) } label: {
                        HStack(spacing: 12) {
                            if c.isGroup { Cluster(bots: c.members.compactMap(store.bot), size: 30) } else { Face(bot: store.bot(c.members.first ?? ""), size: 30) }
                            Text(store.title(c)).foregroundStyle(Color.ink).lineLimit(1)
                            Spacer()
                        }.frame(height: 36).contentShape(.rect)
                    }.plainRow()
                }
                if !hits.isEmpty { Text("聊天记录").font(.footnote.weight(.semibold)).foregroundStyle(Color.faint).padding(.top, 12).plainRow() }
                ForEach(hits) { h in
                    Button { Root.shared.open(chat: h.chatId, message: (h.id, h.seq)) } label: {
                        VStack(alignment: .leading, spacing: 4) {
                            Text(glow(h.text, q)).font(.subheadline).foregroundStyle(Color.words).lineLimit(3)
                            Text([store.name(h.sender), store.chat(h.chatId).map(store.title) ?? "", Status.stamp(h.created)].joined(separator: " · ")).font(.caption).foregroundStyle(Color.faint).lineLimit(1)
                        }.padding(.vertical, 5).frame(maxWidth: .infinity, alignment: .leading).contentShape(.rect)
                    }.plainRow()
                }
                if chats.isEmpty, hits.isEmpty, searched == q { Text("没有找到。").foregroundStyle(Color.faint).frame(maxWidth: .infinity).padding(.top, 40).plainRow() }
            }
            .listStyle(.plain).scrollContentBackground(.hidden).scrollDismissesKeyboard(.immediately)
        }
        .background(Color.sheet)
        .onAppear { typing = true }
        .task(id: q) {
            // 停下来一会儿再搜。一个字太宽，除非是汉字。
            guard q.count > 1 || q.unicodeScalars.contains(where: { (0x3400 ... 0x9FFF).contains($0.value) }) else { hits = []; searched = q; return }
            try? await Task.sleep(for: .milliseconds(200))
            if Task.isCancelled { return }
            let out: [Hit]? = await store.get("search", ["text": q])
            if Task.isCancelled { return }
            hits = (out ?? []).filter { store.chat($0.chatId) != nil }
            searched = q
        }
    }

    private func glow(_ s: String, _ q: String) -> AttributedString {
        var a = AttributedString(s)
        for w in q.split(separator: " ") {
            var from = a.startIndex
            while from < a.endIndex, let r = a[from...].range(of: String(w), options: .caseInsensitive) {
                a[r].swiftUI.foregroundColor = Color.accentText
                a[r].inlinePresentationIntent = .stronglyEmphasized
                from = r.upperBound
            }
        }
        return a
    }
}

// ---- 等你处理 ----

struct InboxView: View {
    @Environment(Store.self) private var store

    var body: some View {
        let cards = (store.state?.cards ?? []).reversed() as [Pending], reviews = cards.filter { $0.kind == "review" }
        Page(title: "等你处理") {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 18) {
                    if reviews.count > 1 {
                        Button("全部通过（\(reviews.count) 件）") {
                            Root.shared.confirm("全部通过", "把等你验收的 \(reviews.count) 件都通过，改动合进你的目录。", "全部通过") { for k in reviews { await store.act("approveTask", ["id": k.taskId]) } }
                        }.buttonStyle(KKButton(kind: .plain, wide: true))
                    }
                    ForEach(cards) { k in
                        VStack(alignment: .leading, spacing: 8) {
                            Button { Root.shared.open(chat: k.chatId, message: (k.id, k.seq)) } label: {
                                HStack(spacing: 4) { Text(store.chat(k.chatId).map(store.title) ?? ""); Image(systemName: "chevron.right").font(.caption2) }.font(.footnote).foregroundStyle(Color.muted)
                            }.buttonStyle(.plain)
                            if let m = store.messages[k.chatId]?.first(where: { $0.id == k.id }) { CardView(m: m, job: store.job(k.taskId), inChat: false) }
                            else { Text(k.title).foregroundStyle(Color.muted).task { await store.reach(k.chatId, seq: k.seq) } }
                        }
                        .transition(.opacity.combined(with: .scale(scale: 0.97)))
                    }
                    if cards.isEmpty {
                        VStack(spacing: 12) { Image(systemName: "checkmark.circle").font(.system(size: 44)).foregroundStyle(Color.good); Text("都处理完了").foregroundStyle(Color.muted) }.frame(maxWidth: .infinity).padding(.top, 120)
                    }
                }
                .padding(16)
                .animation(.snappy, value: cards.map(\.id))
            }
        }
    }
}

// ---- 执行过程：打开时才去读 ----

struct LogView: View {
    var run: String
    @Environment(Store.self) private var store
    @State private var lines: [String]?

    private struct One: Identifiable { var id: Int; var title: String; var body: String; var output = ""; var bad = false; var tool = false }

    private var steps: [One] {
        var out: [One] = []
        for l in lines ?? [] {
            let result = l.hasPrefix("结果 ")
            if result, let i = out.indices.last, out[i].tool, out[i].output.isEmpty { out[i].output = String(l.dropFirst(3)); continue }
            let prompt = l.hasPrefix("提示词\n"), bad = l.hasPrefix("出错") || l.hasPrefix("用户拒绝") || l.contains("（已拒绝"), command = l.hasPrefix("运行命令 ")
            let title = prompt ? "对话上下文" : bad ? "异常或拒绝" : result ? "工具输出" : command ? "执行命令" : String(l.prefix { $0 != "\n" }.prefix(50))
            out.append(One(id: out.count, title: title, body: prompt ? String(l.dropFirst(4)) : command ? String(l.dropFirst(5)) : l, bad: bad, tool: !prompt && !result && !bad))
        }
        return out
    }

    var body: some View {
        let running = store.state?.runs.contains { $0.id == run && $0.status == "running" } ?? false, all = steps
        Page(title: "执行过程") {
            List {
                Text("\(running ? "进行中" : "已结束") · \(all.count) 条记录").font(.footnote).foregroundStyle(Color.faint).plainRow()
                if lines == nil { ProgressView().frame(maxWidth: .infinity).plainRow() }
                else if all.isEmpty { Text(running ? "等待第一步…" : "没有记录。").foregroundStyle(Color.muted).plainRow() }
                ForEach(all) { s in
                    DisclosureGroup {
                        mono(s.body)
                        if !s.output.isEmpty { Text("输出").font(.caption.bold()).foregroundStyle(Color.muted); mono(s.output) }
                    } label: {
                        HStack(spacing: 10) {
                            Text("\(s.id + 1)").font(.caption.monospacedDigit()).foregroundStyle(Color.faint).frame(minWidth: 20, alignment: .leading)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(s.title).font(.subheadline).foregroundStyle(s.bad ? Color.danger : .ink).lineLimit(1)
                                if s.title == "执行命令" { Text(s.body.prefix { $0 != "\n" }).font(.caption.monospaced()).foregroundStyle(Color.muted).lineLimit(1) }
                            }
                        }
                    }
                    .listRowBackground(Color.clear).listRowSeparatorTint(Color.hair)
                }
            }
            .listStyle(.plain).scrollContentBackground(.hidden)
        }
        .task(id: running) {
            repeat {
                lines = await store.get("logs", ["id": run]) ?? lines ?? []
                if running { try? await Task.sleep(for: .seconds(1.5)) }
            } while running && !Task.isCancelled
        }
    }

    private func mono(_ s: String) -> some View { Text(s.prefix(6000)).font(.caption.monospaced()).foregroundStyle(Color.words).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading).listRowSeparator(.hidden) }
}

// ---- 设置 ----

struct SettingsView: View {
    @Environment(Store.self) private var store
    @AppStorage("look") private var look = 0

    var body: some View {
        Page(title: "设置") {
            List {
                Section {
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(store.computer.isEmpty ? "电脑" : store.computer).foregroundStyle(Color.ink)
                            Text(!store.online ? "没连上" : store.atHome ? "已连接，走局域网" : "已连接，走 Tailscale").font(.footnote).foregroundStyle(store.online ? Color.good : .alert)
                        }
                        Spacer()
                        Button("断开") {
                            Root.shared.confirm("断开电脑", "这台手机不再连「\(store.computer)」，想用要重新扫码。电脑上的聊天和任务不受影响。", "断开", danger: true) { await Root.shared.unpair() }
                        }.foregroundStyle(Color.danger)
                    }
                }
                Section {
                    Picker("外观", selection: $look) { Text("跟随系统").tag(0); Text("浅色").tag(1); Text("深色").tag(2) }
                    Button { if let u = URL(string: UIApplication.openNotificationSettingsURLString) { UIApplication.shared.open(u) } } label: {
                        HStack {
                            VStack(alignment: .leading, spacing: 2) { Text("通知").foregroundStyle(Color.ink); Text("要你决定、做完了、出错了").font(.footnote).foregroundStyle(Color.muted) }
                            Spacer()
                            Image(systemName: "chevron.right").font(.footnote).foregroundStyle(Color.faint)
                        }.contentShape(.rect)
                    }
                } footer: { Text("长按消息能引用、复制、看执行过程；往左划也是引用。\n改 bot、工作目录、账号和授权，要在电脑上。") }
            }
            .scrollContentBackground(.hidden).background(Color.canvas)
            .buttonStyle(.borderless)
        }
        .onChange(of: look) { Look.apply() }
    }
}

enum Look {
    /// 深浅色只管这台手机，电脑上的另设。
    @MainActor static func apply() {
        let s = UIUserInterfaceStyle(rawValue: UserDefaults.standard.integer(forKey: "look")) ?? .unspecified
        for w in UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }).flatMap(\.windows) { w.overrideUserInterfaceStyle = s }
    }
}
