import Foundation

/// The parts of an SCWindow that window selection needs.
public struct WindowInfo: Equatable, Sendable {
    public var bundleID: String
    public var title: String
    public var width: Double
    public var height: Double
    public var onScreen: Bool
    /// The window server layer; 0 is a normal app window. Finder's desktop
    /// sits far below it and would otherwise win "largest window".
    public var layer: Int

    public init(bundleID: String, title: String, width: Double, height: Double, onScreen: Bool, layer: Int = 0) {
        self.bundleID = bundleID
        self.title = title
        self.width = width
        self.height = height
        self.onScreen = onScreen
        self.layer = layer
    }
}

public struct MatchError: Error, Equatable, CustomStringConvertible {
    public let message: String
    public init(_ message: String) { self.message = message }
    public var description: String { message }
}

/// Returns the index in windows of the window target names: for a bundle id
/// the largest normal on-screen window of that app, for a title the first
/// normal on-screen window whose title contains it, ignoring case.
public func matchWindow(_ windows: [WindowInfo], _ target: Target) throws(MatchError) -> Int {
    let candidates = windows.indices.filter { windows[$0].onScreen && windows[$0].layer == 0 }
    var found: Int?
    switch target {
    case .mainDisplay:
        throw MatchError("--display main is not a window target")
    case .bundleID(let id):
        found = candidates.filter { windows[$0].bundleID == id }
            .max { windows[$0].width * windows[$0].height < windows[$1].width * windows[$1].height }
    case .windowTitle(let text):
        found = candidates.first { windows[$0].title.range(of: text, options: .caseInsensitive) != nil }
    }
    if let found { return found }
    let listed = candidates.prefix(10).map { "\(windows[$0].bundleID) — \(windows[$0].title)" }
    if listed.isEmpty {
        throw MatchError("no window matches \(target.flag); there are no on-screen windows")
    }
    throw MatchError("no window matches \(target.flag); on-screen windows: \(listed.joined(separator: ", "))")
}
