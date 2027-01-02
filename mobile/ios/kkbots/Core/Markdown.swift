import Foundation

// 很小的 Markdown 解析，规则和 frontend/js/markdown.js 一样。只拆结构，怎么画在 UI/MarkdownView.swift。

indirect enum Inline: Equatable, Sendable {
    case text(String)
    case bold([Inline])
    case italic([Inline])
    case strike([Inline])
    case code(String)
    case link(String, [Inline])
    case mention(String)
    case br
}

struct ListItem: Equatable, Sendable {
    var text: [Inline]
    var checked: Bool? // 待办的勾，普通条目没有
    var inside: [Block]
}

indirect enum Block: Equatable, Sendable {
    case para([Inline])
    case heading(Int, [Inline])
    case code(String, String) // 语言、内容
    case list(ordered: Bool, start: Int, [ListItem])
    case table([[Inline]], [[[Inline]]])
    case quote([Block])
    case rule
}

enum Markdown {
    private static func re(_ s: String) -> NSRegularExpression { try! NSRegularExpression(pattern: s) }
    private static let inlineRe = re(#"(`+)([\s\S]+?)\1|\*\*([^*]+?)\*\*|~~([^~]+?)~~|\*([^*\s][^*]*?)\*|\[([^\]]+)\]\(((?:https?|file)://[^\s)]+)\)|(https?://[^\s<>()，。；！？、"'「」]+)"#)
    private static let fenceRe = re(#"^\s*(```+|~~~+)\s*([\w+-]*)"#)
    private static let headRe = re(#"^(#{1,4})\s+(.*)$"#)
    private static let ruleRe = re(#"^\s*([-*_])(\s*\1){2,}\s*$"#)
    private static let itemRe = re(#"^(\s*)([-*+]|\d+[.)、])\s+(.*)$"#)
    private static let moreRe = re(#"^\s{2,}\S"#)
    private static let splitRe = re(#"^\s*\|?[\s:|-]+\|[\s:|-]*$"#)
    private static let quoteRe = re(#"^\s*>\s?"#)
    private static let boxRe = re(#"^\[([ xX])\]\s+(.*)$"#)

    private static func match(_ r: NSRegularExpression, _ s: String) -> [String?]? {
        let n = s as NSString
        guard let m = r.firstMatch(in: s, range: NSRange(location: 0, length: n.length)) else { return nil }
        return (0 ..< m.numberOfRanges).map { m.range(at: $0).location == NSNotFound ? nil : n.substring(with: m.range(at: $0)) }
    }

    static func parse(_ text: String, names: [String] = []) -> [Block] {
        blocks(text.replacingOccurrences(of: "\r\n", with: "\n").components(separatedBy: "\n"), names.filter { !$0.isEmpty }.sorted { $0.count > $1.count })
    }

    private static func blocks(_ lines: [String], _ names: [String]) -> [Block] {
        var out: [Block] = [], para: [Inline] = [], i = 0
        func flush() { if !para.isEmpty { out.append(.para(para)); para = [] } }
        while i < lines.count {
            let line = lines[i]
            if let f = match(fenceRe, line), let mark = f[1] {
                flush()
                var body: [String] = []
                i += 1
                while i < lines.count, !lines[i].trimmingCharacters(in: .whitespaces).hasPrefix(mark) { body.append(lines[i]); i += 1 }
                out.append(.code(f[2] ?? "", body.joined(separator: "\n")))
                i += 1
                continue
            }
            if let h = match(headRe, line) {
                flush()
                out.append(.heading(h[1]?.count ?? 1, inline(h[2] ?? "", names)))
            } else if match(ruleRe, line) != nil {
                flush()
                out.append(.rule)
            } else if match(itemRe, line) != nil {
                flush()
                var items: [Item] = []
                while i < lines.count {
                    if let m = match(itemRe, lines[i]) {
                        let mark = m[2] ?? "-"
                        items.append(Item(indent: (m[1] ?? "").replacingOccurrences(of: "\t", with: "  ").count, ordered: mark.first?.isNumber ?? false, start: Int(mark.prefix { $0.isNumber }) ?? 1, text: m[3] ?? ""))
                    } else if !items.isEmpty, match(moreRe, lines[i]) != nil {
                        items[items.count - 1].text += " " + lines[i].trimmingCharacters(in: .whitespaces)
                    } else if lines[i].trimmingCharacters(in: .whitespaces).isEmpty, i + 1 < lines.count, match(itemRe, lines[i + 1]) != nil {
                    } else { break }
                    i += 1
                }
                out.append(list(items, names))
                continue
            } else if line.contains("|"), i + 1 < lines.count, match(splitRe, lines[i + 1]) != nil {
                flush()
                let head = cells(line).map { inline($0, names) }
                var rows: [[[Inline]]] = []
                i += 2
                while i < lines.count, lines[i].contains("|") { rows.append(cells(lines[i]).map { inline($0, names) }); i += 1 }
                out.append(.table(head, rows))
                continue
            } else if match(quoteRe, line) != nil {
                flush()
                var body: [String] = []
                while i < lines.count, let m = match(quoteRe, lines[i]), let p = m[0] { body.append(String(lines[i].dropFirst(p.count))); i += 1 }
                out.append(.quote(blocks(body, names)))
                continue
            } else if line.trimmingCharacters(in: .whitespaces).isEmpty {
                flush()
            } else {
                if !para.isEmpty { para.append(.br) }
                para += inline(line, names)
            }
            i += 1
        }
        flush()
        return out
    }

    private struct Item { var indent: Int; var ordered: Bool; var start: Int; var text: String }

    private static func list(_ items: [Item], _ names: [String]) -> Block {
        var rows: [ListItem] = [], i = 0
        while i < items.count {
            let it = items[i]
            var inner: [Item] = []
            while i + 1 < items.count, items[i + 1].indent > it.indent { i += 1; inner.append(items[i]) }
            let box = match(boxRe, it.text)
            rows.append(ListItem(text: inline(box?[2] ?? it.text, names), checked: box.map { $0[1] != " " }, inside: inner.isEmpty ? [] : [list(inner, names)]))
            i += 1
        }
        return .list(ordered: items[0].ordered, start: items[0].start, rows)
    }

    private static func cells(_ line: String) -> [String] {
        var s = line.trimmingCharacters(in: .whitespaces)
        if s.hasPrefix("|") { s.removeFirst() }
        if s.hasSuffix("|") { s.removeLast() }
        return s.components(separatedBy: "|").map { $0.trimmingCharacters(in: .whitespaces) }
    }

    static func inline(_ text: String, _ names: [String]) -> [Inline] {
        let n = text as NSString
        var out: [Inline] = [], last = 0
        for m in inlineRe.matches(in: text, range: NSRange(location: 0, length: n.length)) {
            func g(_ i: Int) -> String? { m.range(at: i).location == NSNotFound ? nil : n.substring(with: m.range(at: i)) }
            out += mentions(n.substring(with: NSRange(location: last, length: m.range.location - last)), names)
            last = m.range.location + m.range.length
            if let s = g(2) { out.append(.code(s)) }
            else if let s = g(3) { out.append(.bold(inline(s, names))) }
            else if let s = g(4) { out.append(.strike(inline(s, names))) }
            else if let s = g(5) { out.append(.italic(inline(s, names))) }
            else if let s = g(6), let u = g(7) { out.append(u.hasPrefix("file://") ? .text(s) : .link(u, inline(s, names))) }
            else if let u = g(8) { out.append(.link(u, [.text(u)])) }
        }
        return out + mentions(n.substring(from: last), names)
    }

    /// 点名单独拆出来，好带上那个 bot 的颜色。
    static func mentions(_ text: String, _ names: [String]) -> [Inline] {
        if text.isEmpty { return [] }
        guard !names.isEmpty, text.contains("@") || text.contains("＠") else { return [.text(text)] }
        let c = Array(text)
        var out: [Inline] = [], last = 0, i = 0
        while i < c.count {
            if c[i] == "@" || c[i] == "＠" {
                let before = i > 0 ? c[i - 1] : " "
                let wordy = before.isASCII && (before.isLetter || before.isNumber || "._-".contains(before))
                if !wordy, let hit = names.first(where: { String(c[(i + 1)...].prefix($0.count)) == $0 }) {
                    if i > last { out.append(.text(String(c[last ..< i]))) }
                    out.append(.mention(hit))
                    i += hit.count + 1
                    last = i
                    continue
                }
            }
            i += 1
        }
        if last < c.count { out.append(.text(String(c[last...]))) }
        return out
    }

    private static let fenceStart = re(#"(?m)^\s*```"#)
    private static let loneRe = re(#"(^|\n)\s*([-*+]|\d+\.?|#{1,4}|>|`{1,2})[ ]*$"#)

    /// 还在往下写的：没写完的记号先藏着，写到一半的补上另一半，免得星号和竖线一闪一闪。
    static func mend(_ s: String) -> String {
        if fenceStart.numberOfMatches(in: s, range: NSRange(location: 0, length: (s as NSString).length)) % 2 == 1 { return s } // 代码块没收尾也照样画
        let cut = s.range(of: "\n\n", options: .backwards)?.upperBound ?? s.startIndex
        let head = String(s[..<cut])
        var tail = String(s[cut...])
        if tail.trimmingCharacters(in: .whitespaces).hasPrefix("|"), tail.filter({ $0 == "\n" }).count < 3 { return head } // 表格攒够两行再画
        tail = loneRe.stringByReplacingMatches(in: tail, range: NSRange(location: 0, length: (tail as NSString).length), withTemplate: "$1")
        for mark in ["`", "**", "~~"] where tail.components(separatedBy: mark).count % 2 == 0 {
            if tail.hasSuffix(mark) { tail.removeLast(mark.count) } else { tail += mark }
        }
        return head + tail
    }
}
