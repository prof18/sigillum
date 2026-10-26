// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "SigillumCapture",
    platforms: [.macOS(.v15)],
    targets: [
        // Argument parsing and window selection, free of ScreenCaptureKit so it can be tested.
        .target(name: "CaptureCore"),
        .executableTarget(name: "SigillumCapture", dependencies: ["CaptureCore"]),
        .testTarget(name: "CaptureCoreTests", dependencies: ["CaptureCore"]),
    ]
)
