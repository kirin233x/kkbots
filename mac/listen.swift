// 语音转文字的小助手，只用 macOS 自带的 Speech 框架。
// 由 kkbots 启动：一行一个 JSON 往外报，标准输入来一行（或关掉）就收尾退出。
//   kkbots-listen [--lang zh-CN] [容易听错的词…]    用麦克风听
//   kkbots-listen --check                            只报这台机器的状态，马上退出
//   kkbots-listen --from 一段音频 [--lang zh-CN]     没有麦克风时，拿一段音频听一遍来自检
//
// 往外报的，一行一个：
//   {"level":0.3}                      音量，0 到 1
//   {"listening":true,"local":true}    开始听了。local 为真表示只在本机识别，不联网
//   {"text":"到现在为止听到的"}
//   {"problem":"听不了的原因"}          有才报
//   {"done":true}                      结束了，之后不会再有
import AVFoundation
import Foundation
import Speech

// ---- 往外报 ----

private let pen = NSLock()
func emit(_ o: [String: Any]) {
    guard var d = try? JSONSerialization.data(withJSONObject: o) else { return }
    d.append(10)
    // 音频线程和主线程都会报，一次只让一个写整行，免得两行搅在一起。
    pen.lock()
    FileHandle.standardOutput.write(d)
    pen.unlock()
}

private var over = false
/// 收尾：先报原因（有的话），再报结束，然后退出。只会走一遍。
func quit(_ problem: String? = nil) -> Never {
    if !over {
        over = true
        if let problem { emit(["problem": problem]) }
        emit(["done": true])
    }
    exit(problem == nil ? 0 : 1)
}

struct Trouble: Error {
    let message: String
}

let noMic = "没找到麦克风。接上耳麦或 USB 麦克风后再按一次"
let assistant = "kAFAssistantErrorDomain" // 系统自带的识别服务报错用的名字

// ---- 比较、拼接听到的字 ----

/// 去掉标点和空白，用来比较两段字是不是同一段。
func plain(_ s: String) -> String {
    String(s.unicodeScalars.filter {
        !CharacterSet.punctuationCharacters.contains($0) && !CharacterSet.whitespacesAndNewlines.contains($0) && !CharacterSet.symbols.contains($0)
    })
}

/// 两段字接在一起。两边都是英文或数字时中间加个空格，中文直接接。
func joined(_ a: String, _ b: String) -> String {
    let word: (Character) -> Bool = { $0.isASCII && ($0.isLetter || $0.isNumber) }
    guard let x = a.last, let y = b.first, word(x), word(y) else { return a + b }
    return a + " " + b
}

// ---- 音量 ----

/// Meter 算音量报给界面画波动。哪个线程调都行。
final class Meter {
    private let lock = NSLock()
    private var shown = Date.distantPast    // 上次报音量的时间
    private var loudAt = Date.distantPast   // 上次有声音的时间
    private var fedAt = Date.distantPast    // 上次进来声音的时间，安静时也在更新
    private var ever = false

    var loud: Date { lock.lock(); defer { lock.unlock() }; return loudAt }
    var fed: Date { lock.lock(); defer { lock.unlock() }; return fedAt }
    var heard: Bool { lock.lock(); defer { lock.unlock() }; return ever }

    func hear(_ buffer: AVAudioPCMBuffer) {
        guard let data = buffer.floatChannelData?[0], buffer.frameLength > 0 else { return }
        var sum: Float = 0
        for i in 0..<Int(buffer.frameLength) { sum += data[i] * data[i] }
        let level = min(1, (sum / Float(buffer.frameLength)).squareRoot() * 12)
        lock.lock()
        let fresh = Date().timeIntervalSince(shown) > 0.1
        if fresh { shown = Date() }
        fedAt = Date()
        if level > 0.06 { loudAt = Date(); ever = true }
        lock.unlock()
        if fresh { emit(["level": Double(level)]) }
    }
}

// ---- 识别 ----

/// Ears 把一段段声音交给系统识别，边听边把字报上去。声音从哪来它不管。
/// 除了 feed，都只在主线程调。
final class Ears {
    let recognizer: SFSpeechRecognizer
    let words: [String]
    let report: (String) -> Void   // 到现在为止听到的全部
    let notice: () -> Void         // 本机识别不行，换成联网的了
    var onEnd: (() -> Void)?       // 最后的结果到了
    var onFail: ((String) -> Void)? // 彻底听不了

    private(set) var local: Bool // 这一会儿是不是只在本机识别
    private(set) var started = false
    private(set) var ended = false
    private(set) var closing = false
    private(set) var last = Date() // 上一次来结果的时间
    private var request: SFSpeechAudioBufferRecognitionRequest?
    private let gate = NSLock() // request 会被音频线程读到
    private var task: SFSpeechRecognitionTask?
    private var generation = 0
    private var settled = "" // 前面几段已经收好的
    private var current = "" // 正在说的这一段
    private var piece = ""   // 最近收好的那段，去过标点
    private var kept = ""    // 最近收好的那段，原文
    private var glue = 0     // 接上去时中间加了几个空格
    private var stumbles = 0 // 接二连三出错几次了

    init(recognizer: SFSpeechRecognizer, words: [String], report: @escaping (String) -> Void, notice: @escaping () -> Void) {
        self.recognizer = recognizer
        self.words = words
        self.report = report
        self.notice = notice
        local = recognizer.supportsOnDeviceRecognition
    }

    var text: String { joined(settled, current) }

    /// 开一段新的识别。能在本机就只在本机，不把声音发出去。
    func open() {
        guard !ended, !closing else { return }
        let r = SFSpeechAudioBufferRecognitionRequest()
        r.shouldReportPartialResults = true
        r.taskHint = .dictation
        r.contextualStrings = words
        r.requiresOnDeviceRecognition = local
        if #available(macOS 13, *) { r.addsPunctuation = true }
        gate.lock()
        request = r
        gate.unlock()
        started = true
        generation += 1
        let g = generation
        task = recognizer.recognitionTask(with: r) { [weak self] result, error in
            DispatchQueue.main.async { self?.step(g, result, error) }
        }
    }

    /// 喂一段声音。哪个线程调都行。
    func feed(_ buffer: AVAudioPCMBuffer) {
        gate.lock()
        let r = request
        gate.unlock()
        r?.append(buffer)
    }

    /// 不再有声音了。最后的结果来了就调 onEnd，不来也不干等。
    func close() {
        guard !ended, !closing else { return }
        closing = true
        gate.lock()
        request?.endAudio()
        gate.unlock()
        if !started { return finish() }
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { [weak self] in self?.finish() }
    }

    private func finish() {
        guard !ended else { return }
        ended = true
        task?.cancel()
        onEnd?()
    }

    private func step(_ g: Int, _ result: SFSpeechRecognitionResult?, _ error: Error?) {
        guard g == generation, !ended else { return }
        if let result { take(result) }
        guard !ended, let error else { return }
        task = nil
        if closing { return finish() } // 收尾时来的错不算事，听到的字已经报过了
        recover(error as NSError)
    }

    private func take(_ r: SFSpeechRecognitionResult) {
        let text = r.bestTranscription.formattedString
        let gap = Date().timeIntervalSince(last)
        last = Date()
        stumbles = 0
        var a = plain(current)
        let b = plain(text)
        // 收早了，系统其实还在那一段上往下说：拿回来接着改。
        if a.isEmpty, !kept.isEmpty, b.count > piece.count, b.hasPrefix(piece) {
            settled = String(settled.dropLast(glue + kept.count))
            current = kept
            a = piece
        }
        if !a.isEmpty, !b.isEmpty {
            // 安静了一会儿，系统把这一段收定了，下一段会从头给。先把这段收好，不然会被下一段顶掉。
            if r.speechRecognitionMetadata != nil, a == b { return settle(current, final: r.isFinal) }
            // 字忽然少了一大半，而且隔了一阵才来、或者和前面接不上：是另起了一段。
            if b.count * 2 < a.count, gap > 1 || !a.hasPrefix(b) { settle(current, final: false) }
        }
        // 收尾的结果只是把刚收好的那段再说一遍，或者把它改了：前者不用管，后者用新的换掉旧的。
        // 两种情况下 current 都是空的，直接当新的一段接上去会重复。
        if r.isFinal, plain(current).isEmpty, !kept.isEmpty, b != piece { settled = String(settled.dropLast(glue + kept.count)) }
        if !(r.isFinal && plain(current).isEmpty && b == piece) { current = text }
        settle("", final: r.isFinal)
    }

    /// text 不空就把它收进 settled；final 表示这一段识别结束了，看还要不要接着听。
    private func settle(_ text: String, final: Bool) {
        if !text.isEmpty { keep(text) }
        report(self.text)
        guard final else { return }
        task = nil
        if !current.isEmpty { keep(current); report(self.text) }
        closing ? finish() : reopen(after: 0.2)
    }

    private func keep(_ text: String) {
        let whole = joined(settled, text)
        glue = whole.count - settled.count - text.count
        settled = whole
        piece = plain(text)
        kept = text
        current = ""
    }

    /// 听到一半出错：另开一段接着听。本机识别不行就换成联网的再试，还不行才说听不了。
    private func recover(_ e: NSError) {
        // 安静了一会儿，系统会自己收掉这一段，接着听就是。
        if e.domain == assistant, e.code == 1110 || e.code == 1101 { return reopen(after: 1) }
        stumbles += 1
        if stumbles >= 3 {
            guard local else {
                onFail?("语音识别现在用不了。检查一下网络，或者过一会儿再试")
                return
            }
            local = false
            stumbles = 0
            notice()
            return reopen(after: 0.5)
        }
        reopen(after: 0.6 * Double(stumbles))
    }

    private func reopen(after seconds: Double) {
        DispatchQueue.main.asyncAfter(deadline: .now() + seconds) { [weak self] in self?.open() }
    }
}

// ---- 听一次 ----

/// Session 是听一次：声音从麦克风或一段音频来，交给 Ears，该停就停。只在主线程调。
final class Session {
    let ears: Ears
    let meter = Meter()
    private var engine: AVAudioEngine?
    private var ticker: Timer?
    private var began = Date()
    private var closing = false
    private var why: String? // 停下来的原因，收尾时一起报

    init(ears: Ears) {
        self.ears = ears
        ears.onEnd = { [weak self] in self?.leave(self?.reason()) }
        ears.onFail = { [weak self] problem in self?.leave(problem) }
    }

    private func take(_ buffer: AVAudioPCMBuffer) {
        meter.hear(buffer)
        ears.feed(buffer)
    }

    /// 用麦克风听。没有麦克风、打不开，都在这里以错误报出来。
    func mic() throws {
        guard let device = AVCaptureDevice.default(for: .audio) else { throw Trouble(message: noMic) }
        let engine = AVAudioEngine()
        let input = engine.inputNode
        // 用麦克风自己的格式装采集。指定别的格式，和设备对不上时系统会直接把程序杀掉。
        input.installTap(onBus: 0, bufferSize: 2048, format: nil) { [weak self] buffer, _ in self?.take(buffer) }
        engine.prepare()
        do { try engine.start() } catch {
            input.removeTap(onBus: 0)
            throw Trouble(message: "麦克风「\(device.localizedName)」打不开。看看是不是被别的程序占着，或者换一个输入设备")
        }
        self.engine = engine
        began = Date()
    }

    /// 把一段音频按实时速度喂进去，自检用。
    func replay(_ url: URL) throws {
        let file = try AVAudioFile(forReading: url)
        let format = file.processingFormat
        began = Date()
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            // 中途要停，整个程序就退出了，这里不用管。
            while let buffer = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 4800) {
                do { try file.read(into: buffer) } catch { break }
                if buffer.frameLength == 0 { break }
                self?.take(buffer)
                Thread.sleep(forTimeInterval: Double(buffer.frameLength) / format.sampleRate)
            }
            // 结尾补一小段安静：系统要听到后面没声了，才肯把最后几个字吐出来。
            if let hush = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 4800) {
                hush.frameLength = 4800
                if let p = hush.floatChannelData?[0] { for i in 0..<4800 { p[i] = 0 } }
                for _ in 0..<10 {
                    self?.take(hush)
                    Thread.sleep(forTimeInterval: Double(hush.frameLength) / format.sampleRate)
                }
            }
            DispatchQueue.main.async { self?.finish() }
        }
    }

    /// 开始盯着：太久没声音、麦克风中途不出声、听得太久，都该停。
    func watch() {
        ticker = Timer.scheduledTimer(withTimeInterval: 0.5, repeats: true) { [weak self] _ in self?.tick() }
    }

    private func tick() {
        guard !closing else { return }
        let now = Date()
        let running = now.timeIntervalSince(began)
        if meter.fed == .distantPast {
            // 按下去好一会儿了一点声音都没有：设备没接好。
            if running > 4 { return finish("麦克风没有声音进来。换一个输入设备再试") }
        } else if now.timeIntervalSince(meter.fed) > 3 {
            // 听到一半不出声了：设备被拔了，或者被别的程序占着。
            return finish(ears.text.isEmpty ? "麦克风中途不出声了。看看是不是被拔了，或者被别的程序占着" : nil)
        }
        let idle = now.timeIntervalSince(max(meter.loud, ears.last, began))
        if meter.heard || !ears.text.isEmpty {
            // 说过话了：安静 8 秒就停。
            if idle > 8 { return finish(nil) }
        } else if idle > 15 {
            // 一直没听到声音，等够了就走。
            return finish("没听到声音")
        }
        if running > 300 { return finish(nil) } // 最多听五分钟
    }

    /// 不听了。让识别把最后一点结果报完再退出：刚说完话就停，系统还要一两秒才把字吐完。
    func finish(_ problem: String? = nil) {
        guard !closing else { return }
        closing = true
        if why == nil { why = problem }
        ticker?.invalidate()
        guard ears.started else { return leave(reason()) } // 还没开始听，比如在等权限
        let lag = max(0, 2 - Date().timeIntervalSince(meter.loud))
        DispatchQueue.main.asyncAfter(deadline: .now() + lag) { [weak self] in
            self?.engine?.stop()
            self?.ears.close()
        }
    }

    /// 停下来时报的原因：自己带一条；什么都没听到也要说一声。
    private func reason() -> String? {
        if let why { return why }
        guard ears.text.isEmpty else { return nil }
        return meter.heard ? "没听清，再试一次" : "没听到声音"
    }

    private func leave(_ problem: String?) {
        closing = true
        quit(problem)
    }
}

// ---- 入口 ----

/// 麦克风的错换成人话。
func say(_ error: Error) -> String { (error as? Trouble)?.message ?? "麦克风打不开，再试一次" }

var lang = "zh-CN", check = false, from = ""
var words: [String] = []
var args = Array(CommandLine.arguments.dropFirst())
while !args.isEmpty {
    switch args.removeFirst() {
    case "--lang": if !args.isEmpty { lang = args.removeFirst() }
    case "--check": check = true
    case "--from": if !args.isEmpty { from = args.removeFirst() }
    case let a: words.append(a)
    }
}

guard let recognizer = SFSpeechRecognizer(locale: Locale(identifier: lang)) else { quit("系统不支持识别这种语言") }
if check {
    emit(["ok": true, "available": recognizer.isAvailable, "local": recognizer.supportsOnDeviceRecognition,
          "speech": SFSpeechRecognizer.authorizationStatus().rawValue,
          "microphone": AVCaptureDevice.authorizationStatus(for: .audio).rawValue,
          "mic": AVCaptureDevice.default(for: .audio)?.localizedName ?? ""])
    exit(0)
}

var said = ""
let session = Session(ears: Ears(recognizer: recognizer, words: words, report: { text in
    if text != said {
        said = text
        emit(["text": text])
    }
}, notice: { emit(["listening": true, "local": false]) }))

if !from.isEmpty {
    // 自检不放权限对话框：没授权就直接说。
    guard SFSpeechRecognizer.authorizationStatus() == .authorized else { quit("还没有语音识别权限。先在应用里按一次话筒") }
    do { try session.replay(URL(fileURLWithPath: from)) } catch { quit("这段音频读不了") }
    emit(["listening": true, "local": session.ears.local])
    session.ears.open()
    session.watch()
} else {
    // 先确认有麦克风，再去要权限：没有麦克风的机器不该弹权限。
    if AVCaptureDevice.default(for: .audio) == nil { quit(noMic) }
    SFSpeechRecognizer.requestAuthorization { status in
        DispatchQueue.main.async {
            switch status {
            case .authorized: break
            case .denied: quit("没有语音识别权限。到「系统设置 → 隐私与安全性 → 语音识别」里打开 kkbots")
            default: quit("这台 Mac 的设置不允许 kkbots 用语音识别")
            }
            AVCaptureDevice.requestAccess(for: .audio) { ok in
                DispatchQueue.main.async {
                    guard ok else { quit("没有麦克风权限。到「系统设置 → 隐私与安全性 → 麦克风」里打开 kkbots") }
                    guard recognizer.isAvailable else { quit("语音识别现在用不了，检查一下网络") }
                    do { try session.mic() } catch { quit(say(error)) }
                    emit(["listening": true, "local": session.ears.local])
                    session.ears.open()
                    session.watch()
                }
            }
        }
    }
    // 标准输入来一行（或者关掉）就是不听了。回放音频时读完自己会停，不用盯着。
    DispatchQueue.global().async {
        _ = readLine()
        DispatchQueue.main.async { session.finish() }
    }
}
RunLoop.main.run()
