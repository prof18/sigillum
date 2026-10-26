import AppKit
import CaptureCore
import Foundation

// SigillumCapture is started by sigillum through `open`, so its exit status is
// lost: every outcome goes to the --result file as "ok" or "error: …".

let argv = Array(CommandLine.arguments.dropFirst())

func finish(_ line: String, result: String?) -> Never {
    if let result {
        try? (line + "\n").write(toFile: result, atomically: true, encoding: .utf8)
    }
    if line != "ok" {
        FileHandle.standardError.write(Data((line + "\n").utf8))
    }
    exit(line == "ok" ? 0 : 1)
}

let args: Arguments
do {
    args = try Arguments.parse(argv)
} catch {
    finish("error: \(error)", result: Arguments.resultPath(in: argv))
}

// ScreenCaptureKit and CoreGraphics need a window server connection
// (SCShareableContent.info(for:) asserts in CGS_REQUIRE_INIT without one).
// Creating the shared application opens it; .prohibited keeps the helper out
// of the Dock and the app switcher.
let app = NSApplication.shared
app.setActivationPolicy(.prohibited)

Task {
    do {
        switch args.mode {
        case .screenshot:
            try await screenshot(args)
        case .record:
            try await record(args)
        }
        finish("ok", result: args.result)
    } catch {
        finish("error: \(describe(error))", result: args.result)
    }
}
RunLoop.main.run()
