import SwiftUI
import UIKit
import WebKit

enum WorkKind {
    static let names = ["page": "网页", "image": "图片", "pdf": "PDF", "doc": "文档", "table": "表格", "text": "文字", "other": "文件"]
    static func icon(_ name: String) -> String {
        switch (name as NSString).pathExtension.lowercased() {
        case "html", "htm": "globe"
        case "png", "jpg", "jpeg", "gif", "webp", "svg", "bmp", "heic": "photo"
        case "csv", "tsv", "xlsx", "xls": "tablecells"
        case "pdf": "doc.richtext"
        case "zip", "gz", "tar": "doc.zipper"
        case "mov", "mp4": "film"
        default: "doc.text"
        }
    }
}

/// 成果列表：一个会话里的，或者一个 bot 做的。
struct WorksView: View {
    var chat = ""
    var bot = ""
    @Environment(Store.self) private var store
    @State private var list: [Work]?
    @State private var only = ""

    var body: some View {
        let kinds = ["page", "image", "pdf", "doc", "table", "text", "other"].filter { k in list?.contains { $0.kind == k } ?? false }
        Page(title: (bot.isEmpty ? "" : store.name(bot) + "的") + "成果") {
            List {
                if kinds.count > 1 {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 8) {
                            ForEach([""] + kinds, id: \.self) { k in
                                Button(k.isEmpty ? "全部" : WorkKind.names[k]!) { only = k }.font(.footnote.weight(.medium)).buttonStyle(.plain)
                                    .foregroundStyle(only == k ? Color.white : .muted).padding(.horizontal, 14).frame(height: 34).background(only == k ? Color.accent : .fill, in: .capsule)
                            }
                        }
                    }.plainRow()
                }
                ForEach((list ?? []).filter { only.isEmpty || $0.kind == only }) { w in
                    Button { Root.shared.sheet(WorkView(id: w.id, name: w.name)) } label: {
                        HStack(spacing: 12) {
                            Image(systemName: WorkKind.icon(w.name)).font(.title3).foregroundStyle(Color.accentText).frame(width: 42, height: 42).background(Color.wash, in: .rect(cornerRadius: 12, style: .continuous))
                            VStack(alignment: .leading, spacing: 2) {
                                Text(w.name).foregroundStyle(Color.ink).lineLimit(1)
                                Text([bot.isEmpty ? store.name(w.botId) : "", WorkKind.names[w.kind] ?? "", Status.stamp(w.at), w.where].filter { !$0.isEmpty }.joined(separator: " · ")).font(.footnote).foregroundStyle(Color.faint).lineLimit(1)
                            }
                            Spacer(minLength: 0)
                        }.contentShape(.rect)
                    }.plainRow()
                }
            }
            .listStyle(.plain).scrollContentBackground(.hidden)
            .overlay {
                if list == nil { ProgressView() }
                else if list!.isEmpty { Text("还没有。它做出来的网页、图片、文档、表格会列在这里。").foregroundStyle(Color.faint).multilineTextAlignment(.center).padding(40) }
            }
        }
        .task(id: store.state?.tasks.count) { list = await store.get("works", ["chatId": chat, "id": bot]) ?? list ?? [] }
    }
}

/// 看一件成果。
struct WorkView: View {
    var id: String
    var name: String
    @Environment(Store.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var o: Opened?
    @State private var failed = false

    var body: some View {
        NavigationStack {
            Group {
                if let o { inside(o) } else if failed { blank("打不开。文件可能已经挪走了。") } else { ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity) }
            }
            .background(Color.sheet)
            .navigationTitle(o?.name ?? name).navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    if let o, !o.url.isEmpty || id.hasPrefix("f:") {
                        Button { Task { await Root.shared.share(o.url.isEmpty ? "/files/" + id.dropFirst(2) : o.url, o.name) } } label: { Image(systemName: "square.and.arrow.up") }.accessibilityLabel("分享")
                    }
                }
                ToolbarItem(placement: .topBarTrailing) { Button("关闭") { dismiss() } }
            }
        }
        .interactiveDismissDisabled(o?.kind == "page") // 网页自己要滚动，别一拉就关了
        .task { o = await store.get("openWork", ["id": id]); failed = o == nil }
    }

    private func blank(_ s: String) -> some View { Text(s).foregroundStyle(Color.faint).multilineTextAlignment(.center).padding(40).frame(maxWidth: .infinity, maxHeight: .infinity) }

    @ViewBuilder private func inside(_ o: Opened) -> some View {
        switch o.kind {
        case "page", "pdf": Cage(path: o.url).ignoresSafeArea(edges: .bottom)
        case "image": if o.name.lowercased().hasSuffix(".svg") { Cage(path: o.url).ignoresSafeArea(edges: .bottom) } else { Zoom(path: o.url).ignoresSafeArea(edges: .bottom) }
        case "doc": ScrollView { VStack(alignment: .leading, spacing: 12) { MarkdownView(text: o.text).foregroundStyle(Color.words).textSelection(.enabled); if o.cut { Text("太长了，只显示开头。").font(.footnote).foregroundStyle(Color.faint) } }.padding(18).frame(maxWidth: .infinity, alignment: .leading) }
        case "table": TableView(o: o)
        case "text": PickTextView.Selectable(text: o.text, mono: true, picked: .constant(""))
        default: blank("这种文件在这里看不了。可以分享到别的应用里打开。")
        }
    }
}

/// bot 做的网页。关在笼子里：只能看这一份成果的网址，碰不到手机的任何能力，也没有接口的令牌。
private struct Cage: UIViewRepresentable {
    var path: String
    @Environment(Store.self) private var store

    func makeUIView(context: Context) -> WKWebView {
        let conf = WKWebViewConfiguration()
        conf.websiteDataStore = .nonPersistent()
        conf.allowsInlineMediaPlayback = true
        let w = WKWebView(frame: .zero, configuration: conf)
        w.navigationDelegate = context.coordinator
        w.allowsLinkPreview = false
        w.isOpaque = false
        w.backgroundColor = .kkSheet
        if let base = store.api?.base.absoluteString, path.hasPrefix("/view/"), let u = URL(string: base + path) {
            context.coordinator.home = base + "/view/"
            w.load(URLRequest(url: u))
        }
        return w
    }

    func updateUIView(_: WKWebView, context _: Context) {}
    func makeCoordinator() -> Guard { Guard() }

    final class Guard: NSObject, WKNavigationDelegate {
        var home = ""
        func webView(_: WKWebView, decidePolicyFor a: WKNavigationAction) async -> WKNavigationActionPolicy {
            guard let u = a.request.url else { return .cancel }
            if u.absoluteString.hasPrefix(home) || ["about", "blob", "data"].contains(u.scheme) { return .allow }
            // 页面里的外链在浏览器里开，只有手指点的才算。
            if a.navigationType == .linkActivated { await Root.shared.browse(u) }
            else if let f = a.targetFrame, !f.isMainFrame, u.scheme == "https" { return .allow }
            return .cancel
        }
    }
}

/// 能放大的图。双击放大缩小。
private struct Zoom: UIViewRepresentable {
    var path: String
    @Environment(Store.self) private var store

    func makeUIView(context _: Context) -> Pane {
        let p = Pane()
        let api = store.api, path = path
        Task { if let d = try? await api?.file(path), let i = UIImage(data: d) { p.show(i) } }
        return p
    }

    func updateUIView(_: Pane, context _: Context) {}

    final class Pane: UIScrollView, UIScrollViewDelegate {
        private let image = UIImageView()
        private var size = CGSize.zero

        init() {
            super.init(frame: .zero)
            delegate = self
            maximumZoomScale = 6
            showsVerticalScrollIndicator = false
            showsHorizontalScrollIndicator = false
            image.contentMode = .scaleAspectFit
            addSubview(image)
            let twice = UITapGestureRecognizer(target: self, action: #selector(tap))
            twice.numberOfTapsRequired = 2
            addGestureRecognizer(twice)
        }

        @available(*, unavailable) required init?(coder _: NSCoder) { fatalError() }

        func show(_ i: UIImage) { image.image = i; size = .zero; setNeedsLayout() }
        func viewForZooming(in _: UIScrollView) -> UIView? { image }

        override func layoutSubviews() {
            super.layoutSubviews()
            if size != bounds.size { size = bounds.size; zoomScale = 1; image.frame = bounds; contentSize = bounds.size }
        }

        @objc private func tap(_ g: UITapGestureRecognizer) {
            if zoomScale > 1 { return setZoomScale(1, animated: true) }
            let p = g.location(in: image), w = bounds.width / 3, h = bounds.height / 3
            zoom(to: CGRect(x: p.x - w / 2, y: p.y - h / 2, width: w, height: h), animated: true)
        }
    }
}

private struct TableView: View {
    var o: Opened
    @State private var rows: [[String]] = []

    var body: some View {
        let wide = rows.prefix(50).map(\.count).max() ?? 1
        ScrollView([.horizontal, .vertical]) {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(Array(rows.enumerated()), id: \.offset) { i, r in
                    HStack(spacing: 0) {
                        ForEach(0 ..< wide, id: \.self) { k in
                            Text(k < r.count ? r[k] : "").font(i == 0 ? .footnote.bold() : .footnote).foregroundStyle(i == 0 ? Color.ink : .words).lineLimit(3)
                                .padding(.horizontal, 10).padding(.vertical, 8).frame(width: 132, alignment: .leading)
                        }
                    }
                    .background(i == 0 ? Color.fill : .clear)
                    Rectangle().fill(Color.hair).frame(width: CGFloat(wide) * 132, height: 0.5)
                }
                if rows.count >= 1000 || o.cut { Text("太长了，只显示前面 \(rows.count) 行。").font(.footnote).foregroundStyle(Color.faint).padding(12) }
            }
        }
        .task { rows = Sheet.rows(o.text, separator: o.name.lowercased().hasSuffix(".tsv") ? "\t" : ",") }
    }
}
