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

    func testWalk() throws {
        continueAfterFailure = false
        let link = try XCTUnwrap(env["KKBOTS_LINK"])
        app.launch()
        let web = app.webViews
        wait(web.buttons["扫码绑定"], "绑定页", 60)
        shot("1-pair")
        web.buttons["没法扫码，粘贴链接"].tap()
        let field = web.textFields["绑定链接"]
        wait(field, "粘贴链接的框")
        field.tap()
        field.typeText(link)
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
        for _ in 0 ..< 5 where app.state != .runningForeground {
            if note.exists { note.tap() }
            _ = app.wait(for: .runningForeground, timeout: 5)
        }
        wait(web.textViews.firstMatch, "点通知到那个会话", 40)
        sleep(2)
        shot("8-from-push")
    }
}
