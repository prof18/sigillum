// Draws SigillumCapture's icon: a red sealing-wax seal with a camera
// aperture pressed into it. Run: swift script/make-icon.swift <out.png>
// (1024×1024; script/build-helper.sh turns it into AppIcon.icns).
import AppKit
import CoreGraphics
import Foundation

let size = 1024.0
let center = CGPoint(x: size / 2, y: size / 2)

func color(_ hex: UInt32, _ alpha: CGFloat = 1) -> CGColor {
    CGColor(
        srgbRed: CGFloat((hex >> 16) & 0xFF) / 255,
        green: CGFloat((hex >> 8) & 0xFF) / 255,
        blue: CGFloat(hex & 0xFF) / 255,
        alpha: alpha
    )
}

/// The wax outline: a circle whose edge bulges unevenly, like poured wax.
func waxPath(radius: Double) -> CGPath {
    let path = CGMutablePath()
    let steps = 720
    for i in 0...steps {
        let t = Double(i) / Double(steps) * 2 * .pi
        let r = radius
            + 14 * sin(5 * t + 0.4)
            + 9 * sin(9 * t + 1.3)
            + 6 * sin(17 * t + 2.1)
        let p = CGPoint(x: center.x + r * cos(t), y: center.y + r * sin(t))
        i == 0 ? path.move(to: p) : path.addLine(to: p)
    }
    path.closeSubpath()
    return path
}

/// Six aperture blades: each edge runs from a point on the outer ring to the
/// inner hexagon, rotated, like a camera iris.
func aperturePath(outer: Double, inner: Double) -> CGPath {
    let path = CGMutablePath()
    for k in 0..<6 {
        let a = Double(k) * .pi / 3
        let start = CGPoint(x: center.x + outer * cos(a), y: center.y + outer * sin(a))
        let end = CGPoint(x: center.x + inner * cos(a + .pi / 3 * 1.6), y: center.y + inner * sin(a + .pi / 3 * 1.6))
        path.move(to: start)
        path.addLine(to: end)
    }
    // The central opening.
    let hex = CGMutablePath()
    for k in 0...6 {
        let a = Double(k) * .pi / 3 + .pi / 3 * 1.6
        let p = CGPoint(x: center.x + inner * cos(a), y: center.y + inner * sin(a))
        k == 0 ? hex.move(to: p) : hex.addLine(to: p)
    }
    path.addPath(hex)
    path.addEllipse(in: CGRect(x: center.x - outer, y: center.y - outer, width: outer * 2, height: outer * 2))
    return path
}

guard CommandLine.arguments.count == 2 else {
    FileHandle.standardError.write(Data("usage: swift script/make-icon.swift <out.png>\n".utf8))
    exit(2)
}
let space = CGColorSpace(name: CGColorSpace.sRGB)!
let ctx = CGContext(
    data: nil, width: Int(size), height: Int(size), bitsPerComponent: 8, bytesPerRow: 0,
    space: space, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
)!

// Drop shadow under the seal.
let wax = waxPath(radius: 400)
ctx.saveGState()
ctx.setShadow(offset: CGSize(width: 0, height: -18), blur: 40, color: color(0x000000, 0.45))
ctx.addPath(wax)
ctx.setFillColor(color(0x8E1B1F))
ctx.fillPath()
ctx.restoreGState()

// Wax body: light from the top left.
ctx.saveGState()
ctx.addPath(wax)
ctx.clip()
let body = CGGradient(colorsSpace: space, colors: [color(0xD9473C), color(0xA3201F), color(0x5E0C10)] as CFArray, locations: [0, 0.55, 1])!
ctx.drawRadialGradient(body, startCenter: CGPoint(x: center.x - 170, y: center.y + 190), startRadius: 0,
                       endCenter: center, endRadius: 470, options: [.drawsAfterEndLocation])
ctx.restoreGState()

// Pressed-in disc: a darker well with a lit lower rim and a shaded upper rim.
let well = CGRect(x: center.x - 300, y: center.y - 300, width: 600, height: 600)
ctx.saveGState()
ctx.addEllipse(in: well)
ctx.clip()
let wellFill = CGGradient(colorsSpace: space, colors: [color(0x7A1416), color(0xA82A26)] as CFArray, locations: [0, 1])!
ctx.drawLinearGradient(wellFill, start: CGPoint(x: center.x, y: center.y + 300), end: CGPoint(x: center.x, y: center.y - 300), options: [])
ctx.restoreGState()
// One continuous rim, shaded at the top and lit at the bottom like a pressed edge.
ctx.saveGState()
ctx.addEllipse(in: well)
ctx.setLineWidth(16)
ctx.replacePathWithStrokedPath()
ctx.clip()
let rim = CGGradient(colorsSpace: space, colors: [color(0x3E0507, 0.85), color(0x8E1B1F, 0.5), color(0xF2836E, 0.75)] as CFArray, locations: [0, 0.5, 1])!
ctx.drawLinearGradient(rim, start: CGPoint(x: center.x, y: center.y + 310), end: CGPoint(x: center.x, y: center.y - 310), options: [])
ctx.restoreGState()

// The aperture, embossed: a dark offset copy, then the raised light lines.
ctx.setLineCap(.round)
ctx.setLineJoin(.round)
ctx.setLineWidth(26)
ctx.saveGState()
ctx.translateBy(x: 6, y: -8)
ctx.addPath(aperturePath(outer: 205, inner: 78))
ctx.setStrokeColor(color(0x3E0507, 0.8))
ctx.strokePath()
ctx.restoreGState()
ctx.addPath(aperturePath(outer: 205, inner: 78))
ctx.setStrokeColor(color(0xF2A08C))
ctx.strokePath()

// A soft highlight on the wax, top left.
ctx.saveGState()
ctx.addPath(wax)
ctx.clip()
let shine = CGGradient(colorsSpace: space, colors: [color(0xFFFFFF, 0.28), color(0xFFFFFF, 0)] as CFArray, locations: [0, 1])!
ctx.drawRadialGradient(shine, startCenter: CGPoint(x: center.x - 200, y: center.y + 230), startRadius: 0,
                       endCenter: CGPoint(x: center.x - 200, y: center.y + 230), endRadius: 230, options: [])
ctx.restoreGState()

let image = ctx.makeImage()!
let rep = NSBitmapImageRep(cgImage: image)
guard let png = rep.representation(using: .png, properties: [:]) else { exit(1) }
try png.write(to: URL(fileURLWithPath: CommandLine.arguments[1]))
