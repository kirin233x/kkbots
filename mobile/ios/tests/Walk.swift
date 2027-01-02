import XCTest

/// 在模拟器里走一遍：绑定、派活、看成果、点头、退到后台再回来。电脑那头由 e2e/phone/run.js 开着。
final class Walk: XCTestCase {
    private let app = XCUIApplication()
    private let env = ProcessInfo.processInfo.environment

    private func shot(_ name: String) {
        guard let dir = env["KKBOTS_SHOTS"] else { return }
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: "\(dir)/ios-\(name).png"))
    }

    private func wait(_ e: XCUIElement, _ what: String, _ seconds: TimeInterval = 20) {
        if !e.waitForExistence(timeout: seconds) {
            shot("fail")
            XCTFail("等不到：\(what)\n\(app.debugDescription.prefix(6000))")
        }
    }

    private func allowSystem() {
        let b = XCUIApplication(bundleIdentifier: "com.apple.springboard").buttons
        for name in ["允许", "Allow", "好", "OK"] where b[name].waitForExistence(timeout: 1) { b[name].tap() }
    }

    private func say(_ text: String) {
        let box = app.webViews.textViews.firstMatch
        wait(box, "输入框")
        box.tap()
        box.typeText(text)
        app.webViews.buttons["发送"].tap()
    }

    private func mark(_ s: String) {
        guard let p = env["KKBOTS_PROBE"], let h = FileHandle(forWritingAtPath: p) else { return }
        h.seekToEndOfFile()
        h.write(Data("## \(s)\n".utf8))
        try? h.close()
        sleep(1)
    }

    /// 手感：返回手势、键盘、上下滑、弹窗。数字由页面里的量具记，run.js 来判。
    private func feel() {
        guard env["KKBOTS_PROBE"] != nil else { return }
        let web = app.webViews, at = { (x: CGFloat, y: CGFloat) in self.app.coordinate(withNormalizedOffset: CGVector(dx: x, dy: y)) }
        let group = web.buttons.matching(NSPredicate(format: "label CONTAINS '工作群'")).firstMatch
        mark("左边缘划回首页")
        at(0.005, 0.5).press(forDuration: 0.05, thenDragTo: at(0.9, 0.5), withVelocity: 1200, thenHoldForDuration: 0)
        sleep(2)
        mark("点开聊天")
        wait(group, "划回了首页")
        group.tap()
        sleep(2)
        mark("按返回")
        web.buttons["返回"].tap()
        sleep(2)
        mark("再点开")
        group.tap()
        sleep(2)
        mark("弹出键盘")
        web.textViews.firstMatch.tap()
        sleep(2)
        mark("收起键盘")
        at(0.5, 0.35).tap()
        sleep(2)
        mark("上下滑")
        at(0.5, 0.35).press(forDuration: 0.02, thenDragTo: at(0.5, 0.6), withVelocity: 2000, thenHoldForDuration: 0)
        sleep(1)
        at(0.5, 0.6).press(forDuration: 0.02, thenDragTo: at(0.5, 0.3), withVelocity: 2000, thenHoldForDuration: 0)
        sleep(2)
        mark("退到后台再回来")
        XCUIDevice.shared.press(.home)
        sleep(4)
        app.activate()
        sleep(4)
        mark("完")
    }

    func testWalk() throws {
        continueAfterFailure = false
        let link = try XCTUnwrap(env["KKBOTS_LINK"])
        if let p = env["KKBOTS_PROBE"] { app.launchEnvironment["KKBOTS_PROBE"] = p; FileManager.default.createFile(atPath: p, contents: nil) }
        app.launch()
        let web = app.webViews
        wait(web.buttons["扫码绑定"], "绑定页", 60)
        shot("1-pair")
        web.buttons["没法扫码，粘贴链接"].tap()
        let field = web.textFields["绑定链接"]
        wait(field, "粘贴链接的框")
        // 机器慢时一口气打长串会丢字，分段打，打完核对。
        for _ in 0 ..< 3 {
            field.tap()
            if let old = field.value as? String, !old.isEmpty, old.hasPrefix("kkbots://pair?a") { field.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: old.count + 4)) }
            for i in stride(from: 0, to: link.count, by: 16) {
                field.typeText(String(link.dropFirst(i).prefix(16)))
            }
            if field.value as? String == link { break }
        }
        XCTAssertEqual(field.value as? String, link, "链接没打全")
        web.buttons["绑定"].tap()
        sleep(3)
        allowSystem()
        let group = web.buttons.matching(NSPredicate(format: "label CONTAINS '工作群'")).firstMatch
        wait(group, "首页", 40)
        shot("2-home")
        group.tap()
        say("@开发 做个报告")
        let page = web.buttons["index.html"]
        wait(page, "做好的网页", 40)
        shot("3-chat")
        page.tap()
        wait(web.staticTexts["四季度新增用户"], "网页成果")
        XCTAssertFalse(web.staticTexts["连上了"].exists, "成果页面不该连得到应用")
        XCTAssertEqual(web.staticTexts["1280"].frame.midY, web.staticTexts["2210"].frame.midY, accuracy: 2, "样式表没生效，柱子没排成一行")
        sleep(1)
        shot("4-work")
        web.buttons["关闭"].firstMatch.tap()
        say("@开发 推送一下")
        let yes = web.buttons["允许这一次"]
        wait(yes, "授权卡片")
        shot("5-card")
        XCTAssertFalse(web.buttons["总是允许"].exists)
        yes.tap()
        // 退到后台再回来，接着能用。
        XCUIDevice.shared.press(.home)
        sleep(8)
        app.activate()
        say("@助理 你好")
        wait(web.staticTexts.matching(NSPredicate(format: "label CONTAINS '我是助理'")).firstMatch, "回来后还能聊", 30)
        feel()
        // 重开应用，不用再绑。
        app.terminate()
        app.launch()
        wait(group, "重开后直接到首页", 40)
        shot("6-again")
        // 苹果推来的通知：应用已经被关掉，锁着屏也看得到，点了直接到那个会话。
        app.terminate()
        guard let dir = env["KKBOTS_SHOTS"] else { return }
        let board = XCUIApplication(bundleIdentifier: "com.apple.springboard")
        let note = board.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS '想要推送代码'")).firstMatch
        XCUIDevice.shared.perform(NSSelectorFromString("pressLockButton"))
        sleep(3)
        try "1".write(toFile: "\(dir)/ready-for-push", atomically: true, encoding: .utf8)
        sleep(8)
        if !note.exists { XCUIDevice.shared.press(.home) } // 屏幕黑了就点亮
        wait(note, "锁屏上的通知", 60)
        shot("7-push")
        // 第一下可能只是点亮屏幕，或者展开叠在一起的几条。
        for i in 0 ..< 6 where app.state != .runningForeground {
            guard note.exists else { break }
            switch i % 3 {
            case 0: note.tap()
            case 1: note.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).press(forDuration: 0.08)
            default: // 点不开就往右划，露出「打开」
                note.swipeRight(velocity: .fast)
                for name in ["Open", "打开"] where board.buttons[name].waitForExistence(timeout: 2) { board.buttons[name].tap() }
            }
            _ = app.wait(for: .runningForeground, timeout: 6)
        }
        wait(web.textViews.firstMatch, "点通知到那个会话", 40)
        sleep(2)
        shot("8-from-push")
    }
}
