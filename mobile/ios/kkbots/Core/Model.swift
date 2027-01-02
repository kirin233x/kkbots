import Foundation

// 电脑发来的数据。字段和 internal/model、internal/core 里的一一对应，只留手机用得上的。

// ---- 缺了、是 null 都当空的 ----

@propertyWrapper struct Many<T: Codable & Equatable & Sendable>: Codable, Equatable, Sendable {
    var wrappedValue: [T]
    init(wrappedValue: [T]) { self.wrappedValue = wrappedValue }
    init(from d: Decoder) throws { wrappedValue = try d.singleValueContainer().decode([T].self) }
    func encode(to e: Encoder) throws { var c = e.singleValueContainer(); try c.encode(wrappedValue) }
}

@propertyWrapper struct Str: Codable, Equatable, Sendable, Hashable {
    var wrappedValue: String
    init(wrappedValue: String) { self.wrappedValue = wrappedValue }
    init(from d: Decoder) throws { wrappedValue = try d.singleValueContainer().decode(String.self) }
    func encode(to e: Encoder) throws { var c = e.singleValueContainer(); try c.encode(wrappedValue) }
}

@propertyWrapper struct Flag: Codable, Equatable, Sendable {
    var wrappedValue: Bool
    init(wrappedValue: Bool) { self.wrappedValue = wrappedValue }
    init(from d: Decoder) throws { wrappedValue = try d.singleValueContainer().decode(Bool.self) }
    func encode(to e: Encoder) throws { var c = e.singleValueContainer(); try c.encode(wrappedValue) }
}

@propertyWrapper struct Num: Codable, Equatable, Sendable {
    var wrappedValue: Int
    init(wrappedValue: Int) { self.wrappedValue = wrappedValue }
    init(from d: Decoder) throws { wrappedValue = try d.singleValueContainer().decode(Int.self) }
    func encode(to e: Encoder) throws { var c = e.singleValueContainer(); try c.encode(wrappedValue) }
}

extension KeyedDecodingContainer {
    func decode<T>(_ t: Many<T>.Type, forKey k: Key) throws -> Many<T> { try decodeIfPresent(t, forKey: k) ?? Many(wrappedValue: []) }
    func decode(_ t: Str.Type, forKey k: Key) throws -> Str { try decodeIfPresent(t, forKey: k) ?? Str(wrappedValue: "") }
    func decode(_ t: Flag.Type, forKey k: Key) throws -> Flag { try decodeIfPresent(t, forKey: k) ?? Flag(wrappedValue: false) }
    func decode(_ t: Num.Type, forKey k: Key) throws -> Num { try decodeIfPresent(t, forKey: k) ?? Num(wrappedValue: 0) }
}

// ---- 数据 ----

struct Bot: Codable, Equatable, Identifiable, Sendable {
    var id: String
    @Str var name: String
    @Str var avatar: String
    @Str var color: String
    @Str var intro: String
    @Str var backend: String
    @Str var model: String
    @Str var effort: String
    @Str var workdir: String
}

struct Chat: Codable, Equatable, Identifiable, Sendable {
    var id: String
    @Str var kind: String
    @Str var name: String
    @Many var members: [String]
    @Str var leader: String
    @Num var readSeq: Int
    @Num var clearedSeq: Int
    @Num var lastSeq: Int
    var lastAt: Date?
    @Str var preview: String
    @Str var parent: String
    @Str var folder: String
    var pinned: Date?
    var isGroup: Bool { kind == "group" }
}

struct Folder: Codable, Equatable, Identifiable, Sendable {
    var id: String
    @Str var name: String
}

struct Attachment: Codable, Equatable, Identifiable, Sendable, Hashable {
    var id: String
    var name: String
    var size: Int
    var type: String
    var isImage: Bool { ["image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp"].contains(type) }
}

struct Routine: Codable, Equatable, Identifiable, Sendable {
    @Str var id: String
    @Str var chatId: String
    @Str var botId: String
    @Str var title: String
    @Str var detail: String
    @Str var time: String
    @Many var days: [Int]
    @Str var date: String
    @Num var every: Int
    @Flag var on: Bool
    var next: Date?
}

struct Card: Codable, Equatable, Sendable {
    @Str var status: String
    @Str var title: String
    @Str var detail: String
    @Str var category: String
    @Many var options: [String]
    @Str var answer: String
    var routine: Routine?
    @Str var soul: String
    @Str var ask: String
    @Many var tasks: [String]
}

struct Message: Codable, Equatable, Identifiable, Sendable {
    @Num var seq: Int
    var id: String
    @Str var chatId: String
    @Str var sender: String
    @Str var kind: String
    @Str var text: String
    @Many var files: [Attachment]
    var card: Card?
    @Str var taskId: String
    @Str var runId: String
    @Str var rootId: String
    @Str var replyTo: String
    @Str var quote: String
    @Flag var live: Bool
    var created: Date?
    var isMine: Bool { sender == "user" }
}

struct ChangedFile: Codable, Equatable, Sendable {
    @Str var path: String
    @Str var old: String
    @Str var status: String
    @Num var add: Int
    @Num var del: Int
    @Flag var binary: Bool
}

struct Change: Codable, Equatable, Sendable {
    @Str var dir: String
    @Str var after: String
    @Many var files: [ChangedFile]
    @Num var more: Int
    @Flag var mixed: Bool
}

struct TaskCopy: Codable, Equatable, Sendable { @Str var path: String }

struct Job: Codable, Equatable, Identifiable, Sendable {
    @Many var merged: [Job]
    @Str var parentId: String
    @Str var childStatus: String
    var id: String
    @Num var num: Int
    @Str var chatId: String
    @Str var title: String
    @Str var detail: String
    @Str var assignee: String
    @Str var creator: String
    @Str var status: String
    @Str var rootId: String
    @Str var result: String
    @Str var note: String
    @Str var lastRun: String
    @Flag var changed: Bool
    @Many var changes: [Change]
    var copy: TaskCopy?
    @Flag var dropped: Bool
    @Flag var trusted: Bool
    @Flag var merging: Bool
    var created: Date?
    var updated: Date?

    /// 改了几个文件。
    var fileCount: Int { changes.reduce(0) { $0 + $1.files.count + $1.more } }
}

struct Step: Codable, Equatable, Sendable {
    var at: Date?
    @Str var action: String
}

struct Run: Codable, Equatable, Identifiable, Sendable {
    @Many var following: [String]
    @Str var watcher: String
    var watchedAt: Date?
    var id: String
    @Str var botId: String
    @Str var chatId: String
    @Str var taskId: String
    @Str var rootId: String
    @Str var kind: String
    @Str var status: String
    @Str var activity: String
    var after: Date?
    var created: Date?
    var started: Date?
    var ended: Date?
    @Many var steps: [Step] // 刚结束的才带
}

struct Pending: Codable, Equatable, Identifiable, Sendable {
    @Num var seq: Int
    var id: String
    @Str var chatId: String
    @Str var kind: String
    @Str var botId: String
    @Str var runId: String
    @Str var taskId: String
    @Str var rootId: String
    @Str var title: String
    var at: Date?
}

struct Settings: Codable, Equatable, Sendable {
    @Str var userName: String
    @Flag var careful: Bool
}

struct Backend: Codable, Equatable, Sendable {
    @Str var id: String
    @Str var name: String
}

struct Trust: Codable, Equatable, Sendable { @Num var notes: Int }

struct Snapshot: Codable, Equatable, Sendable {
    @Many var recent: [Run]
    @Many var bots: [Bot]
    @Many var chats: [Chat]
    @Many var tasks: [Job]
    @Many var runs: [Run]
    @Many var routines: [Routine]
    @Many var folders: [Folder]
    @Many var cards: [Pending]
    @Many var backends: [Backend]
    var trusts: [String: Trust]?
    var settings: Settings
}

struct Stream: Codable, Equatable, Sendable {
    @Many var steps: [Step]
    @Str var runId: String
    @Str var chatId: String
    @Str var botId: String
    @Str var taskId: String
    @Str var text: String
    @Str var activity: String
    @Str var msgId: String
}

struct Hello: Codable, Sendable {
    var state: Snapshot
    @Many var streams: [Stream]
}

struct Event: Codable, Sendable {
    @Str var type: String
    var state: Snapshot?
    var message: Message?
    var stream: Stream?
}

struct Skill: Codable, Equatable, Identifiable, Sendable {
    @Str var name: String
    @Str var summary: String
    @Str var owner: String
    var id: String { owner + "/" + name }
}

struct BotFiles: Codable, Equatable, Sendable {
    @Str var soul: String
    @Str var memory: String
    @Many var skills: [Skill]
}

struct Hit: Codable, Equatable, Identifiable, Sendable {
    var id: String
    @Str var chatId: String
    @Num var seq: Int
    @Str var sender: String
    @Str var text: String
    var created: Date?
}

struct Work: Codable, Equatable, Identifiable, Sendable {
    var id: String
    @Str var name: String
    @Str var kind: String
    @Str var `where`: String
    @Num var size: Int
    @Str var botId: String
    @Str var chatId: String
    @Str var msgId: String
    var at: Date?
}

struct Opened: Codable, Equatable, Sendable {
    @Str var name: String
    @Str var kind: String
    @Num var size: Int
    @Str var text: String
    @Flag var cut: Bool
    @Str var url: String
}

struct Patch: Codable, Sendable { @Str var text: String }
struct Words: Codable, Sendable { @Str var text: String }
struct Made: Codable, Sendable { @Str var id: String }

// ---- 时间 ----

enum Clock {
    /// Go 写出来的时间：秒后面可能有 0 到 9 位小数，末尾是 Z 或时差。一天能来几万个，自己拆比系统的快得多。
    static func parse(_ s: String) -> Date? {
        let b = Array(s.utf8)
        guard b.count >= 20 else { return nil }
        func n(_ from: Int, _ len: Int) -> Int? {
            var v = 0
            for i in from ..< from + len {
                guard i < b.count, b[i] >= 48, b[i] <= 57 else { return nil }
                v = v * 10 + Int(b[i] - 48)
            }
            return v
        }
        guard let y = n(0, 4), let mo = n(5, 2), let d = n(8, 2), let h = n(11, 2), let mi = n(14, 2), let se = n(17, 2) else { return nil }
        if y <= 1 { return nil } // Go 的零值
        var i = 19, frac = 0.0, scale = 0.1
        if b[i] == 46 {
            i += 1
            while i < b.count, b[i] >= 48, b[i] <= 57 { frac += Double(b[i] - 48) * scale; scale /= 10; i += 1 }
        }
        var off = 0
        if i < b.count, b[i] == 43 || b[i] == 45 {
            guard let oh = n(i + 1, 2), let om = n(i + 4, 2) else { return nil }
            off = (oh * 60 + om) * 60 * (b[i] == 45 ? -1 : 1)
        }
        // 从公历日期算天数。
        let yy = mo <= 2 ? y - 1 : y, era = yy / 400, yoe = yy - era * 400
        let doy = (153 * (mo + (mo > 2 ? -3 : 9)) + 2) / 5 + d - 1, doe = yoe * 365 + yoe / 4 - yoe / 100 + doy
        let days = era * 146097 + doe - 719468
        return Date(timeIntervalSince1970: Double(days * 86400 + h * 3600 + mi * 60 + se - off) + frac)
    }

    static let decoder: JSONDecoder = {
        let d = JSONDecoder()
        d.dateDecodingStrategy = .custom { x in
            let s = try x.singleValueContainer().decode(String.self)
            return parse(s) ?? .distantPast
        }
        return d
    }()
}

extension Date {
    /// 零值当没有。
    var real: Date? { self == .distantPast ? nil : self }
}
extension Optional where Wrapped == Date {
    var real: Date? { flatMap(\.real) }
}
