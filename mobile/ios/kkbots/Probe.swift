#if DEBUG
import WebKit

/// 量手感用的，只在调试版里、给了 KKBOTS_PROBE 才装。逐帧记页面几处的位置，看有没有往回跳、掉了多少帧。
final class Probe: NSObject, WKScriptMessageHandler {
    private let path: String
    private init(_ path: String) { self.path = path }

    static func install(_ c: WKUserContentController) {
        guard let path = ProcessInfo.processInfo.environment["KKBOTS_PROBE"] else { return }
        c.add(Probe(path), name: "probe")
        c.addUserScript(WKUserScript(source: script, injectionTime: .atDocumentEnd, forMainFrameOnly: true))
    }

    func userContentController(_: WKUserContentController, didReceive m: WKScriptMessage) {
        guard let s = m.body as? String, let d = (s + "\n").data(using: .utf8) else { return }
        if let h = FileHandle(forWritingAtPath: path) {
            h.seekToEndOfFile()
            h.write(d)
            try? h.close()
        } else { try? d.write(to: URL(fileURLWithPath: path)) }
    }

    // 位置一动就开始记，停下 400 毫秒算一段，报这一段的帧数、掉帧、往回跳的次数和幅度。
    private static let script = """
    (() => {
      const spots = { 聊天页: ['.sheet', 'x'], 首页: ['.home', 'x'], 输入框: ['.composer-wrap', 'y'], 顶栏: ['.sheet .top', 'y'], 首页标题: ['.home-top', 'y'], 弹窗: ['.modal', 'y'] }
      const run = {}
      let last = performance.now()
      const tick = now => {
        const gap = now - last
        last = now
        for (const [name, [sel, axis]] of Object.entries(spots)) {
          const el = document.querySelector(sel)
          if (!el) { delete run[name]; continue }
          const v = el.getBoundingClientRect()[axis], r = run[name] ||= { v, at: 0 }
          if (Math.abs(v - r.v) > .5) {
            r.seg ||= { from: r.v, n: 0, drop: 0, worst: 0, turns: 0, back: 0, dir: 0, t: now }
            const d = Math.sign(v - r.v)
            if (r.seg.dir && d !== r.seg.dir) { r.seg.turns++; r.seg.back = Math.max(r.seg.back, Math.abs(v - r.v)) }
            r.seg.dir = d
            r.at = now
          }
          if (r.seg) {
            r.seg.n++
            if (gap > 25) r.seg.drop++
            r.seg.worst = Math.max(r.seg.worst, gap)
            if (now - r.at > 400) {
              const s = r.seg
              window.webkit.messageHandlers.probe.postMessage(JSON.stringify({ 哪里: name, 从: Math.round(s.from), 到: Math.round(v), 毫秒: Math.round(r.at - s.t), 帧: s.n, 掉帧: s.drop, 最长: Math.round(s.worst), 回头: s.turns, 幅度: Math.round(s.back) }))
              delete r.seg
            }
          }
          r.v = v
        }
        requestAnimationFrame(tick)
      }
      requestAnimationFrame(tick)
      window.kkMark = s => window.webkit.messageHandlers.probe.postMessage('## ' + s)
    })()
    """
}
#endif
