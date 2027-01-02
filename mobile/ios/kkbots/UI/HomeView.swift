import SwiftUI
import UIKit

@MainActor
final class HomeController: UIHostingController<AnyView> {
    init(_ store: Store) {
        super.init(rootView: AnyView(HomeView().environment(store).tint(Color.accentText)))
        title = "kkbots"
        navigationItem.backButtonDisplayMode = .minimal
        let gear = UIBarButtonItem(image: UIImage(systemName: "gearshape"), primaryAction: UIAction(image: UIImage(systemName: "gearshape")) { _ in Root.shared.sheet(SettingsView()) })
        gear.accessibilityLabel = "设置"
        let find = UIBarButtonItem(image: UIImage(systemName: "magnifyingglass"), primaryAction: UIAction(image: UIImage(systemName: "magnifyingglass")) { _ in Root.shared.sheet(SearchView()) })
        find.accessibilityLabel = "查找"
        navigationItem.rightBarButtonItems = [gear, find]
        view.backgroundColor = .kkSheet
    }

    @available(*, unavailable) required dynamic init?(coder _: NSCoder) { fatalError() }
}

struct HomeView: View {
    @Environment(Store.self) private var store
    @State private var finding = false

    var body: some View {
        let needs = store.waiting
        let busy = (store.state?.tasks ?? []).filter { $0.parentId.isEmpty && store.status($0).key == "doing" }
        List {
            if store.late { offline }
            if let last = needs.last { need(needs, last) }
            if !busy.isEmpty {
                head("正在做")
                ForEach(busy) { t in
                    Button { Root.shared.sheet(TasksView(chat: t.chatId, open: t.id)) } label: {
                        HStack(spacing: 12) {
                            Face(bot: store.bot(t.assignee), size: 32, mood: "work", live: true).frame(width: 46)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(t.title).foregroundStyle(Color.ink).lineLimit(1)
                                Text(store.status(t).now ?? store.status(t).text).font(.footnote).foregroundStyle(Color.accentText).lineLimit(1)
                            }
                        }.contentShape(.rect)
                    }.plainRow()
                }
            }
            ForEach(store.shelves) { s in
                if !s.name.isEmpty { head(s.name) } else if !busy.isEmpty || !needs.isEmpty { head("聊天") }
                ForEach(s.chats) { TalkRow(c: $0) }
            }
        }
        .listStyle(.plain)
        .scrollContentBackground(.hidden)
        .background(Color.sheet)
        .environment(\.defaultMinListRowHeight, 10)
        .refreshable { await store.connect() }
        .animation(.snappy(duration: 0.3), value: needs.map(\.id) + busy.map(\.id) + store.shelves.flatMap { $0.chats.map(\.id) })
        .animation(.snappy(duration: 0.3), value: store.late)
    }

    private func head(_ s: String) -> some View {
        Text(s).font(.footnote.weight(.semibold)).foregroundStyle(Color.faint).padding(.top, 14).padding(.bottom, 2).plainRow()
    }

    private var offline: some View {
        Button {
            finding = true
            Task {
                let ok = await store.api?.retry() ?? false
                await store.connect()
                finding = false
                if !ok { store.say("还是没连上。电脑要醒着，手机和它在同一个 Wi-Fi，或者都开着 Tailscale") }
            }
        } label: {
            HStack(spacing: 10) {
                ProgressView().controlSize(.small)
                Text(finding ? "正在找电脑…" : "没连上电脑，点一下重试").font(.subheadline)
                Spacer()
            }
            .foregroundStyle(Color.alert).padding(12).background(Color.alertFill.opacity(0.1), in: .rect(cornerRadius: 14, style: .continuous))
        }
        .disabled(finding)
        .plainRow()
    }

    private func need(_ needs: [Pending], _ last: Pending) -> some View {
        var ids: [String] = []
        for k in needs where !ids.contains(k.botId) && store.bot(k.botId) != nil { ids.append(k.botId) }
        return Button {
            if needs.count == 1 { Root.shared.open(chat: last.chatId, message: (last.id, last.seq)) } else { Root.shared.sheet(InboxView()) }
        } label: {
            HStack(spacing: 12) {
                HStack(spacing: -8) { ForEach(ids.prefix(3), id: \.self) { Face(bot: store.bot($0), size: 34, mood: "wait", live: true) } }
                VStack(alignment: .leading, spacing: 2) {
                    Text(needs.count == 1 ? "有件事等你" : "\(needs.count) 件事等你").font(.headline).foregroundStyle(Color.ink)
                    Text(last.title).font(.footnote).foregroundStyle(Color.muted).lineLimit(1)
                }
                Spacer(minLength: 4)
                Image(systemName: "chevron.right").font(.footnote.bold()).foregroundStyle(Color.faint)
            }
            .padding(14).background(Color.alertFill.opacity(0.1), in: .rect(cornerRadius: 18, style: .continuous)).contentShape(.rect)
        }.plainRow()
    }
}

extension View {
    func plainRow() -> some View {
        buttonStyle(.plain).listRowSeparator(.hidden).listRowBackground(Color.clear).listRowInsets(EdgeInsets(top: 5, leading: 16, bottom: 5, trailing: 16))
    }
}

private struct TalkRow: View {
    var c: Chat
    @Environment(Store.self) private var store

    var body: some View {
        let need = store.waiting.filter { $0.chatId == c.id }.count
        let run = store.state?.runs.first { $0.chatId == c.id && $0.status == "running" }
        let now = run.map { Status.doing($0, store.streams) ?? "在想" }
        Button { Root.shared.open(chat: c.id) } label: {
            HStack(spacing: 12) {
                Group {
                    if !c.parent.isEmpty { Image(systemName: "bubble.left.and.text.bubble.right").font(.system(size: 17)).foregroundStyle(Color.faint) }
                    else if c.isGroup { Cluster(bots: c.members.compactMap(store.bot)) }
                    else { Face(bot: store.bot(c.members.first ?? ""), size: 46, mood: store.mood(c.members.first ?? "", in: c.id), live: true) }
                }.frame(width: 46, height: c.parent.isEmpty ? 50 : 34)
                VStack(alignment: .leading, spacing: 3) {
                    HStack(alignment: .firstTextBaseline) {
                        Text(c.name).font(c.parent.isEmpty ? .body.weight(.semibold) : .subheadline.weight(.medium)).foregroundStyle(Color.ink).lineLimit(1)
                        if c.pinned.real != nil { Image(systemName: "pin.fill").font(.caption2).foregroundStyle(Color.faint) }
                        Spacer(minLength: 6)
                        Text(Status.short(c.lastAt)).font(.caption).foregroundStyle(Color.faint)
                    }
                    HStack(spacing: 6) {
                        Text(line(now, run)).font(.subheadline).foregroundStyle(now == nil ? Color.muted : .accentText).lineLimit(1)
                        Spacer(minLength: 0)
                        if need > 0 { Text("\(need)").font(.caption2.bold()).foregroundStyle(.white).padding(.horizontal, 6).frame(minWidth: 18, minHeight: 18).background(Color(uiColor: .pair(0xE8590C, 0xD9662B)), in: .capsule).accessibilityLabel("\(need) 件等你") }
                        else if c.lastSeq > c.readSeq { Circle().fill(Color.accent).frame(width: 9, height: 9).accessibilityLabel("有新消息") }
                    }
                }
            }.contentShape(.rect)
        }
        .plainRow()
        .swipeActions(edge: .leading) {
            if c.parent.isEmpty {
                let on = c.pinned.real != nil
                Button { Task { await store.act("pinChat", ["chatId": c.id, "yes": !on]) } } label: { Label(on ? "取消置顶" : "置顶", systemImage: on ? "pin.slash" : "pin") }.tint(Color.accent)
            }
        }
        .contextMenu {
            if c.parent.isEmpty {
                let on = c.pinned.real != nil
                Button(on ? "取消置顶" : "置顶", systemImage: on ? "pin.slash" : "pin") { Task { await store.act("pinChat", ["chatId": c.id, "yes": !on]) } }
                let folders = store.state?.folders ?? []
                if !folders.isEmpty {
                    Menu("放进文件夹", systemImage: "folder") {
                        ForEach(folders) { f in Button(f.name) { Task { await store.act("moveChat", ["chatId": c.id, "id": f.id]) } }.disabled(c.folder == f.id) }
                        if !c.folder.isEmpty { Button("拿出来") { Task { await store.act("moveChat", ["chatId": c.id, "id": ""]) } } }
                    }
                }
            } else { Button("改名", systemImage: "pencil") { Actions.rename(c, store) } }
            if c.lastSeq > 0 { Button("开个新话题", systemImage: "plus.bubble") { Task { await Actions.newTopic(c.id, store) } } }
        }
    }

    private func line(_ now: String?, _ run: Run?) -> String {
        if let now, let run { return c.isGroup ? "\(store.name(run.botId))：\(now)" : now }
        if !c.preview.isEmpty { return c.preview.replacingOccurrences(of: "\n", with: " ") }
        return c.isGroup ? "还没说过话" : store.bot(c.members.first ?? "")?.intro ?? ""
    }
}
