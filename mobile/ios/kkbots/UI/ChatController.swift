import SwiftUI
import UIKit

/// 聊天。
///
/// 列表上下颠倒着放：最新的一条是第 0 行，贴着输入框。这样新消息、边写边长高、键盘起落都不用去追滚动位置，
/// 往上翻时取更早的消息也不会把眼前的推走。改的时候守住三条：
/// 1. 高度只在 merge 和 type 里变，变完立刻把位置对好。单元格自己不许改高度。
/// 2. 手指按着或还在滑的时候，不动他正在看的内容，停下来再补。
/// 3. 列表顶上多出一截在屏幕外（spare），动画途中那里的行不会提前消失。
@MainActor
final class ChatController: UIViewController, UITableViewDelegate, UIGestureRecognizerDelegate {
    let id: String
    private let store: Store
    private let table = UITableView(frame: .zero, style: .plain)
    private var source: UITableViewDiffableDataSource<Int, String>!
    private let composer: Composer
    private let titles = TitleView()
    private let down = UIButton(configuration: .filled())
    private var hero: (UIView & UIContentView)?
    private var rows: [Row] = [] // 新的在前
    private var index: [String: Row] = [:]
    private var held = false // 有更新没补上
    private var loaded = false
    private var heights: [String: CGFloat] = [:]
    private var flash: String?
    private var want: (id: String, seq: Int)?
    private var typed: [String: Double] = [:] // 正在一个个放出来的，放到第几个字
    private var clock: CADisplayLink?
    private var last: CFTimeInterval = 0
    private var ticker: Timer?
    private var drawn = "" // 顶栏按钮现在是什么样
    private static let spare: CGFloat = 480

    init(_ id: String, store: Store, focus: (id: String, seq: Int)?) {
        self.id = id
        self.store = store
        want = focus
        composer = Composer(chat: id, store: store)
        super.init(nibName: nil, bundle: nil)
        hidesBottomBarWhenPushed = true
    }

    @available(*, unavailable) required init?(coder _: NSCoder) { fatalError() }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .kkSheet
        view.clipsToBounds = true
        navigationItem.largeTitleDisplayMode = .never
        navigationItem.titleView = titles
        titles.addAction(UIAction { [weak self] _ in self?.showInfo() }, for: .touchUpInside)
        setUpTable()
        setUpDown()

        composer.translatesAutoresizingMaskIntoConstraints = false
        composer.owner = self
        composer.sent = { [weak self] in self?.toBottom() }
        view.addSubview(composer)
        table.translatesAutoresizingMaskIntoConstraints = false
        down.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            composer.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            composer.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            composer.bottomAnchor.constraint(equalTo: view.keyboardLayoutGuide.topAnchor), // 键盘起落由系统带着走
            table.topAnchor.constraint(equalTo: view.topAnchor, constant: -Self.spare),
            table.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            table.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            table.bottomAnchor.constraint(equalTo: composer.topAnchor),
            down.trailingAnchor.constraint(equalTo: view.trailingAnchor, constant: -14),
            down.bottomAnchor.constraint(equalTo: composer.topAnchor, constant: -12),
            down.widthAnchor.constraint(equalToConstant: 40),
            down.heightAnchor.constraint(equalToConstant: 40),
        ])
        follow { [weak self] in
            guard let self else { return false }
            refresh()
            return true
        }
        if store.messages[id] == nil { Task { await store.load(id) } }
    }

    private func setUpTable() {
        table.transform = CGAffineTransform(scaleX: 1, y: -1)
        table.backgroundColor = .clear
        table.separatorStyle = .none
        table.allowsSelection = true
        table.delegate = self
        table.estimatedRowHeight = 72
        table.keyboardDismissMode = .interactive
        table.contentInsetAdjustmentBehavior = .never
        table.automaticallyAdjustsScrollIndicatorInsets = false
        table.scrollsToTop = false
        table.selfSizingInvalidation = .disabled
        table.register(UITableViewCell.self, forCellReuseIdentifier: "row")
        #if compiler(>=6.2)
        // 列表是倒着的，系统给滚动边缘加的虚化会跑到另一头。
        if #available(iOS 26, *) { table.topEdgeEffect.isHidden = true; table.bottomEdgeEffect.isHidden = true }
        #endif
        source = UITableViewDiffableDataSource(tableView: table) { [weak self] table, path, key in
            let cell = table.dequeueReusableCell(withIdentifier: "row", for: path)
            self?.fill(cell, key)
            return cell
        }
        view.addSubview(table)
        let swipe = UIPanGestureRecognizer(target: self, action: #selector(pull))
        swipe.delegate = self
        table.addGestureRecognizer(swipe)
    }

    private func setUpDown() {
        down.configuration?.image = UIImage(systemName: "chevron.down", withConfiguration: UIImage.SymbolConfiguration(pointSize: 14, weight: .semibold))
        down.configuration?.baseBackgroundColor = .kkPop
        down.configuration?.baseForegroundColor = .kkMuted
        down.configuration?.cornerStyle = .capsule
        down.layer.shadowColor = UIColor.black.cgColor
        down.layer.shadowOpacity = 0.14
        down.layer.shadowRadius = 10
        down.layer.shadowOffset = CGSize(width: 0, height: 3)
        down.accessibilityLabel = "到最新的消息"
        down.alpha = 0
        down.addAction(UIAction { [weak self] _ in self?.toBottom() }, for: .touchUpInside)
        view.addSubview(down)
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        let top = Self.spare + view.safeAreaInsets.top + 8
        if table.contentInset.bottom != top {
            let pinned = atBottom
            table.contentInset = UIEdgeInsets(top: 10, left: 0, bottom: top, right: 0)
            table.verticalScrollIndicatorInsets = UIEdgeInsets(top: 4, left: 0, bottom: top, right: 0)
            if pinned { table.contentOffset.y = -10 }
        }
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        store.open = id
        composer.restore()
        // 「几分钟没动静」这类话靠时间变。
        ticker = Timer.scheduledTimer(withTimeInterval: 3, repeats: true) { [weak self] _ in Task { @MainActor in self?.headline() } }
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        if store.open == id { store.open = nil }
        ticker?.invalidate()
        clock?.invalidate()
        clock = nil
    }

    // ---- 顶上 ----

    private func showInfo() { Root.shared.sheet(InfoView(chat: id), half: true) }

    private func headline() {
        guard let c = store.chat(id), let s = store.state else { return }
        let trusted = s.trusts?[id] != nil
        let run = s.runs.first { $0.chatId == id && $0.status == "running" }
        var sub = "", tone = Tone.plain
        if !store.online { sub = "没连上电脑，正在找…" }
        else if trusted { sub = "放手中" }
        else if c.isGroup {
            let a = store.activity(c)
            if !a.caption.isEmpty { sub = a.caption; tone = a.tone }
            else if c.parent.isEmpty { sub = c.members.map { store.name($0) }.joined(separator: "、") }
            else { sub = store.chatName(c.parent) + "的话题" }
        } else if let run {
            sub = Status.doing(run, store.streams) ?? "在想"
            tone = .run
        } else { sub = c.parent.isEmpty ? store.bot(c.members.first ?? "")?.intro ?? "" : store.chatName(c.parent) + "的话题" }
        titles.set(c.name, sub, tone)
    }

    private func buttons(_ c: Chat) {
        let trusted = store.state?.trusts?[id] != nil
        let open = store.state?.tasks.filter { $0.chatId == id && !["done", "dropped"].contains(store.status($0).key) }.count ?? 0
        // 没变就别动，重建会把正打开的菜单关掉。
        let now = "\(trusted) \(open > 0 ? open : 0) \(c.lastSeq > 0) \(c.name)"
        guard now != drawn else { return }
        drawn = now
        let tasks = UIBarButtonItem(image: UIImage(systemName: open > 0 ? "checklist.unchecked" : "checklist"), primaryAction: UIAction(image: UIImage(systemName: open > 0 ? "checklist.unchecked" : "checklist")) { [weak self] _ in
            guard let self else { return }
            Root.shared.sheet(TasksView(chat: id))
        })
        tasks.accessibilityLabel = open > 0 ? "任务，\(open) 件没做完" : "任务"
        var items = [UIAction(title: trusted ? "收回放手" : "放手：不问我，做完再汇总", image: UIImage(systemName: "moon")) { [store, id] _ in Task { await store.act("setTrust", ["chatId": id, "yes": !trusted]) } }]
        if c.lastSeq > 0 { items.append(UIAction(title: "开个新话题", image: UIImage(systemName: "plus.bubble")) { [store, id] _ in Task { await Actions.newTopic(id, store) } }) }
        if !c.parent.isEmpty { items.append(UIAction(title: "给话题改名", image: UIImage(systemName: "pencil")) { [store] _ in Actions.rename(c, store) }) }
        if c.isGroup { items.append(UIAction(title: "工作动态", image: UIImage(systemName: "waveform.path.ecg")) { [id] _ in Root.shared.sheet(ActivityView(chat: id), half: true) }) }
        items.append(UIAction(title: "成果", image: UIImage(systemName: "shippingbox")) { [id] _ in Root.shared.sheet(WorksView(chat: id)) })
        items.append(UIAction(title: "详情", image: UIImage(systemName: "info.circle")) { [weak self] _ in self?.showInfo() })
        let more = UIBarButtonItem(image: UIImage(systemName: "ellipsis.circle"), menu: UIMenu(children: items))
        more.accessibilityLabel = "更多"
        navigationItem.rightBarButtonItems = [more, tasks]
    }

    // ---- 列表 ----

    private func refresh() {
        guard let c = store.chat(id) else { return Root.shared.back() }
        headline()
        buttons(c)
        composer.refresh(c)
        guard let list = store.messages[id] else { return }
        if showHero(c, list.isEmpty) { return }
        merge()
    }

    private func showHero(_ c: Chat, _ empty: Bool) -> Bool {
        if !empty || !store.rows(c).isEmpty {
            hero?.removeFromSuperview()
            hero = nil
            return false
        }
        loaded = true
        guard hero == nil else { return true }
        let v = UIHostingConfiguration { HeroView(chat: c) { [weak self] in self?.composer.fill($0) }.environment(store) }.margins(.all, 0).makeContentView()
        v.backgroundColor = .clear
        v.translatesAutoresizingMaskIntoConstraints = false
        view.insertSubview(v, belowSubview: composer)
        NSLayoutConstraint.activate([
            v.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            v.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            v.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor),
            v.bottomAnchor.constraint(equalTo: composer.topAnchor),
        ])
        hero = v
        return true
    }

    private var atBottom: Bool { table.contentOffset.y <= -table.contentInset.top + 30 }
    private var touching: Bool { table.isTracking || table.isDragging || table.isDecelerating }

    private func merge() {
        guard let c = store.chat(id) else { return }
        var seen = Set<String>()
        let new = Array(store.rows(c).reversed()).filter { seen.insert($0.id).inserted }
        if new == rows { return settle() }
        let old = index, first = !loaded
        // 正在看历史、手指还在动：只在更早的那头加东西时才动手。
        if !first, !atBottom, touching {
            let seen = (table.indexPathsForVisibleRows?.last?.row ?? 0) + 1
            if Array(new.prefix(seen)) != Array(rows.prefix(seen)) { held = true; return }
        }
        held = false
        loaded = true
        // 看着的时候新来的话，一个个字放出来。已经在放的接着放。
        for r in new {
            guard case let .theirs(m, _, _, _, _, _) = r.kind, m.card == nil, !m.text.isEmpty else { continue }
            if typed[r.id] == nil, !first, old[r.id] == nil || text(old[r.id]) != m.text && m.live, m.text.count < 4000, !UIAccessibility.isReduceMotionEnabled { typed[r.id] = Double(text(old[r.id]).count) }
        }
        shift {
            rows = new
            index = Dictionary(uniqueKeysWithValues: new.map { ($0.id, $0) })
            var s = NSDiffableDataSourceSnapshot<Int, String>()
            s.appendSections([0])
            s.appendItems(new.map(\.id))
            s.reconfigureItems(new.filter { old[$0.id] != nil && old[$0.id] != $0 }.map(\.id))
            source.apply(s, animatingDifferences: false)
        }
        for k in typed.keys where index[k] == nil { typed[k] = nil }
        if !typed.isEmpty { start() }
        settle()
    }

    private func text(_ r: Row?) -> String { if case let .theirs(m, _, _, _, _, _)? = r?.kind { return m.text }; return "" }

    /// 改内容，改完把位置对好：在最下面就整体顺着往上推，在看历史就让眼前那条一动不动。
    private func shift(_ change: () -> Void) {
        let pinned = atBottom, before = loaded && view.window != nil ? marker(pinned) : nil
        change()
        table.layoutIfNeeded()
        guard let before, let i = source.indexPath(for: before.id) else {
            if pinned { table.contentOffset.y = -table.contentInset.top }
            return
        }
        let moved = table.rectForRow(at: i).minY - before.y
        guard abs(moved) > 0.5 else { return }
        if !pinned { table.contentOffset.y += moved; return }
        guard !touching else { return }
        let home = -table.contentInset.top
        // 上一段还没走完就从它现在的位置接着走，不跳。
        let now = table.layer.presentation()?.bounds.origin.y ?? table.contentOffset.y
        table.layer.removeAllAnimations()
        guard moved > 0, !UIAccessibility.isReduceMotionEnabled else { table.contentOffset.y = home; return }
        table.contentOffset.y = min(now + moved, home + Self.spare - 40)
        UIView.animate(withDuration: moved < 40 ? 0.22 : 0.42, delay: 0, usingSpringWithDamping: 1, initialSpringVelocity: 0, options: [.allowUserInteraction, .beginFromCurrentState]) { self.table.contentOffset.y = home }
    }

    /// 拿哪一行当参照：在最下面时用最靠上、还留着的那行，不然用眼前最靠下的那行。
    private func marker(_ pinned: Bool) -> (id: String, y: CGFloat)? {
        let paths = (table.indexPathsForVisibleRows ?? []).sorted()
        let stay = pinned ? paths.reversed() : paths.filter { table.rectForRow(at: $0).maxY > table.contentOffset.y + 1 }
        guard let p = stay.first(where: { source.itemIdentifier(for: $0) != nil }), let k = source.itemIdentifier(for: p) else { return nil }
        return (k, table.rectForRow(at: p).minY)
    }

    private func fill(_ cell: UITableViewCell, _ key: String) {
        cell.transform = CGAffineTransform(scaleX: 1, y: -1)
        cell.selectionStyle = .none
        cell.backgroundColor = .clear
        guard let row = index[key] else { return }
        let shown = typed[key].map { Int($0) }, lit = flash == key
        cell.contentConfiguration = UIHostingConfiguration {
            RowView(row: row, chat: id, shown: shown, lit: lit).environment(store).id(key)
        }
        .margins(.all, 0)
        .minSize(width: 0, height: 0)
    }

    func tableView(_: UITableView, estimatedHeightForRowAt p: IndexPath) -> CGFloat { source.itemIdentifier(for: p).flatMap { heights[$0] } ?? 72 }

    func tableView(_: UITableView, willDisplay cell: UITableViewCell, forRowAt p: IndexPath) {
        if let k = source.itemIdentifier(for: p) { heights[k] = cell.frame.height }
    }

    func tableView(_: UITableView, didSelectRowAt p: IndexPath) {
        table.deselectRow(at: p, animated: false)
        view.endEditing(true)
    }

    // ---- 一个个字放出来 ----

    private func start() {
        guard clock == nil, view.window != nil else { return }
        last = 0
        let c = CADisplayLink(target: Ticker { [weak self] in self?.type($0) }, selector: #selector(Ticker.tick))
        c.preferredFrameRateRange = CAFrameRateRange(minimum: 20, maximum: 30, preferred: 30)
        c.add(to: .main, forMode: .common)
        clock = c
    }

    private func type(_ now: CFTimeInterval) {
        let dt = last == 0 ? 1.0 / 30 : min(now - last, 0.1)
        last = now
        guard atBottom, !held else { return } // 在看上面的，先不打扰
        var touched: [String] = []
        for (k, n) in typed {
            guard let r = index[k], case let .theirs(m, _, _, _, _, _) = r.kind else { typed[k] = nil; continue }
            let goal = Double(m.text.count)
            if n >= goal {
                if !m.live { typed[k] = nil; touched.append(k) }
                continue
            }
            typed[k] = min(goal, n + max((goal - n) * 5, 36) * dt)
            touched.append(k)
        }
        if !touched.isEmpty {
            shift {
                var s = source.snapshot()
                s.reconfigureItems(touched.filter { s.indexOfItem($0) != nil })
                source.apply(s, animatingDifferences: false)
            }
        }
        if typed.isEmpty { clock?.invalidate(); clock = nil }
    }

    // ---- 滚动 ----

    func scrollViewDidScroll(_ s: UIScrollView) {
        let far = s.contentOffset.y > 320
        if (down.alpha == 1) != far { UIView.animate(withDuration: 0.2) { self.down.alpha = far ? 1 : 0 } }
        if loaded, store.more[id] == true, s.contentSize.height - s.contentOffset.y - s.bounds.height < 900 { Task { await store.loadEarlier(id) } }
    }

    func scrollViewDidEndDecelerating(_: UIScrollView) { settled() }
    func scrollViewDidEndDragging(_: UIScrollView, willDecelerate d: Bool) { if !d { settled() } }
    func scrollViewDidEndScrollingAnimation(_: UIScrollView) { settled() }
    private func settled() { DispatchQueue.main.async { if self.held, !self.touching { self.merge() } } }

    private func toBottom() {
        held = false
        merge()
        table.setContentOffset(CGPoint(x: 0, y: -table.contentInset.top), animated: !atBottom)
    }

    /// 到某一条，亮一下。
    func focus(_ message: String, seq: Int) {
        want = (message, seq)
        settle()
    }

    private func settle() {
        guard let w = want, loaded, view.window != nil || isViewLoaded else { return }
        if index[w.id] == nil {
            // 早先的消息还没取过。
            if let f = store.messages[id]?.first, w.seq > 0, f.seq > w.seq { Task { await store.reach(id, seq: w.seq) } } else if store.messages[id] != nil { want = nil }
            return
        }
        want = nil
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.1) { [self] in
            guard let p = source.indexPath(for: w.id) else { return }
            // 离得远的行高是估的，先到跟前，量准了再对一次。
            for _ in 0 ..< 2 {
                let r = table.rectForRow(at: p), high = table.bounds.height - table.contentInset.bottom
                let end = max(-table.contentInset.top, table.contentSize.height - table.bounds.height + table.contentInset.bottom)
                table.contentOffset.y = min(end, max(-table.contentInset.top, r.midY - high / 2))
                table.layoutIfNeeded()
            }
            light(w.id)
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.6) { self.light(nil) }
        }
    }

    private func light(_ key: String?) {
        let was = flash
        flash = key
        var s = source.snapshot()
        s.reconfigureItems([was, key].compactMap { $0 }.filter { s.indexOfItem($0) != nil })
        source.apply(s, animatingDifferences: false)
    }

    // ---- 长按 ----

    private func message(_ key: String?) -> (Message, last: Bool)? {
        switch key.flatMap({ index[$0] })?.kind {
        case let .mine(m)?: (m, true)
        case let .theirs(m, _, _, _, last, _)?: m.live ? nil : (m, last)
        default: nil
        }
    }

    func tableView(_: UITableView, contextMenuConfigurationForRowAt p: IndexPath, point _: CGPoint) -> UIContextMenuConfiguration? {
        let key = source.itemIdentifier(for: p)
        guard let (m, last) = message(key), let key else { return nil }
        return UIContextMenuConfiguration(identifier: key as NSString, previewProvider: nil) { [weak self, store] _ in
            guard let self else { return nil }
            var list = [UIAction(title: "引用", image: UIImage(systemName: "arrowshape.turn.up.left")) { _ in self.quote(m) }]
            if !m.text.isEmpty {
                list.append(UIAction(title: "复制", image: UIImage(systemName: "doc.on.doc")) { _ in UIPasteboard.general.string = m.text; store.say("复制了", good: true) })
                list.append(UIAction(title: "选一段文字", image: UIImage(systemName: "text.cursor")) { _ in Root.shared.sheet(PickTextView(message: m) { self.quote(m, $0) }) })
            }
            if m.isMine, !m.text.isEmpty { list.append(UIAction(title: "填回输入框", image: UIImage(systemName: "pencil")) { _ in self.composer.fill(m.text) }) }
            if !m.isMine, last, m.card == nil, !m.runId.isEmpty { list.append(UIAction(title: "看执行过程", image: UIImage(systemName: "list.bullet.rectangle")) { _ in Root.shared.sheet(LogView(run: m.runId)) }) }
            return UIMenu(title: Status.stamp(m.created), children: list)
        }
    }

    // 列表是倒的，系统拿单元格做预览会上下颠倒，所以自己画一张正的。
    func tableView(_: UITableView, previewForHighlightingContextMenuWithConfiguration c: UIContextMenuConfiguration) -> UITargetedPreview? { upright(c) }
    func tableView(_: UITableView, previewForDismissingContextMenuWithConfiguration c: UIContextMenuConfiguration) -> UITargetedPreview? { upright(c) }

    private func upright(_ c: UIContextMenuConfiguration) -> UITargetedPreview? {
        guard let key = c.identifier as? String, let p = source.indexPath(for: key), let cell = table.cellForRow(at: p), cell.contentView.bounds.height > 0 else { return nil }
        let v = cell.contentView, size = CGSize(width: v.bounds.width, height: min(v.bounds.height, 3000))
        let image = UIGraphicsImageRenderer(size: size).image { _ in v.drawHierarchy(in: v.bounds, afterScreenUpdates: false) }
        let shot = UIImageView(image: image)
        let how = UIPreviewParameters()
        how.backgroundColor = .kkSheet
        how.visiblePath = UIBezierPath(roundedRect: CGRect(origin: .zero, size: size).insetBy(dx: 6, dy: 0), cornerRadius: 16)
        return UITargetedPreview(view: shot, parameters: how, target: UIPreviewTarget(container: view, center: view.convert(CGPoint(x: v.bounds.midX, y: v.bounds.midY), from: v)))
    }

    private func quote(_ m: Message, _ picked: String = "") {
        Buzz.light()
        store.quote(m, picked: picked)
        composer.focus()
    }

    // ---- 往左划就是引用 ----

    private var pulling: (UITableViewCell, Message)?
    private let arrow = UIImageView(image: UIImage(systemName: "arrowshape.turn.up.left.fill"))

    func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool {
        guard let g = g as? UIPanGestureRecognizer, g.view === table, g !== table.panGestureRecognizer else { return true }
        let v = g.velocity(in: view), at = g.location(in: table)
        guard v.x < 0, abs(v.x) > abs(v.y) * 1.8, let p = table.indexPathForRow(at: at), let (m, _) = message(source.itemIdentifier(for: p)), m.card == nil, let cell = table.cellForRow(at: p) else { return false }
        // 手指下面是能横着滚的代码块、表格，让给它。
        var hit = table.hitTest(at, with: nil)
        while let h = hit, h !== table {
            if let s = h as? UIScrollView, s.contentSize.width > s.bounds.width + 1 { return false }
            hit = h.superview
        }
        pulling = (cell, m)
        return true
    }

    @objc private func pull(_ g: UIPanGestureRecognizer) {
        guard let (cell, m) = pulling else { return }
        let x = max(-96, min(0, g.translation(in: view).x)) * 0.75, ready = x < -50
        switch g.state {
        case .began:
            arrow.tintColor = .kkAccentText
            arrow.alpha = 0
            arrow.center = view.convert(CGPoint(x: cell.bounds.maxX - 28, y: cell.bounds.midY), from: cell)
            view.insertSubview(arrow, aboveSubview: table)
        case .changed:
            cell.contentView.transform = CGAffineTransform(translationX: x, y: 0)
            if ready, arrow.alpha < 1 { Buzz.light() }
            arrow.alpha = ready ? 1 : min(0.5, -x / 100)
        default:
            pulling = nil
            arrow.removeFromSuperview()
            UIView.animate(withDuration: 0.35, delay: 0, usingSpringWithDamping: 0.85, initialSpringVelocity: 0, options: .allowUserInteraction) { cell.contentView.transform = .identity }
            if g.state == .ended, ready { quote(m) }
        }
    }
}

/// CADisplayLink 会抓着目标不放，隔一层。
private final class Ticker: NSObject {
    let run: (CFTimeInterval) -> Void
    init(_ run: @escaping (CFTimeInterval) -> Void) { self.run = run }
    @objc func tick(_ c: CADisplayLink) { run(c.timestamp) }
}

/// 顶栏中间：名字，下面一行小字说谁在忙。点一下看详情。
private final class TitleView: UIControl {
    private let name = UILabel(), sub = UILabel()

    init() {
        super.init(frame: .zero)
        name.font = .systemFont(ofSize: 16, weight: .semibold)
        name.textColor = .kkText
        sub.font = .systemFont(ofSize: 11)
        let s = UIStackView(arrangedSubviews: [name, sub])
        s.axis = .vertical
        s.alignment = .center
        s.spacing = 1
        s.isUserInteractionEnabled = false
        s.translatesAutoresizingMaskIntoConstraints = false
        addSubview(s)
        NSLayoutConstraint.activate([
            s.topAnchor.constraint(equalTo: topAnchor), s.bottomAnchor.constraint(equalTo: bottomAnchor),
            s.leadingAnchor.constraint(equalTo: leadingAnchor), s.trailingAnchor.constraint(equalTo: trailingAnchor),
            widthAnchor.constraint(lessThanOrEqualToConstant: 230),
        ])
        isAccessibilityElement = true
        accessibilityTraits = .button
    }

    @available(*, unavailable) required init?(coder _: NSCoder) { fatalError() }

    func set(_ n: String, _ s: String, _ tone: Tone) {
        if name.text != n { name.text = n }
        if sub.text != s { UIView.transition(with: sub, duration: 0.2, options: .transitionCrossDissolve) { self.sub.text = s } }
        sub.isHidden = s.isEmpty
        sub.textColor = UIColor(tone.color)
        accessibilityLabel = s.isEmpty ? n : n + "，" + s
        invalidateIntrinsicContentSize()
    }

    override var isHighlighted: Bool { didSet { alpha = isHighlighted ? 0.5 : 1 } }
}

/// 几处都用的小动作。
@MainActor
enum Actions {
    static func newTopic(_ chat: String, _ store: Store) async {
        guard let m: Made = await store.get("newChat", ["chatId": chat]) else { return }
        for _ in 0 ..< 40 where store.chat(m.id) == nil { try? await Task.sleep(for: .milliseconds(50)) }
        Root.shared.open(chat: m.id)
    }

    static func rename(_ c: Chat, _ store: Store) {
        Root.shared.prompt("给话题改名", "话题叫什么", c.name) { await store.act("renameChat", ["chatId": c.id, "name": $0]) }
    }

    static func discard(_ t: Job, _ store: Store) {
        let n = t.fileCount, mixed = t.changes.contains { $0.mixed }
        let text = t.trusted ? "把这 \(n) 个文件退回合进来之前的样子，你后来自己改的会保留。"
            : t.copy != nil ? "改动都在独立副本里，删掉副本就行，你的目录不受影响。"
            : "把这 \(n) 个文件退回改之前的样子，你后来自己改的会保留。" + (mixed ? "期间别的成员也在改同一个目录，可能会一起退回。" : "")
        Root.shared.confirm("不要这次的改动", text, "不要了", danger: true) { await store.act("discardTask", ["id": t.id]) }
    }
}
