import Testing

@testable import CaptureCore

@Suite struct ArgumentsTests {
    @Test func screenshotOfMainDisplay() throws {
        let args = try Arguments.parse(["screenshot", "--out", "/tmp/a.png", "--result", "/tmp/a.result", "--display", "main"])
        #expect(args == Arguments(mode: .screenshot, out: "/tmp/a.png", result: "/tmp/a.result", target: .mainDisplay))
    }

    @Test func screenshotOfWindowTitle() throws {
        let args = try Arguments.parse(["screenshot", "--window-title", "My App", "--out", "o.png", "--result", "r"])
        #expect(args.target == .windowTitle("My App"))
    }

    @Test func recordByBundleID() throws {
        let args = try Arguments.parse([
            "record", "--out", "o.mp4", "--result", "r", "--pid-file", "p", "--bundle-id", "com.example.app", "--seconds", "4",
        ])
        #expect(args == Arguments(mode: .record, out: "o.mp4", result: "r", pidFile: "p", target: .bundleID("com.example.app"), seconds: 4))
    }

    @Test func recordDefaultsToNoLimit() throws {
        let args = try Arguments.parse(["record", "--out", "o", "--result", "r", "--pid-file", "p", "--display", "main"])
        #expect(args.seconds == 0)
    }

    @Test(arguments: [("0", 0), ("-3", 0), ("31", 31), ("600", 600)])
    func secondsHaveNoUpperLimit(value: String, expected: Int) throws {
        let args = try Arguments.parse(["record", "--out", "o", "--result", "r", "--pid-file", "p", "--display", "main", "--seconds", value])
        #expect(args.seconds == expected)
    }

    @Test func secondsMustBeANumber() {
        #expect(throws: ArgumentError("--seconds must be a whole number, got \"abc\"")) {
            try Arguments.parse(["record", "--out", "o", "--result", "r", "--pid-file", "p", "--display", "main", "--seconds", "abc"])
        }
    }

    @Test func targetIsRequired() {
        #expect(throws: ArgumentError("give exactly one of --display main, --window-title or --bundle-id")) {
            try Arguments.parse(["screenshot", "--out", "o", "--result", "r"])
        }
    }

    @Test func onlyOneTarget() {
        #expect(throws: ArgumentError("give exactly one of --display main, --window-title or --bundle-id")) {
            try Arguments.parse(["screenshot", "--out", "o", "--result", "r", "--display", "main", "--bundle-id", "com.x"])
        }
    }

    @Test func displayMustBeMain() {
        #expect(throws: ArgumentError("--display accepts only main, got \"2\"")) {
            try Arguments.parse(["screenshot", "--out", "o", "--result", "r", "--display", "2"])
        }
    }

    @Test func emptyTargetValues() {
        #expect(throws: ArgumentError("--window-title must not be empty")) {
            try Arguments.parse(["screenshot", "--out", "o", "--result", "r", "--window-title", ""])
        }
        #expect(throws: ArgumentError("--bundle-id must not be empty")) {
            try Arguments.parse(["screenshot", "--out", "o", "--result", "r", "--bundle-id", ""])
        }
    }

    @Test func unknownFlag() {
        #expect(throws: ArgumentError("unknown flag --verbose")) {
            try Arguments.parse(["screenshot", "--out", "o", "--result", "r", "--display", "main", "--verbose"])
        }
    }

    @Test func recordOnlyFlagsAreUnknownForScreenshot() {
        #expect(throws: ArgumentError("unknown flag --pid-file")) {
            try Arguments.parse(["screenshot", "--out", "o", "--result", "r", "--display", "main", "--pid-file", "p"])
        }
        #expect(throws: ArgumentError("unknown flag --seconds")) {
            try Arguments.parse(["screenshot", "--out", "o", "--result", "r", "--display", "main", "--seconds", "3"])
        }
    }

    @Test func unknownMode() {
        #expect(throws: ArgumentError("first argument must be screenshot or record")) {
            try Arguments.parse(["film", "--out", "o"])
        }
        #expect(throws: ArgumentError("first argument must be screenshot or record")) {
            try Arguments.parse([])
        }
    }

    @Test func missingValue() {
        #expect(throws: ArgumentError("--out needs a value")) {
            try Arguments.parse(["screenshot", "--display", "main", "--result", "r", "--out"])
        }
    }

    @Test func repeatedFlag() {
        #expect(throws: ArgumentError("--out given twice")) {
            try Arguments.parse(["screenshot", "--out", "a", "--out", "b", "--result", "r", "--display", "main"])
        }
    }

    @Test func requiredFiles() {
        #expect(throws: ArgumentError("--out is required")) {
            try Arguments.parse(["screenshot", "--result", "r", "--display", "main"])
        }
        #expect(throws: ArgumentError("--result is required")) {
            try Arguments.parse(["screenshot", "--out", "o", "--display", "main"])
        }
        #expect(throws: ArgumentError("--pid-file is required")) {
            try Arguments.parse(["record", "--out", "o", "--result", "r", "--display", "main"])
        }
    }

    @Test func resultPathIsFoundEvenWhenParsingFails() {
        #expect(Arguments.resultPath(in: ["screenshot", "--bogus", "--result", "/tmp/r"]) == "/tmp/r")
        #expect(Arguments.resultPath(in: ["screenshot", "--result"]) == nil)
    }
}
