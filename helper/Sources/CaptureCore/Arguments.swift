import Foundation

/// What the helper captures.
public enum Target: Equatable, Sendable {
    case mainDisplay
    case windowTitle(String)
    case bundleID(String)

    /// The target as it was given on the command line.
    public var flag: String {
        switch self {
        case .mainDisplay: "--display main"
        case .windowTitle(let title): "--window-title \(title)"
        case .bundleID(let id): "--bundle-id \(id)"
        }
    }
}

public enum Mode: String, Equatable, Sendable {
    case screenshot, record
}

public struct ArgumentError: Error, Equatable, CustomStringConvertible {
    public let message: String
    public init(_ message: String) { self.message = message }
    public var description: String { message }
}

/// The helper's command line: everything after `open --args`.
public struct Arguments: Equatable, Sendable {
    /// Recordings stop by themselves after this many seconds (MAX_VIDEO_SECONDS).
    public static let maxSeconds = 30

    public var mode: Mode
    public var out: String
    public var result: String
    public var pidFile: String?
    public var target: Target
    public var seconds: Int

    public init(mode: Mode, out: String, result: String, pidFile: String? = nil, target: Target, seconds: Int = Arguments.maxSeconds) {
        self.mode = mode
        self.out = out
        self.result = result
        self.pidFile = pidFile
        self.target = target
        self.seconds = seconds
    }

    public static func parse(_ argv: [String]) throws(ArgumentError) -> Arguments {
        guard let first = argv.first, let mode = Mode(rawValue: first) else {
            throw ArgumentError("first argument must be screenshot or record")
        }
        var known = ["--out", "--result", "--display", "--window-title", "--bundle-id"]
        if mode == .record {
            known += ["--pid-file", "--seconds"]
        }
        var values: [String: String] = [:]
        var rest = argv.dropFirst()
        while let flag = rest.popFirst() {
            guard known.contains(flag) else { throw ArgumentError("unknown flag \(flag)") }
            guard let value = rest.popFirst() else { throw ArgumentError("\(flag) needs a value") }
            guard values[flag] == nil else { throw ArgumentError("\(flag) given twice") }
            values[flag] = value
        }

        let targets = ["--display", "--window-title", "--bundle-id"].filter { values[$0] != nil }
        guard targets.count == 1 else {
            throw ArgumentError("give exactly one of --display main, --window-title or --bundle-id")
        }
        let target: Target
        switch targets[0] {
        case "--display":
            guard values["--display"] == "main" else {
                throw ArgumentError("--display accepts only main, got \"\(values["--display"]!)\"")
            }
            target = .mainDisplay
        case "--window-title":
            guard let title = values["--window-title"], !title.isEmpty else { throw ArgumentError("--window-title must not be empty") }
            target = .windowTitle(title)
        default:
            guard let id = values["--bundle-id"], !id.isEmpty else { throw ArgumentError("--bundle-id must not be empty") }
            target = .bundleID(id)
        }

        guard let out = values["--out"] else { throw ArgumentError("--out is required") }
        guard let result = values["--result"] else { throw ArgumentError("--result is required") }
        var args = Arguments(mode: mode, out: out, result: result, target: target)
        if mode == .record {
            guard let pidFile = values["--pid-file"] else { throw ArgumentError("--pid-file is required") }
            args.pidFile = pidFile
            if let raw = values["--seconds"] {
                guard let n = Int(raw) else { throw ArgumentError("--seconds must be a whole number, got \"\(raw)\"") }
                args.seconds = clampSeconds(n)
            }
        }
        return args
    }

    /// Matches the Go side: out of range means the maximum.
    static func clampSeconds(_ n: Int) -> Int {
        n <= 0 || n > maxSeconds ? maxSeconds : n
    }

    /// Finds --result in argv without validating anything else, so a usage
    /// error can still be reported through the result file.
    public static func resultPath(in argv: [String]) -> String? {
        guard let i = argv.firstIndex(of: "--result"), i + 1 < argv.count else { return nil }
        return argv[i + 1]
    }
}
