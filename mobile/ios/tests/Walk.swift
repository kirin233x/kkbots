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
        let box = app.textViews["消息"]
        wait(box, "输入框")
        box.tap()
        box.typeText(text)
        app.buttons["发送"].tap()
    }

    private func has(_ text: String) -> NSPredicate { NSPredicate(format: "label CONTAINS %@", text) }

    func testWalk() throws {
        continueAfterFailure = false
        let link = try XCTUnwrap(env["KKBOTS_LINK"])
        app.launch()
        wait(app.buttons["扫码绑定"], "绑定页", 60)
        shot("1-pair")
        app.buttons["没法扫码，粘贴链接"].tap()
        let field = app.textFields["绑定链接"]
        wait(field, "粘贴链接的框")
        // 机器慢时一口气打长串会丢字，分段打，打完核对。
        for _ in 0 ..< 3 {
            field.tap()
            if let old = field.value as? String, old.hasPrefix("kkbots://pair?a") { field.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: old.count + 4)) }
            for i in stride(from: 0, to: link.count, by: 16) { field.typeText(String(link.dropFirst(i).prefix(16))) }
            if field.value as? String == link { break }
        }
        XCTAssertEqual(field.value as? String, link, "链接没打全")
        app.buttons["绑定"].tap()
        sleep(3)
        allowSystem()
        let group = app.buttons.matching(has("工作群")).firstMatch
        wait(group, "首页", 40)
        shot("2-home")
        group.tap()
        wait(app.staticTexts["今天想让团队做点什么？"], "空聊天的开场")
        shot("3-empty")
        say("@开发 做个报告")
        let page = app.buttons["index.html"]
        wait(page, "做好的网页", 40)
        shot("4-chat")
        page.tap()
        wait(app.webViews.staticTexts["四季度新增用户"], "网页成果")
        XCTAssertFalse(app.webViews.staticTexts["连上了"].exists, "成果页面不该连得到应用")
        shot("5-work")
        app.buttons["关闭"].firstMatch.tap()
        say("@开发 推送一下")
        let yes = app.buttons["允许这一次"]
        wait(yes, "授权卡片")
        shot("6-card")
        XCTAssertFalse(app.buttons["总是允许"].exists)
        yes.tap()
        // 长按消息出菜单，能引用。
        let said = app.staticTexts.matching(has("推送")).firstMatch
        said.press(forDuration: 1)
        wait(app.buttons["引用"], "长按的菜单")
        shot("7-menu")
        app.buttons["引用"].tap()
        wait(app.buttons["不回复这条了"], "引用条")
        app.buttons["不回复这条了"].tap()
        app.buttons["更多"].tap()
        wait(app.buttons["工作动态"], "更多")
        app.buttons["任务"].firstMatch.tap()
        // 退到后台再回来，接着能用。
        XCUIDevice.shared.press(.home)
        sleep(8)
        app.activate()
        if app.buttons["关闭"].exists { app.buttons["关闭"].firstMatch.tap() }
        say("@助理 你好")
        wait(app.staticTexts.matching(has("我是助理")).firstMatch, "回来后还能聊", 30)
        shot("8-back")
        // 重开应用，不用再绑。
        app.terminate()
        app.launch()
        wait(group, "重开后直接到首页", 40)
        shot("9-again")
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
        shot("10-push")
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
        wait(app.textViews["消息"], "点通知到那个会话", 40)
        sleep(2)
        shot("11-from-push")
    }
}
