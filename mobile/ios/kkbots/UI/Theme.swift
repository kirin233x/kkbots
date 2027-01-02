import SwiftUI
import UIKit

// 颜色和桌面版同一套（frontend/css/app.css）。字号跟着系统的「更大字体」走。

extension UIColor {
    convenience init(hex: UInt32, alpha: CGFloat = 1) {
        self.init(red: CGFloat(hex >> 16 & 255) / 255, green: CGFloat(hex >> 8 & 255) / 255, blue: CGFloat(hex & 255) / 255, alpha: alpha)
    }

    static func pair(_ light: UInt32, _ dark: UInt32, _ a: CGFloat = 1, _ b: CGFloat = 1) -> UIColor {
        UIColor { $0.userInterfaceStyle == .dark ? UIColor(hex: dark, alpha: b) : UIColor(hex: light, alpha: a) }
    }

    static let kkSheet = pair(0xFFFFFF, 0x181B22)
    static let kkCanvas = pair(0xF4F5F8, 0x101218)
    static let kkPop = pair(0xFFFFFF, 0x20242D)
    static let kkFill = pair(0x1E2954, 0xBECDFF, 0.05, 0.065)
    static let kkFill2 = pair(0x1E2954, 0xBECDFF, 0.1, 0.12)
    static let kkLine = pair(0x1E2954, 0xBECDFF, 0.13, 0.15)
    static let kkText = pair(0x1B1E27, 0xEEF0F6)
    static let kkBody = pair(0x2F3340, 0xD3D7E2)
    static let kkMuted = pair(0x565C6D, 0xA6ADBE)
    static let kkFaint = pair(0x697083, 0x8F96A9)
    static let kkAccent = pair(0x4263EB, 0x4A66E6)
    static let kkAccentText = pair(0x3553D1, 0x9DB0FF)
    static let kkTint = pair(0x4263EB, 0x7D98FF, 0.08, 0.13)
    static let kkAlert = pair(0xB94A00, 0xFFA26B)
    static let kkAlertFill = pair(0xE8590C, 0xFF8F4F)
    static let kkGood = pair(0x1C7657, 0x62CDA4)
    static let kkDanger = pair(0xC62828, 0xFF8080)
    static let kkAsk = pair(0x6540C0, 0xB8A1FC)
    static let kkIdea = pair(0x126D8B, 0x6ECAE8)
}

extension Color {
    static let sheet = Color(uiColor: .kkSheet), canvas = Color(uiColor: .kkCanvas), pop = Color(uiColor: .kkPop)
    static let fill = Color(uiColor: .kkFill), fill2 = Color(uiColor: .kkFill2), hair = Color(uiColor: .kkLine)
    static let ink = Color(uiColor: .kkText), words = Color(uiColor: .kkBody), muted = Color(uiColor: .kkMuted), faint = Color(uiColor: .kkFaint)
    static let accent = Color(uiColor: .kkAccent), accentText = Color(uiColor: .kkAccentText), wash = Color(uiColor: .kkTint)
    static let alert = Color(uiColor: .kkAlert), alertFill = Color(uiColor: .kkAlertFill), good = Color(uiColor: .kkGood), danger = Color(uiColor: .kkDanger)
    static let asking = Color(uiColor: .kkAsk), idea = Color(uiColor: .kkIdea)
}

extension Tone {
    var color: Color {
        switch self {
        case .plain: .muted
        case .run: .accentText
        case .ask: .alert
        case .ok: .good
        case .bad: .danger
        }
    }
}

/// 主要的、普通的、危险的按钮。高 40，够手指点。
struct KKButton: ButtonStyle {
    enum Kind { case primary, plain, danger, quiet }
    var kind = Kind.plain
    var wide = false
    @Environment(\.isEnabled) private var on

    func makeBody(configuration c: Configuration) -> some View {
        c.label
            .font(.subheadline.weight(kind == .quiet ? .regular : .medium))
            .lineLimit(1)
            .padding(.horizontal, kind == .quiet ? 10 : 16)
            .frame(maxWidth: wide ? .infinity : nil, minHeight: 40)
            .foregroundStyle(kind == .primary || kind == .danger ? Color.white : kind == .quiet ? .muted : .ink)
            .background(kind == .primary ? Color.accent : kind == .danger ? Color(uiColor: .pair(0xC62828, 0xC93B3B)) : kind == .quiet ? .clear : .fill, in: .rect(cornerRadius: 12, style: .continuous))
            .opacity(!on ? 0.45 : c.isPressed ? 0.7 : 1)
            .contentShape(.rect)
    }
}

extension ButtonStyle where Self == KKButton {
    static var primary: KKButton { KKButton(kind: .primary) }
    static var soft: KKButton { KKButton() }
    static var danger: KKButton { KKButton(kind: .danger) }
    static var quiet: KKButton { KKButton(kind: .quiet) }
}

/// 一排放不下就换行。卡片上的按钮、选项用。
struct Wrap: Layout {
    var gap: CGFloat = 8

    private func lines(_ width: CGFloat, _ views: Subviews) -> [[(Int, CGSize)]] {
        var out: [[(Int, CGSize)]] = [[]], x: CGFloat = 0
        for (i, v) in views.enumerated() {
            var s = v.sizeThatFits(.unspecified)
            if s.width > width { s = v.sizeThatFits(ProposedViewSize(width: width, height: nil)) }
            if x > 0, x + s.width > width { out.append([]); x = 0 }
            out[out.count - 1].append((i, s))
            x += s.width + gap
        }
        return out
    }

    func sizeThatFits(proposal p: ProposedViewSize, subviews: Subviews, cache _: inout ()) -> CGSize {
        var w: CGFloat = 0, h: CGFloat = 0
        for (i, row) in lines(p.width ?? .infinity, subviews).enumerated() {
            var x: CGFloat = 0, tall: CGFloat = 0
            for (k, one) in row.enumerated() {
                x += one.1.width + (k > 0 ? gap : 0)
                tall = max(tall, one.1.height)
            }
            w = max(w, x)
            h += tall + (i > 0 ? gap : 0)
        }
        return CGSize(width: min(w, p.width ?? w), height: h)
    }

    func placeSubviews(in r: CGRect, proposal _: ProposedViewSize, subviews: Subviews, cache _: inout ()) {
        var y = r.minY
        for row in lines(r.width, subviews) {
            let h: CGFloat = row.map { $0.1.height }.max() ?? 0
            var x = r.minX
            for (i, s) in row {
                subviews[i].place(at: CGPoint(x: x, y: y + (h - s.height) / 2), proposal: ProposedViewSize(s))
                x += s.width + gap
            }
            y += h + gap
        }
    }
}

enum Buzz {
    @MainActor static func light() { UIImpactFeedbackGenerator(style: .light).impactOccurred() }
    @MainActor static func good() { UINotificationFeedbackGenerator().notificationOccurred(.success) }
    @MainActor static func bad() { UINotificationFeedbackGenerator().notificationOccurred(.warning) }
}
