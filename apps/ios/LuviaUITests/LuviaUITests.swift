import XCTest

final class LuviaUITests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
    }

    @MainActor
    func testBrowseTabsAndSettings() throws {
        let app = XCUIApplication()
        app.launch()

        // Allow initial launch rendering, bundled seed opening and live feed loading to settle.
        sleep(6)
        capture(name: "01-discover")

        tapTabOrButton(in: app, titles: ["资源库", "Library"])
        sleep(4)
        capture(name: "02-library")

        tapTabOrButton(in: app, titles: ["追剧", "Following"])
        sleep(2)
        capture(name: "03-following")

        tapTabOrButton(in: app, titles: ["搜索", "Search"])
        sleep(2)
        capture(name: "04-search")

        tapTabOrButton(in: app, titles: ["发现", "Discover"])
        sleep(1)

        if let settingsButton = findElement(in: app, titles: ["打开设置", "Open settings", "设置", "Settings"], timeout: 5) {
            settingsButton.tap()
            let sheetAppeared = app.staticTexts["外观"].waitForExistence(timeout: 4)
                || app.staticTexts["Appearance"].waitForExistence(timeout: 2)
            XCTAssertTrue(sheetAppeared, "Settings sheet did not appear")
            sleep(1)
            capture(name: "05-settings")

            if let doneButton = findElement(in: app, titles: ["完成", "Done", "关闭", "Close"], timeout: 3) {
                doneButton.tap()
                sleep(1)
            }
        } else {
            XCTFail("Settings entry button not found")
        }
    }

    @MainActor
    private func tapTabOrButton(in app: XCUIApplication, titles: [String]) {
        guard let element = findElement(in: app, titles: titles, timeout: 6) else {
            XCTFail("Missing control matching any of: \(titles.joined(separator: ", "))")
            return
        }
        element.tap()
    }

    @MainActor
    private func findElement(in app: XCUIApplication, titles: [String], timeout: TimeInterval) -> XCUIElement? {
        for title in titles {
            let tabButton = app.tabBars.buttons[title]
            if tabButton.waitForExistence(timeout: timeout / Double(max(titles.count, 1))) {
                return tabButton
            }
            let button = app.buttons[title]
            if button.exists {
                return button
            }
        }
        for title in titles {
            let button = app.buttons[title]
            if button.waitForExistence(timeout: 2) {
                return button
            }
        }
        return nil
    }

    @MainActor
    private func capture(name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
