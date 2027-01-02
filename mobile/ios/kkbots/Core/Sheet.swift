import Foundation

enum Sheet {
    /// 拆 CSV。引号里的逗号和换行不算分隔。
    static func rows(_ text: String, separator: Character = ",", most: Int = 1000) -> [[String]] {
        var out: [[String]] = [], row: [String] = [], cell = "", quoted = false
        // Swift 把 \r\n 当成一个字，先拆开。
        let c = Array(text.replacingOccurrences(of: "\r\n", with: "\n"))
        var i = 0
        while i < c.count, out.count < most {
            if quoted {
                if c[i] != "\"" { cell.append(c[i]) }
                else if i + 1 < c.count, c[i + 1] == "\"" { cell.append("\""); i += 1 }
                else { quoted = false }
            } else if c[i] == "\"", cell.isEmpty { quoted = true }
            else if c[i] == separator { row.append(cell); cell = "" }
            else if c[i] == "\n" { row.append(cell); cell = ""; out.append(row); row = [] }
            else { cell.append(c[i]) }
            i += 1
        }
        if !cell.isEmpty || !row.isEmpty, out.count < most { row.append(cell); out.append(row) }
        return out
    }
}
