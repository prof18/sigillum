import Testing

@testable import CaptureCore

@Suite struct WindowMatchTests {
    let windows = [
        WindowInfo(bundleID: "com.apple.finder", title: "", width: 3000, height: 2000, onScreen: true, layer: -2147483603),
        WindowInfo(bundleID: "com.apple.finder", title: "Downloads", width: 800, height: 500, onScreen: true),
        WindowInfo(bundleID: "com.apple.finder", title: "Documents", width: 900, height: 600, onScreen: true),
        WindowInfo(bundleID: "com.apple.finder", title: "Hidden", width: 2000, height: 2000, onScreen: false),
        WindowInfo(bundleID: "com.example.app", title: "Settings — Example", width: 400, height: 300, onScreen: true),
        WindowInfo(bundleID: "com.example.app", title: "settings panel", width: 600, height: 300, onScreen: true),
    ]

    @Test func bundleIDPicksTheLargestNormalOnScreenWindow() throws {
        #expect(try matchWindow(windows, .bundleID("com.apple.finder")) == 2)
    }

    @Test func titleMatchIsCaseInsensitiveAndTakesTheFirst() throws {
        #expect(try matchWindow(windows, .windowTitle("SETTINGS")) == 4)
        #expect(try matchWindow(windows, .windowTitle("panel")) == 5)
    }

    @Test func offScreenWindowsNeverMatch() {
        #expect(throws: MatchError.self) { try matchWindow(windows, .windowTitle("Hidden")) }
    }

    @Test func noMatchListsCandidates() {
        #expect(
            throws: MatchError(
                "no window matches --bundle-id com.missing; on-screen windows: com.apple.finder — Downloads, com.apple.finder — Documents, com.example.app — Settings — Example, com.example.app — settings panel"
            )
        ) {
            try matchWindow(windows, .bundleID("com.missing"))
        }
    }

    @Test func candidatesAreCappedAtTen() throws {
        let many = (0..<15).map { WindowInfo(bundleID: "com.app\($0)", title: "w\($0)", width: 10, height: 10, onScreen: true) }
        do {
            _ = try matchWindow(many, .windowTitle("nothing"))
            Issue.record("expected an error")
        } catch {
            #expect(error.message.hasPrefix("no window matches --window-title nothing; on-screen windows: com.app0 — w0,"))
            #expect(error.message.hasSuffix("com.app9 — w9"))
        }
    }

    @Test func noWindowsAtAll() {
        #expect(throws: MatchError("no window matches --window-title x; there are no on-screen windows")) {
            try matchWindow([], .windowTitle("x"))
        }
    }

    @Test func displayIsNotAWindowTarget() {
        #expect(throws: MatchError("--display main is not a window target")) {
            try matchWindow(windows, .mainDisplay)
        }
    }
}
