import SwiftUI

// bot 的样子：一个平涂的形状加一双眼睛。动作就是状态。形状和 frontend/js/shape.js 一样。

enum Shapes {
    private static let n = 64
    static let palette: [String: UInt32] = ["#5b7bf0": 0x5B7BF0, "#2f9e80": 0x2F9E80, "#ee8650": 0xEE8650, "#d9a032": 0xD9A032, "#3a9fcd": 0x3A9FCD, "#9277e0": 0x9277E0, "#e06d95": 0xE06D95]
    // 早先版本存下的颜色，换成新的颜色和形状。
    private static let legacy: [String: (String, String)] = [
        "#8b7cf6": ("#5b7bf0", "clover"), "#3fb68b": ("#2f9e80", "square"), "#f0a04b": ("#ee8650", "round"), "#4c9bf5": ("#3a9fcd", "cookie"),
        "#e5677a": ("#e06d95", "drop"), "#d96cc7": ("#9277e0", "bloom"), "#35b8c4": ("#3a9fcd", "bean"), "#9aa35a": ("#d9a032", "gem"),
        "#d9734e": ("#ee8650", "round"), "#cf9d3c": ("#d9a032", "round"), "#7f9a4e": ("#2f9e80", "round"), "#4f9479": ("#2f9e80", "round"),
        "#5b87c7": ("#5b7bf0", "round"), "#8f7cc4": ("#9277e0", "round"), "#d07a94": ("#e06d95", "round"),
    ]

    static func color(_ b: Bot?) -> Color {
        guard let b else { return .faint }
        if b.color == "ink" { return .ink }
        return Color(uiColor: UIColor(hex: palette[legacy[b.color]?.0 ?? b.color] ?? 0x5B7BF0))
    }

    static func form(_ b: Bot?) -> String {
        if let a = b?.avatar, a.hasPrefix("shape:"), radii[String(a.dropFirst(6))] != nil { return String(a.dropFirst(6)) }
        return legacy[b?.color ?? ""]?.1 ?? "round"
    }

    static func emoji(_ b: Bot?) -> String? {
        guard let a = b?.avatar, !a.isEmpty, !a.hasPrefix("shape:") else { return nil }
        return a
    }

    /// 半径表，面积统一，大小看起来一样。
    static let radii: [String: [CGFloat]] = {
        func wave(_ k: Double, _ a: Double, _ p: Double = 0) -> (Double) -> Double { { 1 + a * cos(k * $0 + p) } }
        func power(_ e: Double) -> (Double) -> Double { { t in let a: Double = pow(abs(cos(t)), e), b: Double = pow(abs(sin(t)), e); return pow(a + b, -1 / e) } }
        let forms: [String: (Double) -> Double] = [
            "round": { _ in 1 }, "square": power(4.2), "clover": wave(4, 0.17, .pi), "cookie": wave(8, 0.055),
            "drop": wave(3, 0.12, .pi / 2), "bloom": wave(5, 0.1, .pi / 2),
            "bean": { t in let a: Double = cos(t - 0.6) / 1.17, b: Double = sin(t - 0.6) / 0.86; return 1 / (a * a + b * b).squareRoot() }, "gem": power(1.5),
        ]
        return forms.mapValues { f in
            let r: [Double] = (0 ..< n).map { f(Double($0) / Double(n) * 2 * Double.pi) }
            let sum: Double = r.reduce(0) { $0 + $1 * $1 }, s: Double = 43 / (sum / Double(n)).squareRoot()
            return r.map { CGFloat($0 * s) }
        }
    }()

    static func outline(_ r: [CGFloat], turn: Double = 0, scale: CGFloat = 1, at c: CGPoint = .zero) -> Path {
        let p = (0 ..< n).map { i -> CGPoint in
            let t: Double = Double(i) / Double(n) * 2 * Double.pi + turn
            return CGPoint(x: c.x + CGFloat(cos(t)) * r[i] * scale, y: c.y + CGFloat(sin(t)) * r[i] * scale)
        }
        func mid(_ a: CGPoint, _ b: CGPoint) -> CGPoint { CGPoint(x: (a.x + b.x) / 2, y: (a.y + b.y) / 2) }
        var path = Path()
        path.move(to: mid(p[0], p[1]))
        for i in 1 ... n { path.addQuadCurve(to: mid(p[i % n], p[(i + 1) % n]), control: p[i % n]) }
        path.closeSubpath()
        return path
    }

    /// 眼睛是一小段粗线：平时是竖的，困了压平。
    static func eye(_ x: CGFloat, _ y: CGFloat, open: CGFloat, side: CGFloat) -> Path {
        let h = 5.2 * open, a = side * 4 * (1 - open)
        var p = Path()
        p.move(to: CGPoint(x: x - a, y: y - h))
        p.addLine(to: CGPoint(x: x + a, y: y + h))
        return p
    }
}

/// 一刻的姿势。全由时间算出来，不存状态，列表里复用也不会乱。
private struct Pose {
    var form: [CGFloat]
    var turn = 0.0, scale: CGFloat = 1, y: CGFloat = 0, look = CGPoint.zero, open: CGFloat = 1

    private static let cycle = ["cookie", "clover", "square", "bloom", "round", "gem"]

    /// 从 0 到 1，带一点过头，像弹簧。
    private static func spring(_ t: Double) -> Double { t >= 1 ? 1 : 1 - exp(-7 * t) * cos(9 * t) }

    init(_ form: String, mood: String, at t: Double, seed: Double, still: Bool) {
        self.form = Shapes.radii[form] ?? Shapes.radii["round"]!
        switch mood {
        case "sleep": open = 0
        case "think": look = CGPoint(x: 7, y: -7)
        case "work": look = CGPoint(x: 0, y: 5)
        default: break
        }
        if still { return }
        switch mood {
        case "work":
            let beat = t / 0.76, i = Int(beat), k = CGFloat(Pose.spring(beat - Double(i)))
            let a = Shapes.radii[Pose.cycle[i % 6]]!, b = Shapes.radii[Pose.cycle[(i + 1) % 6]]!
            self.form = zip(a, b).map { $0 + ($1 - $0) * k }
            turn = (Double(i % 8) + Double(k)) * Double.pi / 4
            let side: CGFloat = i % 2 == 0 ? -7 : 7
            look = CGPoint(x: side * (2 * k - 1), y: 3)
        case "think":
            let beat = t / 1.25, i = Int(beat)
            let side: CGFloat = i % 2 == 0 ? 1 : -1
            let k: CGFloat = side * (CGFloat(Pose.spring(beat - Double(i))) * 2 - 1)
            look = CGPoint(x: 8 * k, y: -7)
            turn = Double(k) * 0.14
        case "wait":
            let p = t.truncatingRemainder(dividingBy: 2.6)
            if p < 0.7 {
                let fade: Double = exp(-4 * p), up: Double = abs(sin(p * 9)), squash: Double = exp(-5 * p) * cos(p * 14)
                y = CGFloat(-9 * fade * up)
                scale = CGFloat(1 - 0.06 * squash)
            }
        default: break
        }
        // 眨眼。每个 bot 错开。
        if mood != "sleep" {
            let p = (t + seed).truncatingRemainder(dividingBy: 4.3)
            if p < 0.16 { open = CGFloat(abs(p - 0.08) / 0.08) }
        }
    }
}

/// 画一个 bot。live 才会动。
struct Face: View {
    var bot: Bot?
    var size: CGFloat = 28
    var mood = "idle"
    var live = false
    @Environment(\.accessibilityReduceMotion) private var calm

    var body: some View {
        Group {
            if let e = Shapes.emoji(bot) {
                Text(e).font(.system(size: size * 0.72)).minimumScaleFactor(0.5)
            } else if live, !calm {
                // 空闲时只眨眼，不用画那么勤。
                TimelineView(.animation(minimumInterval: mood == "idle" || mood == "sleep" ? 1.0 / 20 : 1.0 / 60)) { draw($0.date.timeIntervalSinceReferenceDate, still: false) }
            } else { draw(0, still: true) }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }

    private func draw(_ t: Double, still: Bool) -> some View {
        let form = Shapes.form(bot), skin = Shapes.color(bot), eyes = bot?.color == "ink" ? Color.sheet : .white
        let hash: Int = (bot?.id ?? "").utf8.reduce(0) { ($0 &* 31 &+ Int($1)) % 430 }
        let pose = Pose(form, mood: mood, at: t, seed: Double(hash) / 100, still: still)
        return Canvas { g, s in
            g.translateBy(x: s.width / 2, y: s.height / 2)
            g.scaleBy(x: s.width / 112, y: s.height / 112)
            g.fill(Shapes.outline(pose.form, turn: pose.turn, scale: pose.scale, at: CGPoint(x: 0, y: pose.y)), with: .color(skin))
            let x = pose.look.x, y = pose.look.y - 4 + pose.y, line = StrokeStyle(lineWidth: 7, lineCap: .round)
            g.stroke(Shapes.eye(x - 11, y, open: pose.open, side: 1), with: .color(eyes), style: line)
            g.stroke(Shapes.eye(x + 11, y, open: pose.open, side: -1), with: .color(eyes), style: line)
        }
    }
}

/// 群的样子：成员缩成几个小形状。
struct Cluster: View {
    var bots: [Bot]
    var size: CGFloat = 46
    private static let spots: [[(CGFloat, CGFloat, CGFloat)]] = [
        [(0, 0, 1)], [(-24, -14, 0.56), (22, 16, 0.56)], [(0, -25, 0.5), (-26, 19, 0.5), (26, 19, 0.5)],
        [(-24, -24, 0.46), (24, -24, 0.46), (-24, 24, 0.46), (24, 24, 0.46)],
    ]

    var body: some View {
        let list = Array(bots.prefix(4))
        Canvas { g, s in
            g.translateBy(x: s.width / 2, y: s.height / 2)
            g.scaleBy(x: s.width / 112, y: s.height / 112)
            guard !list.isEmpty else { return }
            for (b, at) in zip(list, Cluster.spots[list.count - 1]) {
                g.fill(Shapes.outline(Shapes.radii[Shapes.form(b)]!, scale: at.2, at: CGPoint(x: at.0, y: at.1)), with: .color(Shapes.color(b)))
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}
