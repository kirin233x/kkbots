import SwiftUI

/// 绑定电脑。
struct PairView: View {
    @Environment(Pairing.self) private var pairing
    @State private var byHand = false
    @State private var link = ""
    @FocusState private var typing: Bool
    private let cast = [("#5b7bf0", "clover"), ("#2f9e80", "square"), ("#ee8650", "round")]

    var body: some View {
        ScrollView {
            VStack(spacing: 20) {
                HStack(spacing: 4) {
                    ForEach(cast, id: \.1) { c, s in Face(bot: Bot(id: s, name: "", avatar: "shape:" + s, color: c, intro: "", backend: "", model: "", effort: "", workdir: ""), size: 72, live: true) }
                }
                .padding(.top, 72)
                VStack(spacing: 8) {
                    Text("绑定你的电脑").font(.title.bold()).foregroundStyle(Color.ink)
                    Text("bots 在电脑上干活，\n手机上派活、点头、看成果。").multilineTextAlignment(.center).foregroundStyle(Color.muted)
                }
                VStack(alignment: .leading, spacing: 12) {
                    step("1", "在电脑上打开 kkbots 的设置")
                    step("2", "选「手机」，按「显示二维码」")
                }
                .padding(20).frame(maxWidth: .infinity, alignment: .leading)
                .background(Color.fill, in: .rect(cornerRadius: 20, style: .continuous))
                if !pairing.problem.isEmpty {
                    Text(pairing.problem).font(.subheadline).foregroundStyle(Color.danger).multilineTextAlignment(.center)
                }
                if byHand {
                    TextField("kkbots://pair?…", text: $link).focused($typing).keyboardType(.URL).textInputAutocapitalization(.never).autocorrectionDisabled()
                        .padding(14).background(Color.fill, in: .rect(cornerRadius: 12, style: .continuous))
                        .accessibilityLabel("绑定链接")
                    Button(pairing.busy ? "正在绑定…" : "绑定") { typing = false; Root.shared.pair(link.trimmingCharacters(in: .whitespacesAndNewlines)) }
                        .buttonStyle(KKButton(kind: .primary, wide: true)).disabled(pairing.busy || link.isEmpty)
                    Button("还是扫码") { byHand = false }.buttonStyle(.quiet)
                } else {
                    Button(pairing.busy ? "正在绑定…" : "扫码绑定") { Root.shared.scan() }
                        .buttonStyle(KKButton(kind: .primary, wide: true)).disabled(pairing.busy)
                    Button("没法扫码，粘贴链接") { byHand = true; typing = true }.buttonStyle(.quiet)
                }
            }
            .padding(.horizontal, 28)
            .frame(maxWidth: 480)
            .frame(maxWidth: .infinity)
        }
        .scrollDismissesKeyboard(.interactively)
        .background(Color.sheet)
    }

    private func step(_ n: String, _ text: String) -> some View {
        HStack(spacing: 12) {
            Text(n).font(.footnote.bold()).foregroundStyle(Color.accentText).frame(width: 26, height: 26).background(Color.wash, in: .circle)
            Text(text).foregroundStyle(Color.words)
        }
    }
}

/// 一打开就没连上时的整页。
struct LostView: View {
    @Environment(Store.self) private var store
    @State private var busy = false

    var body: some View {
        VStack(spacing: 14) {
            Spacer()
            Face(bot: nil, size: 84, mood: "sleep")
            Text("没连上" + (store.computer.isEmpty ? "电脑" : "「\(store.computer)」")).font(.title2.bold()).foregroundStyle(Color.ink).padding(.top, 8)
            Text("它可能睡着了，或者和手机不在同一个网络。\n在外面时，两边都要开着 Tailscale。").multilineTextAlignment(.center).foregroundStyle(Color.muted)
            if let d = store.seen { Text("上次连着是 \(Status.stamp(d))").font(.footnote).foregroundStyle(Color.faint) }
            Spacer()
            Button(busy ? "正在找…" : "再试一次") {
                busy = true
                Task { _ = await store.api?.retry(); await store.connect(); busy = false }
            }
            .buttonStyle(KKButton(kind: .primary, wide: true)).disabled(busy)
            Button("换一台电脑") {
                Root.shared.confirm("换一台电脑", "这台手机不再连现在这台，要重新扫码。电脑上的聊天和任务不受影响。", "换掉", danger: true) { await Root.shared.unpair() }
            }.buttonStyle(.quiet)
        }
        .padding(28)
        .frame(maxWidth: 480)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color.sheet)
    }
}
