import Foundation

// 任务、成员现在是什么状态，全应用只在这里判断一次。和 frontend/js/status.js 说的话一致。

enum Tone: Sendable { case plain, run, ask, ok, bad }

struct JobState: Equatable, Sendable {
    var key: String
    var tone: Tone
    var text: String
    var now: String?
    var busy = false
}

enum Status {
    private static let chores = ["create_task": "在派活", "update_task": "在更新任务", "list_tasks": "在看任务", "remember": "在记下来", "forget": "在忘掉一条", "propose_common": "在提一条通识", "ask_user": "在想怎么问你"]

    /// 正在做什么，用人话说。调应用自己的命令时不露命令行。
    static func plain(_ s: String) -> String {
        if let r = s.range(of: #"KKBOTS_BIN\S*\s+tool\s+(\w+)"#, options: .regularExpression) {
            let word = s[r].split(whereSeparator: \.isWhitespace).last.map(String.init) ?? ""
            return chores[word] ?? "在想"
        }
        return s.hasPrefix("运行命令 ") ? "正在执行命令" : s
    }

    private static let asks = ["permission": "等你授权", "question": "想问你", "timeout": "没做完", "limit": "等你放行"]

    static func of(_ t: Job, in s: Snapshot, streams: [String: Stream]) -> JobState {
        switch t.childStatus {
        case "": break
        case "doing": return JobState(key: "doing", tone: .run, text: "子任务进行中")
        case "todo": return JobState(key: "todo", tone: .plain, text: "子任务在排队")
        default: return JobState(key: "waiting", tone: .ask, text: "子任务等你")
        }
        if let card = s.cards.first(where: { $0.taskId == t.id && $0.kind != "review" }) {
            return JobState(key: "waiting", tone: .ask, text: card.title.hasPrefix("这次没跑成") ? "出错了" : asks[card.kind] ?? "等你决定")
        }
        if let run = s.runs.first(where: { $0.taskId == t.id }) {
            switch run.status {
            case "running": return JobState(key: "doing", tone: .run, text: "进行中", now: doing(run, streams), busy: true)
            case "queued": return JobState(key: "todo", tone: .plain, text: "排队中")
            case "held": return JobState(key: "waiting", tone: .ask, text: "等你放行")
            default: break
            }
        }
        switch t.status {
        case "review": return JobState(key: "review", tone: .ask, text: "等你验收")
        case "waiting": return JobState(key: "waiting", tone: .ask, text: "等你决定")
        case "done": return t.dropped ? JobState(key: "dropped", tone: .plain, text: "没有采用") : JobState(key: "done", tone: .ok, text: "完成")
        case "doing": return JobState(key: "doing", tone: .run, text: "进行中")
        default: return JobState(key: "todo", tone: .plain, text: t.note == "已停止" ? "已停止" : "待办")
        }
    }

    static func doing(_ r: Run, _ streams: [String: Stream]) -> String? {
        let a = streams[r.id]?.activity ?? ""
        let s = plain(a.isEmpty ? r.activity : a)
        return s.isEmpty ? nil : s
    }

    // ---- 定时 ----

    private static let week = ["日", "一", "二", "三", "四", "五", "六"]

    static func when(_ r: Routine) -> String {
        if r.every > 0 { return "每 \(r.every) 小时" }
        if !r.date.isEmpty {
            let p = r.date.split(separator: "-").compactMap { Int($0) }
            return p.count == 3 ? "\(p[1])月\(p[2])日 \(r.time)，只做一次" : r.date
        }
        let d = Set(r.days)
        if d.isEmpty || d.count == 7 { return "每天 \(r.time)" }
        if d == [1, 2, 3, 4, 5] { return "工作日 \(r.time)" }
        return [1, 2, 3, 4, 5, 6, 0].filter(d.contains).map { "周" + week[$0] }.joined(separator: "、") + " " + r.time
    }

    // ---- 时间怎么说 ----

    static func ago(_ d: Date?, now: Date = Date()) -> String {
        guard let d = d.real else { return "" }
        let m = Int(now.timeIntervalSince(d) / 60)
        return m < 1 ? "刚刚" : m < 60 ? "\(m) 分钟前" : m < 1440 ? "\(m / 60) 小时前" : stamp(d, now: now)
    }

    static func stamp(_ d: Date?, now: Date = Date(), calendar: Calendar = .current) -> String {
        guard let d = d.real else { return "" }
        let c = calendar.dateComponents([.year, .month, .day, .hour, .minute], from: d)
        let hm = clock(c.hour ?? 0, c.minute ?? 0)
        if calendar.isDate(d, inSameDayAs: now) { return hm }
        if c.year == calendar.component(.year, from: now) { return "\(c.month ?? 0)月\(c.day ?? 0)日 \(hm)" }
        return "\(c.year ?? 0)-\(c.month ?? 0)-\(c.day ?? 0)"
    }

    /// 首页列表右上角的短时间。
    static func short(_ d: Date?, now: Date = Date(), calendar: Calendar = .current) -> String {
        guard let d = d.real else { return "" }
        let days = calendar.dateComponents([.day], from: calendar.startOfDay(for: d), to: calendar.startOfDay(for: now)).day ?? 0
        let c = calendar.dateComponents([.month, .day, .hour, .minute, .weekday], from: d)
        if days <= 0 { return clock(c.hour ?? 0, c.minute ?? 0) }
        if days == 1 { return "昨天" }
        if days < 7 { return "周" + week[((c.weekday ?? 1) - 1) % 7] }
        return "\(c.month ?? 0)/\(c.day ?? 0)"
    }

    static func day(_ d: Date, now: Date = Date(), calendar: Calendar = .current) -> String {
        if calendar.isDate(d, inSameDayAs: now) { return "今天" }
        if let y = calendar.date(byAdding: .day, value: -1, to: now), calendar.isDate(d, inSameDayAs: y) { return "昨天" }
        let c = calendar.dateComponents([.year, .month, .day], from: d)
        return c.year == calendar.component(.year, from: now) ? "\(c.month ?? 0) 月 \(c.day ?? 0) 日" : "\(c.year ?? 0) 年 \(c.month ?? 0) 月 \(c.day ?? 0) 日"
    }

    private static func clock(_ h: Int, _ m: Int) -> String { (h < 10 ? "0" : "") + "\(h):" + (m < 10 ? "0" : "") + "\(m)" }

    static func duration(_ seconds: TimeInterval) -> String {
        let s = max(0, Int(seconds))
        if s < 60 { return "\(s) 秒" }
        if s < 3600 { return "\(s / 60) 分" + (s % 60 > 0 ? " \(s % 60) 秒" : "钟") }
        return "\(s / 3600) 小时 \(s / 60 % 60) 分钟"
    }

    static func size(_ n: Int) -> String {
        n >= 1 << 20 ? "\(Double(n * 10 / (1 << 20)) / 10) MB" : n >= 1024 ? "\(n >> 10) KB" : "\(n) B"
    }
}
