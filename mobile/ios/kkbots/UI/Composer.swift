import PhotosUI
import SwiftUI
import UIKit
import UniformTypeIdentifiers

/// 输入框。上面一条放引用、附件和点名的候选。
@MainActor
final class Composer: UIView, UITextViewDelegate, PHPickerViewControllerDelegate, UIDocumentPickerDelegate, UIImagePickerControllerDelegate, UINavigationControllerDelegate {
    private let chat: String
    private let store: Store
    weak var owner: UIViewController?
    var sent: (() -> Void)?

    private let box = PasteView()
    private let hint = UILabel()
    private let plus = UIButton(configuration: .plain())
    private let go = UIButton(configuration: .filled())
    private let halt = UIButton(configuration: .plain())
    private let paper = UIView()
    private let stack = UIStackView()
    private var strip: (UIView & UIContentView)?
    private var tall: NSLayoutConstraint!
    private var choices: [Choice] = []
    private var spot = NSRange() // 正在打的 @ 或 / 那一段
    private var busy = false
    private var asked = 0
    private var drawn: Strip?

    struct Choice: Identifiable, Equatable {
        var id: String
        var name: String
        var intro: String
        var bot: Bot?
        var skill = false
        var none = false
    }

    init(chat: String, store: Store) {
        self.chat = chat
        self.store = store
        super.init(frame: .zero)
        build()
    }

    @available(*, unavailable) required init?(coder _: NSCoder) { fatalError() }

    private func build() {
        backgroundColor = .kkSheet
        let line = UIView()
        line.backgroundColor = .kkLine
        // 键盘收起时，输入框到屏幕底之间也要有底色。
        let under = UIView()
        under.backgroundColor = .kkSheet

        paper.backgroundColor = .kkFill
        paper.layer.cornerRadius = 20
        paper.layer.cornerCurve = .continuous
        box.font = .preferredFont(forTextStyle: .body)
        box.adjustsFontForContentSizeCategory = true
        box.textColor = .kkText
        box.tintColor = .kkAccentText
        box.backgroundColor = .clear
        box.isScrollEnabled = false
        box.textContainerInset = UIEdgeInsets(top: 9, left: 10, bottom: 9, right: 10)
        box.delegate = self
        box.accessibilityLabel = "消息"
        box.pasted = { [weak self] in self?.add([$0]) }
        hint.font = box.font
        hint.adjustsFontForContentSizeCategory = true
        hint.textColor = .kkFaint

        plus.configuration?.image = UIImage(systemName: "plus", withConfiguration: UIImage.SymbolConfiguration(pointSize: 18, weight: .medium))
        plus.configuration?.baseForegroundColor = .kkMuted
        plus.accessibilityLabel = "加图片或文件"
        plus.showsMenuAsPrimaryAction = true
        plus.menu = UIMenu(children: [
            UIAction(title: "照片", image: UIImage(systemName: "photo")) { [weak self] _ in self?.pickPhotos() },
            UIAction(title: "拍照", image: UIImage(systemName: "camera"), attributes: UIImagePickerController.isSourceTypeAvailable(.camera) ? [] : .hidden) { [weak self] _ in self?.takePhoto() },
            UIAction(title: "文件", image: UIImage(systemName: "folder")) { [weak self] _ in self?.pickFiles() },
        ])
        go.configuration?.cornerStyle = .capsule
        go.configuration?.contentInsets = .zero
        go.addAction(UIAction { [weak self] _ in self?.press() }, for: .touchUpInside)
        halt.configuration?.image = UIImage(systemName: "stop.circle", withConfiguration: UIImage.SymbolConfiguration(pointSize: 20, weight: .regular))
        halt.configuration?.baseForegroundColor = .kkMuted
        halt.configuration?.contentInsets = .zero
        halt.accessibilityLabel = "停止"
        halt.isHidden = true
        halt.addAction(UIAction { [weak self] _ in self?.stop() }, for: .touchUpInside)

        let row = UIStackView(arrangedSubviews: [plus, paper, halt, go])
        row.alignment = .bottom
        row.spacing = 6
        stack.axis = .vertical
        stack.spacing = 8
        stack.addArrangedSubview(row)
        for v in [line, under, stack, box, hint] { v.translatesAutoresizingMaskIntoConstraints = false }
        for v in [under, line, stack] { addSubview(v) }
        paper.addSubview(box)
        paper.addSubview(hint)
        tall = box.heightAnchor.constraint(equalToConstant: 40)
        NSLayoutConstraint.activate([
            line.topAnchor.constraint(equalTo: topAnchor), line.leadingAnchor.constraint(equalTo: leadingAnchor), line.trailingAnchor.constraint(equalTo: trailingAnchor), line.heightAnchor.constraint(equalToConstant: 0.5),
            under.topAnchor.constraint(equalTo: bottomAnchor), under.leadingAnchor.constraint(equalTo: leadingAnchor), under.trailingAnchor.constraint(equalTo: trailingAnchor), under.heightAnchor.constraint(equalToConstant: 500),
            stack.topAnchor.constraint(equalTo: topAnchor, constant: 8), stack.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -8),
            stack.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 8), stack.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -12),
            plus.widthAnchor.constraint(equalToConstant: 40), plus.heightAnchor.constraint(equalToConstant: 40),
            go.widthAnchor.constraint(equalToConstant: 36), go.heightAnchor.constraint(equalToConstant: 40),
            halt.widthAnchor.constraint(equalToConstant: 36), halt.heightAnchor.constraint(equalToConstant: 40),
            box.topAnchor.constraint(equalTo: paper.topAnchor), box.bottomAnchor.constraint(equalTo: paper.bottomAnchor), box.leadingAnchor.constraint(equalTo: paper.leadingAnchor), box.trailingAnchor.constraint(equalTo: paper.trailingAnchor), tall,
            hint.leadingAnchor.constraint(equalTo: paper.leadingAnchor, constant: 15), hint.trailingAnchor.constraint(lessThanOrEqualTo: paper.trailingAnchor, constant: -10), hint.topAnchor.constraint(equalTo: paper.topAnchor, constant: 9),
        ])
    }

    // ---- 外面调的 ----

    func focus() { box.becomeFirstResponder() }

    /// 填进去，可以再改。已经写了的留着。
    func fill(_ t: String) {
        box.text = [box.text ?? "", t].filter { !$0.isEmpty }.joined(separator: "\n")
        changed()
        focus()
    }

    func restore() {
        box.text = store.drafts[chat] ?? ""
        changed()
    }

    func refresh(_ c: Chat) {
        busy = store.state?.runs.contains { $0.chatId == chat && ($0.status == "running" || $0.status == "queued") } ?? false
        hint.text = c.isGroup ? "交给\(store.bot(c.leader)?.name ?? "大家")，@ 找成员" : "和\(c.isGroup ? "" : store.bot(c.members.first ?? "")?.name ?? c.name)说点什么"
        // 没发出去的字会退回草稿。
        let d = store.drafts[chat] ?? ""
        if box.markedTextRange == nil, d != box.text, box.text.isEmpty { box.text = d; size() }
        drawStrip()
        buttons()
    }

    // ---- 打字 ----

    func textViewDidChange(_: UITextView) { changed() }

    func textViewDidChangeSelection(_: UITextView) { if box.markedTextRange == nil { suggest() } }

    func textViewDidEndEditing(_: UITextView) { asked += 1; choices = []; drawStrip() }

    private func changed() {
        store.setDraft(box.text, for: chat)
        size()
        buttons()
        if box.markedTextRange == nil { suggest() }
    }

    private func size() {
        hint.isHidden = !box.text.isEmpty
        guard box.bounds.width > 0 else { return setNeedsLayout() }
        let want = ceil(box.sizeThatFits(CGSize(width: box.bounds.width, height: .greatestFiniteMagnitude)).height), most = ceil((box.font?.lineHeight ?? 22) * 6) + 18
        let h = max(40, min(want, most))
        box.isScrollEnabled = want > most
        if tall.constant != h { tall.constant = h }
    }

    private var wide: CGFloat = 0
    override func layoutSubviews() {
        super.layoutSubviews()
        if box.bounds.width != wide { wide = box.bounds.width; size() }
    }

    private func buttons() {
        let files = store.trays[chat] ?? [], ready = !box.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !files.isEmpty
        let stopping = !ready && busy
        go.configuration?.image = UIImage(systemName: stopping ? "stop.fill" : "arrow.up", withConfiguration: UIImage.SymbolConfiguration(pointSize: stopping ? 13 : 16, weight: .bold))
        go.configuration?.baseBackgroundColor = stopping ? .kkText : .kkAccent
        go.configuration?.baseForegroundColor = stopping ? .kkSheet : .white
        go.configuration?.background.backgroundInsets = NSDirectionalEdgeInsets(top: 2, leading: 0, bottom: 2, trailing: 0)
        go.isEnabled = stopping || ready && files.allSatisfy { $0.file != nil }
        go.accessibilityLabel = stopping ? "停止" : "发送"
        let hide = !(ready && busy)
        if halt.isHidden != hide { halt.isHidden = hide }
    }

    private func press() {
        let text = box.text.trimmingCharacters(in: .whitespacesAndNewlines)
        if text.isEmpty, (store.trays[chat] ?? []).isEmpty { return stop() }
        Buzz.light()
        // 输入法里还没选定的字也算上。
        box.unmarkText()
        store.setDraft(box.text, for: chat)
        Task { await store.send(chat) }
        box.text = ""
        choices = []
        asked += 1
        size()
        buttons()
        drawStrip()
        sent?()
    }

    private func stop() {
        Buzz.light()
        Task { await store.act("stop", ["chatId": chat]) }
    }

    // ---- @ 和 / ----

    private static let at = try! NSRegularExpression(pattern: #"(?:^|[^A-Za-z0-9._-])([@＠][^\s@＠]{0,20})$"#)
    private static let slash = try! NSRegularExpression(pattern: #"(?:^|\s)(/[^\s/]{0,20})$"#)

    private func suggest() {
        guard let c = store.chat(chat), box.isFirstResponder else { return }
        asked += 1
        let me = asked, all = box.text as NSString, head = NSRange(location: 0, length: box.selectedRange.location)
        func found(_ r: NSRegularExpression) -> NSRange? { r.firstMatch(in: box.text, range: head)?.range(at: 1) }
        if let r = found(Composer.slash) {
            let q = all.substring(with: r).dropFirst().lowercased(), text = box.text ?? ""
            Task {
                guard let api = store.api, let list: [Skill] = try? await api.call("skillsFor", ["chatId": chat, "text": text]), me == asked else { return }
                var out = list.filter { q.isEmpty || $0.name.lowercased().contains(q) }.map { s in
                    Choice(id: s.id, name: s.name, intro: s.summary.isEmpty ? (store.bot(s.owner)?.name).map { $0 + "会的" } ?? "大家都会的" : s.summary, skill: true)
                }
                if out.isEmpty, q.isEmpty { out = [Choice(id: "none", name: "还没有技能", intro: "在电脑上新建，或者让它把做法存下来", none: true)] }
                offer(out, r)
            }
            return
        }
        if c.isGroup, let r = found(Composer.at) {
            let q = all.substring(with: r).dropFirst().lowercased()
            return offer(store.mentionable(c).filter { q.isEmpty || $0.name.lowercased().contains(q) }.map { Choice(id: $0.id, name: $0.name, intro: $0.intro, bot: store.bot($0.id)) }, r)
        }
        offer([], NSRange())
    }

    private func offer(_ list: [Choice], _ r: NSRange) {
        spot = r
        if choices != list { choices = list; drawStrip() }
    }

    private func pick(_ c: Choice) {
        choices = []
        defer { drawStrip() }
        guard !c.none, NSMaxRange(spot) <= (box.text as NSString).length else { return }
        let put = c.skill ? "用「\(c.name)」技能，" : "@\(c.name) "
        box.text = (box.text as NSString).replacingCharacters(in: spot, with: put)
        box.selectedRange = NSRange(location: spot.location + (put as NSString).length, length: 0)
        changed()
    }

    // ---- 上面那条 ----

    struct Strip: Equatable {
        var choices: [Choice]
        var reply: Store.Reply?
        var files: [Store.Tray]
        var empty: Bool { choices.isEmpty && reply == nil && files.isEmpty }
    }

    private func drawStrip() {
        let s = Strip(choices: choices, reply: store.replies[chat], files: store.trays[chat] ?? [])
        guard s != drawn else { return }
        drawn = s
        if s.empty {
            strip?.removeFromSuperview()
            strip = nil
            return
        }
        let conf = UIHostingConfiguration { StripView(s: s, pick: { [weak self] in self?.pick($0) }, unquote: { [store, chat] in store.replies[chat] = nil }, drop: { [store, chat] t in store.trays[chat]?.removeAll { $0.id == t.id } }) }.margins(.all, 0)
        if let strip { strip.configuration = conf; strip.invalidateIntrinsicContentSize(); return }
        let v = conf.makeContentView()
        v.backgroundColor = .clear
        stack.insertArrangedSubview(v, at: 0)
        strip = v
    }

    // ---- 附件 ----

    private enum Found { case data(String, Data), image(UIImage) }

    private func add(_ list: [Found]) {
        for f in list {
            switch f {
            case let .data(name, d): Task { await store.attach(name, d, to: chat) }
            case let .image(i):
                guard let d = i.jpegData(compressionQuality: 0.88) else { continue }
                let c = Calendar.current.dateComponents([.month, .day, .hour, .minute, .second], from: Date())
                Task { await store.attach("照片 \(c.month!)-\(c.day!) \(c.hour!).\(c.minute!).\(c.second!).jpg", d, to: chat) }
            }
        }
    }

    private func pickPhotos() {
        var conf = PHPickerConfiguration()
        conf.selectionLimit = 10
        conf.preferredAssetRepresentationMode = .compatible
        let p = PHPickerViewController(configuration: conf)
        p.delegate = self
        owner?.present(p, animated: true)
    }

    func picker(_ p: PHPickerViewController, didFinishPicking list: [PHPickerResult]) {
        p.dismiss(animated: true)
        for r in list {
            let item = r.itemProvider, name = item.suggestedName ?? "照片"
            // bot 认得的格式原样传，别的（比如实况、HEIC）转成 JPEG。视频按文件传。
            if let type = [UTType.png, .jpeg, .gif, .webP].first(where: { item.hasItemConformingToTypeIdentifier($0.identifier) }) {
                item.loadDataRepresentation(forTypeIdentifier: type.identifier) { [weak self] d, _ in
                    guard let d else { return }
                    Task { @MainActor in self?.add([.data(name + "." + (type.preferredFilenameExtension ?? "jpg"), d)]) }
                }
            } else if item.canLoadObject(ofClass: UIImage.self) {
                item.loadObject(ofClass: UIImage.self) { [weak self] i, _ in
                    guard let d = (i as? UIImage)?.jpegData(compressionQuality: 0.88) else { return }
                    Task { @MainActor in self?.add([.data(name + ".jpg", d)]) }
                }
            } else if item.hasItemConformingToTypeIdentifier(UTType.movie.identifier) {
                item.loadDataRepresentation(forTypeIdentifier: UTType.movie.identifier) { [weak self] d, _ in
                    guard let d else { return }
                    Task { @MainActor in self?.add([.data(name + ".mov", d)]) }
                }
            }
        }
    }

    private func takePhoto() {
        let p = UIImagePickerController()
        p.sourceType = .camera
        p.delegate = self
        owner?.present(p, animated: true)
    }

    func imagePickerController(_ p: UIImagePickerController, didFinishPickingMediaWithInfo info: [UIImagePickerController.InfoKey: Any]) {
        p.dismiss(animated: true)
        if let i = info[.originalImage] as? UIImage { add([.image(i)]) }
    }

    private func pickFiles() {
        let p = UIDocumentPickerViewController(forOpeningContentTypes: [.item], asCopy: true)
        p.allowsMultipleSelection = true
        p.delegate = self
        owner?.present(p, animated: true)
    }

    func documentPicker(_: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) {
        for u in urls {
            // 先看大小再读，别把内存撑爆。
            let size = (try? u.resourceValues(forKeys: [.fileSizeKey]))?.fileSize ?? 0
            if size > 30 << 20 { store.say("「\(u.lastPathComponent)」超过 30 MB"); continue }
            if let d = try? Data(contentsOf: u) { add([.data(u.lastPathComponent, d)]) } else { store.say("读不了「\(u.lastPathComponent)」") }
        }
    }

    /// 能贴图片的输入框。
    private final class PasteView: UITextView {
        var pasted: ((Found) -> Void)?

        override func canPerformAction(_ a: Selector, withSender s: Any?) -> Bool {
            a == #selector(paste(_:)) && UIPasteboard.general.hasImages || super.canPerformAction(a, withSender: s)
        }

        override func paste(_ s: Any?) {
            // 从表格、网页复制的文字常常附带一张图，有字就当文字贴。
            if !UIPasteboard.general.hasStrings, let i = UIPasteboard.general.image { pasted?(.image(i)) } else { super.paste(s) }
        }
    }
}

private struct StripView: View {
    var s: Composer.Strip
    var pick: (Composer.Choice) -> Void
    var unquote: () -> Void
    var drop: (Store.Tray) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if !s.choices.isEmpty {
                ScrollView {
                    VStack(spacing: 0) {
                        ForEach(s.choices) { c in
                            Button { pick(c) } label: {
                                HStack(spacing: 10) {
                                    if let b = c.bot { Face(bot: b, size: 26) } else { Image(systemName: c.id == "all" ? "person.2" : "book.closed").foregroundStyle(Color.muted).frame(width: 26) }
                                    Text(c.name).font(.subheadline.weight(.medium)).foregroundStyle(Color.ink).layoutPriority(1)
                                    Text(c.intro).font(.footnote).foregroundStyle(Color.faint)
                                    Spacer(minLength: 0)
                                }
                                .lineLimit(1).frame(height: 44).contentShape(.rect)
                            }.buttonStyle(.plain)
                        }
                    }.padding(.horizontal, 10)
                }
                .frame(height: min(CGFloat(s.choices.count), 4.5) * 44)
            }
            if let r = s.reply {
                HStack(spacing: 8) {
                    Capsule().fill(Color.accent).frame(width: 3, height: 30)
                    VStack(alignment: .leading, spacing: 1) {
                        Text("回复\(r.who)").font(.caption.weight(.semibold)).foregroundStyle(Color.accentText)
                        Text(r.text.replacingOccurrences(of: "\n", with: " ")).font(.footnote).foregroundStyle(Color.muted).lineLimit(1)
                    }
                    Spacer(minLength: 0)
                    Button(action: unquote) { Image(systemName: "xmark").font(.caption.bold()).foregroundStyle(Color.faint).frame(width: 40, height: 36) }.accessibilityLabel("不回复这条了")
                }.padding(.leading, 10)
            }
            if !s.files.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(s.files) { f in
                            HStack(spacing: 8) {
                                if f.file == nil { ProgressView().controlSize(.small) } else { Image(systemName: WorkKind.icon(f.name)).foregroundStyle(Color.accentText) }
                                VStack(alignment: .leading, spacing: 1) {
                                    Text(f.name).font(.footnote).foregroundStyle(Color.ink).lineLimit(1).truncationMode(.middle).frame(maxWidth: 150, alignment: .leading)
                                    Text(f.file == nil ? "正在传…" : Status.size(f.size)).font(.caption2).foregroundStyle(Color.faint)
                                }
                                Button { drop(f) } label: { Image(systemName: "xmark.circle.fill").foregroundStyle(Color.faint).frame(width: 30, height: 40) }.accessibilityLabel("去掉 \(f.name)")
                            }
                            .padding(.leading, 12).frame(height: 46).background(Color.fill, in: .rect(cornerRadius: 12, style: .continuous))
                        }
                    }.padding(.horizontal, 8)
                }.frame(height: 46)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
