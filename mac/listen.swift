// 语音转文字的小助手，只用 macOS 自带的 Speech 框架。
// 由 kkbots 启动：一行一个 JSON 往外报，标准输入来一行（或关掉）就收尾退出。
//   kkbots-listen [--lang zh-CN] [--check] [容易听错的词…]
import AVFoundation
import Foundation
import Speech

func emit(_ o: [String: Any]) {
    guard var d = try? JSONSerialization.data(withJSONObject: o) else { return }
    d.append(10)
    FileHandle.standardOutput.write(d)
}

func quit(_ problem: String? = nil) -> Never {
    if let problem { emit(["problem": problem]) }
    emit(["done": true])
    exit(problem == nil ? 0 : 1)
}

final class Listener {
    let recognizer: SFSpeechRecognizer
    let words: [String]
    let engine = AVAudioEngine()
    let request = SFSpeechAudioBufferRecognitionRequest()
    var task: SFSpeechRecognitionTask?
    var settled = "" // 前面几段已经定下来的
    var current = "" // 正在说的这一段
    var ending = false
    var quiet: Timer?

    init(_ recognizer: SFSpeechRecognizer, _ words: [String]) {
        self.recognizer = recognizer
        self.words = words
    }

    func start() {
        request.shouldReportPartialResults = true
        request.taskHint = .dictation
        request.contextualStrings = words
        // 能在本机识别就不把声音发出去。
        request.requiresOnDeviceRecognition = recognizer.supportsOnDeviceRecognition
        if #available(macOS 13, *) { request.addsPunctuation = true }

        let input = engine.inputNode
        let format = input.outputFormat(forBus: 0)
        guard format.sampleRate > 0, format.channelCount > 0 else { quit("没找到麦克风") }
        var last = Date.distantPast
        input.installTap(onBus: 0, bufferSize: 2048, format: format) { [request] buffer, _ in
            request.append(buffer)
            guard Date().timeIntervalSince(last) > 0.1, let data = buffer.floatChannelData?[0], buffer.frameLength > 0 else { return }
            last = Date()
            var sum: Float = 0
            for i in 0..<Int(buffer.frameLength) { sum += data[i] * data[i] }
            let level = min(1, (sum / Float(buffer.frameLength)).squareRoot() * 12)
            emit(["level": Double(level)])
        }
        engine.prepare()
        do { try engine.start() } catch { quit("麦克风打不开：\(error.localizedDescription)") }
        emit(["listening": true, "local": recognizer.supportsOnDeviceRecognition])
        wait(15)

        task = recognizer.recognitionTask(with: request) { [weak self] result, error in
            DispatchQueue.main.async { self?.heard(result, error) }
        }
    }

    func heard(_ result: SFSpeechRecognitionResult?, _ error: Error?) {
        if let result {
            let text = result.bestTranscription.formattedString
            // 停顿之后系统会从头开始给，前面那段要自己留着。
            if !current.isEmpty, text.count * 2 < current.count, !current.hasPrefix(text) {
                settled += current
            }
            current = text
            emit(["text": settled + current])
            if result.speechRecognitionMetadata != nil, !result.isFinal {
                settled += current
                current = ""
            }
            if result.isFinal { quit() }
            wait(8)
        }
        if error != nil {
            if ending || !(settled + current).isEmpty { quit() }
            quit("没听清，再试一次")
        }
    }

    /// 安静这么久就自己停。
    func wait(_ seconds: Double) {
        quiet?.invalidate()
        quiet = Timer.scheduledTimer(withTimeInterval: seconds, repeats: false) { [weak self] _ in
            guard let self else { return }
            if (self.settled + self.current).isEmpty { quit("没听到声音") }
            self.finish()
        }
    }

    func finish() {
        if ending { return }
        ending = true
        quiet?.invalidate()
        engine.stop()
        engine.inputNode.removeTap(onBus: 0)
        request.endAudio()
        // 等最后一点结果，等不到就算了。
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { quit() }
    }
}

var lang = "zh-CN", check = false
var words: [String] = []
var args = Array(CommandLine.arguments.dropFirst())
while !args.isEmpty {
    let a = args.removeFirst()
    switch a {
    case "--lang": if !args.isEmpty { lang = args.removeFirst() }
    case "--check": check = true
    default: words.append(a)
    }
}

guard let recognizer = SFSpeechRecognizer(locale: Locale(identifier: lang)) else { quit("系统不支持识别这种语言") }
if check {
    emit(["ok": true, "available": recognizer.isAvailable, "local": recognizer.supportsOnDeviceRecognition,
          "speech": SFSpeechRecognizer.authorizationStatus().rawValue,
          "microphone": AVCaptureDevice.authorizationStatus(for: .audio).rawValue])
    exit(0)
}

let listener = Listener(recognizer, words)
SFSpeechRecognizer.requestAuthorization { status in
    DispatchQueue.main.async {
        guard status == .authorized else { quit("没有语音识别权限。到「系统设置 → 隐私与安全性 → 语音识别」里打开 kkbots") }
        AVCaptureDevice.requestAccess(for: .audio) { ok in
            DispatchQueue.main.async {
                guard ok else { quit("没有麦克风权限。到「系统设置 → 隐私与安全性 → 麦克风」里打开 kkbots") }
                guard recognizer.isAvailable else { quit("语音识别现在用不了，检查一下网络") }
                listener.start()
            }
        }
    }
}
DispatchQueue.global().async {
    _ = readLine()
    DispatchQueue.main.async {
        if listener.task == nil { quit() }
        listener.finish()
    }
}
RunLoop.main.run()
