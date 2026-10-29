import CaptureCore
import CoreGraphics
import CoreMedia
import Foundation
import ImageIO
import ScreenCaptureKit
import UniformTypeIdentifiers

struct CaptureError: Error, CustomStringConvertible {
    let description: String
    init(_ description: String) { self.description = description }
}

func describe(_ error: any Error) -> String {
    switch error {
    case let error as CaptureError: error.description
    case let error as MatchError: error.message
    default: (error as NSError).localizedDescription
    }
}

/// Builds the content filter for target from the current shareable content.
func contentFilter(for target: Target) async throws -> SCContentFilter {
    let content = try await SCShareableContent.current
    if target == .mainDisplay {
        let main = CGMainDisplayID()
        guard let display = content.displays.first(where: { $0.displayID == main }) ?? content.displays.first else {
            throw CaptureError("no display to capture")
        }
        return SCContentFilter(display: display, excludingWindows: [])
    }
    let windows = content.windows
    let infos = windows.map {
        WindowInfo(
            bundleID: $0.owningApplication?.bundleIdentifier ?? "",
            title: $0.title ?? "",
            width: $0.frame.width,
            height: $0.frame.height,
            onScreen: $0.isOnScreen,
            layer: $0.windowLayer
        )
    }
    return SCContentFilter(desktopIndependentWindow: windows[try matchWindow(infos, target)])
}

/// Sizes the output from the content's real pixels (points × the backing
/// scale of its display), not a fixed factor. maxEdge scales it down
/// proportionally; sizes stay even for the video encoder.
func configuration(for filter: SCContentFilter, maxEdge: Double? = nil) -> SCStreamConfiguration {
    let info = SCShareableContent.info(for: filter)
    var width = info.contentRect.width * Double(info.pointPixelScale)
    var height = info.contentRect.height * Double(info.pointPixelScale)
    if let maxEdge, max(width, height) > maxEdge {
        let factor = maxEdge / max(width, height)
        width *= factor
        height *= factor
    }
    let config = SCStreamConfiguration()
    config.width = max(2, Int(width) & ~1)
    config.height = max(2, Int(height) & ~1)
    config.ignoreShadowsSingleWindow = true
    return config
}

func screenshot(_ args: Arguments) async throws {
    let filter = try await contentFilter(for: args.target)
    let config = configuration(for: filter)
    config.showsCursor = false
    let image = try await SCScreenshotManager.captureImage(contentFilter: filter, configuration: config)
    let url = URL(fileURLWithPath: args.out) as CFURL
    guard let dest = CGImageDestinationCreateWithURL(url, UTType.png.identifier as CFString, 1, nil) else {
        throw CaptureError("cannot create \(args.out)")
    }
    CGImageDestinationAddImage(dest, image, nil)
    guard CGImageDestinationFinalize(dest) else {
        throw CaptureError("cannot write \(args.out)")
    }
}

/// H.264 encoders refuse frames much larger than 4K.
let maxVideoEdge = 3840.0

/// How long the recording may take to finish its file after the stream stops.
let finishSeconds = 20

enum RecordEvent: Sendable {
    case stop
    case finished
    case failed(String)
}

/// Forwards ScreenCaptureKit callbacks into an AsyncStream.
final class RecordDelegate: NSObject, SCStreamDelegate, SCRecordingOutputDelegate, Sendable {
    let events: AsyncStream<RecordEvent>.Continuation
    init(_ events: AsyncStream<RecordEvent>.Continuation) { self.events = events }

    func stream(_ stream: SCStream, didStopWithError error: any Error) {
        events.yield(.failed("the capture stopped: \(describe(error))"))
    }

    func recordingOutput(_ recordingOutput: SCRecordingOutput, didFailWithError error: any Error) {
        events.yield(.failed("recording failed: \(describe(error))"))
    }

    func recordingOutputDidFinishRecording(_ recordingOutput: SCRecordingOutput) {
        events.yield(.finished)
    }
}

func record(_ args: Arguments) async throws {
    let (events, continuation) = AsyncStream.makeStream(of: RecordEvent.self)

    // SIGINT (sigillum record stop) and SIGTERM end the recording cleanly
    // instead of killing the process before the file is finalized.
    var sources: [any DispatchSourceSignal] = []
    for sig in [SIGINT, SIGTERM] {
        signal(sig, SIG_IGN)
        let source = DispatchSource.makeSignalSource(signal: sig, queue: .global())
        source.setEventHandler { continuation.yield(.stop) }
        source.resume()
        sources.append(source)
    }
    defer { sources.forEach { $0.cancel() } }

    // The pid lets sigillum end a helper that never gets to record, for
    // example one waiting on the Screen Recording permission; "started"
    // tells it the capture runs.
    let pidFile = args.pidFile!
    try "\(getpid())\n".write(toFile: pidFile, atomically: true, encoding: .utf8)

    let filter = try await contentFilter(for: args.target)
    let config = configuration(for: filter, maxEdge: maxVideoEdge)
    config.minimumFrameInterval = CMTime(value: 1, timescale: 30)

    let delegate = RecordDelegate(continuation)
    let stream = SCStream(filter: filter, configuration: config, delegate: delegate)

    // sigillum reserves the output as an empty file; the writer wants none there.
    try? FileManager.default.removeItem(atPath: args.out)
    let output = SCRecordingOutputConfiguration()
    output.outputURL = URL(fileURLWithPath: args.out)
    output.outputFileType = .mp4
    output.videoCodecType = .h264
    let recording = SCRecordingOutput(configuration: output, delegate: delegate)
    try stream.addRecordingOutput(recording)

    try await stream.startCapture()
    try "\(getpid()) started\n".write(toFile: pidFile, atomically: true, encoding: .utf8)

    let limit = Task {
        guard args.seconds > 0, (try? await Task.sleep(for: .seconds(args.seconds))) != nil else { return }
        continuation.yield(.stop)
    }
    defer { limit.cancel() }

    var stopping = false
    var finishTimer: Task<Void, Never>?
    defer { finishTimer?.cancel() }
    for await event in events {
        switch event {
        case .failed(let message):
            if !stopping { try? await stream.stopCapture() }
            throw CaptureError(message)
        case .finished:
            return
        case .stop:
            guard !stopping else { continue }
            stopping = true
            try await stream.stopCapture()
            finishTimer = Task {
                guard (try? await Task.sleep(for: .seconds(finishSeconds))) != nil else { return }
                continuation.yield(.failed("the recording did not finish within \(finishSeconds)s"))
            }
        }
    }
}
