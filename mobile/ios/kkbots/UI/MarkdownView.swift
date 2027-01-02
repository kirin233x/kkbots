import SwiftUI
import UIKit

/// 消息正文。拆好的结构存起来，滚动时不重新拆。
@MainActor
enum Parsed {
    private final class Box { let v: [Block]; init(_ v: [Block]) { self.v = v } }
    private static let cache: NSCache<NSString, Box> = { let c = NSCache<NSString, Box>(); c.countLimit = 400; return c }()

    static func blocks(_ text: String, _ names: [String], keep: Bool = true) -> [Block] {
        let key = (names.joined(separator: "\u{1}") + "\u{2}" + text) as NSString
        if let b = cache.object(forKey: key) { return b.v }
        let v = Markdown.parse(text, names: names)
        if keep { cache.setObject(Box(v), forKey: key) }
        return v
    }
}

struct MarkdownView: View {
    var text: String
    var names: [String] = []
    var hue: [String: Color] = [:]
    var live = false

    var body: some View { Blocks(list: Parsed.blocks(text, names, keep: !live), hue: hue) }
}

private struct Blocks: View {
    var list: [Block]
    var hue: [String: Color]

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(Array(list.enumerated()), id: \.offset) { BlockView(block: $0.element, hue: hue) }
        }
    }
}

private struct BlockView: View {
    var block: Block
    var hue: [String: Color]

    var body: some View {
        switch block {
        case let .para(t): line(t)
        case let .heading(n, t): line(t).font(n == 1 ? .title3.bold() : n == 2 ? .headline : .subheadline.bold()).foregroundStyle(Color.ink).padding(.top, 4)
        case let .code(lang, body): CodeBlock(lang: lang, code: body)
        case let .list(ordered, start, items): list(ordered, start, items)
        case let .table(head, rows): table(head, rows)
        case let .quote(inside):
            Blocks(list: inside, hue: hue).foregroundStyle(Color.muted).padding(.leading, 12)
                .overlay(alignment: .leading) { RoundedRectangle(cornerRadius: 2).fill(Color.fill2).frame(width: 3) }
        case .rule: Rectangle().fill(Color.hair).frame(height: 1).padding(.vertical, 4)
        }
    }

    private func line(_ t: [Inline]) -> some View {
        Text(Styled.make(t, hue)).lineSpacing(4).fixedSize(horizontal: false, vertical: true)
    }

    private func list(_ ordered: Bool, _ start: Int, _ items: [ListItem]) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(Array(items.enumerated()), id: \.offset) { i, it in
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Group {
                        if let on = it.checked { Image(systemName: on ? "checkmark.square.fill" : "square").foregroundStyle(on ? Color.accentText : .faint) }
                        else if ordered { Text("\(start + i).").monospacedDigit().foregroundStyle(Color.muted) }
                        else { Text("•").foregroundStyle(Color.faint) }
                    }
                    .frame(minWidth: 16, alignment: .leading)
                    VStack(alignment: .leading, spacing: 6) {
                        line(it.text)
                        if !it.inside.isEmpty { AnyView(Blocks(list: it.inside, hue: hue)) }
                    }
                }
            }
        }
    }

    private func table(_ head: [[Inline]], _ rows: [[[Inline]]]) -> some View {
        ScrollView(.horizontal, showsIndicators: false) {
            Grid(alignment: .leading, horizontalSpacing: 16, verticalSpacing: 8) {
                GridRow { ForEach(Array(head.enumerated()), id: \.offset) { Text(Styled.make($0.element, hue)).bold().fixedSize() } }
                ForEach(Array(rows.enumerated()), id: \.offset) { _, r in
                    Rectangle().fill(Color.hair).frame(height: 1).gridCellUnsizedAxes(.horizontal)
                    GridRow { ForEach(Array(r.enumerated()), id: \.offset) { Text(Styled.make($0.element, hue)).frame(maxWidth: 260, alignment: .leading) } }
                }
            }
            .font(.subheadline)
            .padding(12)
        }
        .background(Color.fill, in: .rect(cornerRadius: 12, style: .continuous))
    }
}

enum Styled {
    static func make(_ list: [Inline], _ hue: [String: Color]) -> AttributedString {
        var out = AttributedString()
        for x in list { out += one(x, hue) }
        return out
    }

    private static func one(_ x: Inline, _ hue: [String: Color]) -> AttributedString {
        switch x {
        case let .text(s): return AttributedString(s)
        case .br: return AttributedString("\n")
        case let .bold(l): return with(l, hue, .stronglyEmphasized)
        case let .italic(l): return with(l, hue, .emphasized)
        case let .strike(l): return with(l, hue, .strikethrough)
        case let .code(s):
            var a = AttributedString(s)
            a.inlinePresentationIntent = .code
            a.swiftUI.backgroundColor = Color.fill2
            return a
        case let .link(u, l):
            var a = make(l, hue)
            a.link = URL(string: u)
            a.swiftUI.foregroundColor = Color.accentText
            return a
        case let .mention(n):
            var a = AttributedString("@" + n)
            a.swiftUI.foregroundColor = hue[n] ?? Color.accentText
            a.inlinePresentationIntent = .stronglyEmphasized
            return a
        }
    }

    private static func with(_ l: [Inline], _ hue: [String: Color], _ how: InlinePresentationIntent) -> AttributedString {
        var a = make(l, hue)
        for r in a.runs { a[r.range].inlinePresentationIntent = (r.inlinePresentationIntent ?? []).union(how) }
        return a
    }
}

struct CodeBlock: View {
    var lang = ""
    var code: String
    @State private var copied = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text(lang.isEmpty ? "text" : lang).font(.caption).foregroundStyle(Color.faint)
                Spacer()
                Button {
                    UIPasteboard.general.string = code
                    Buzz.light()
                    copied = true
                    Task { try? await Task.sleep(for: .seconds(1.5)); copied = false }
                } label: { Image(systemName: copied ? "checkmark" : "doc.on.doc").font(.caption).foregroundStyle(copied ? Color.good : .muted).frame(width: 40, height: 32) }
                    .accessibilityLabel("复制代码")
            }
            .padding(.leading, 12)
            ScrollView(.horizontal, showsIndicators: false) {
                Text(code).font(.footnote.monospaced()).foregroundStyle(Color.words).lineSpacing(3).fixedSize().padding([.horizontal, .bottom], 12)
            }
        }
        .background(Color.fill, in: .rect(cornerRadius: 12, style: .continuous))
    }
}
