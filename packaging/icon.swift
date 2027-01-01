import AppKit
// icon.swift <app> <assets folder> <out.png>: draws a 1024 px icon on Apple's grid.
let a = CommandLine.arguments, app = a[1], assets = a[2]
func c(_ h: UInt32, _ al: CGFloat = 1) -> NSColor { NSColor(srgbRed: CGFloat(h >> 16 & 255) / 255, green: CGFloat(h >> 8 & 255) / 255, blue: CGFloat(h & 255) / 255, alpha: al) }
let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 1024, pixelsHigh: 1024, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
let g = NSGraphicsContext.current!; g.imageInterpolation = .high; g.shouldAntialias = true
let box = NSRect(x: 100, y: 100, width: 824, height: 824), plate = NSBezierPath(roundedRect: box, xRadius: 186, yRadius: 186)
func shadowed(_ blur: CGFloat, _ dy: CGFloat, _ color: NSColor, _ draw: () -> Void) { g.saveGraphicsState(); let s = NSShadow(); s.shadowBlurRadius = blur; s.shadowOffset = NSSize(width: 0, height: dy); s.shadowColor = color; s.set(); draw(); g.restoreGraphicsState() }
func gradient(_ top: NSColor, _ bottom: NSColor) { NSGradient(starting: top, ending: bottom)!.draw(in: plate, angle: -90) }
func line(_ p: NSBezierPath, _ w: CGFloat, _ color: NSColor) { p.lineWidth = w; p.lineCapStyle = .round; p.lineJoinStyle = .round; color.setStroke(); p.stroke() }
func image(_ n: String) -> NSImage { NSImage(contentsOfFile: assets + "/" + n)! }
func fill(_ p: NSBezierPath, _ top: NSColor, _ bottom: NSColor) { NSGradient(starting: top, ending: bottom)!.draw(in: p, angle: -90) }
func circle(_ x: CGFloat, _ y: CGFloat, _ r: CGFloat) -> NSBezierPath { NSBezierPath(ovalIn: NSRect(x: x - r, y: y - r, width: r * 2, height: r * 2)) }
func round(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat, _ r: CGFloat) -> NSBezierPath { NSBezierPath(roundedRect: NSRect(x: x, y: y, width: w, height: h), xRadius: r, yRadius: r) }
func glow(_ x: CGFloat, _ y: CGFloat, _ r: CGFloat, _ color: NSColor) { NSGradient(starting: color, ending: color.withAlphaComponent(0))!.draw(fromCenter: NSPoint(x: x, y: y), radius: 0, toCenter: NSPoint(x: x, y: y), radius: r, options: []) }
shadowed(28, -12, c(0, 0.35)) { c(0x222222).setFill(); plate.fill() }
g.saveGraphicsState(); plate.addClip()
switch app {
case "ShirOKhorshid":
    // The flag, with the white band wide enough to hold the whole emblem.
    c(0xFFFFFF).setFill(); box.fill()
    fill(NSBezierPath(rect: NSRect(x: 100, y: 726, width: 824, height: 198)), c(0x2FB552), c(0x1C8A36))
    fill(NSBezierPath(rect: NSRect(x: 100, y: 100, width: 824, height: 198)), c(0xE8141C), c(0xB80006))
    fill(NSBezierPath(rect: NSRect(x: 100, y: 298, width: 824, height: 428)), c(0xFFFFFF), c(0xF1EEE6))
    g.saveGraphicsState(); NSRect(x: 100, y: 298, width: 824, height: 428).clip(); glow(512, 512, 350, c(0xFFC93C, 0.4)); g.restoreGraphicsState()
    let lion = image("lion.png"), w: CGFloat = 466, h = w * 536 / 600
    shadowed(16, -7, c(0x6B4300, 0.38)) { lion.draw(in: NSRect(x: 512 - w / 2, y: 512 - h / 2, width: w, height: h)) }
case "AzadiTunnel": image("icon-original.png").draw(in: box)
case "SNISpoofer":
    // The web, wearing a mask.
    gradient(c(0x5A4BE8), c(0x1A1546)); glow(512, 560, 520, c(0x8E7BFF, 0.45))
    let ball = circle(512, 506, 292)
    shadowed(60, -26, c(0x080520, 0.6)) { c(0x1FA97F).setFill(); ball.fill() }
    fill(ball, c(0x9CFBDD), c(0x1C9C78))
    g.saveGraphicsState(); ball.addClip()
    for w in [0.0, 150, 292] { let p = NSBezierPath(ovalIn: NSRect(x: 512 - w, y: 214, width: w * 2, height: 584)); p.lineWidth = 13; c(0x0B5C47, 0.42).setStroke(); p.stroke() }
    for y in [330.0, 506, 682] { let p = NSBezierPath(); p.move(to: NSPoint(x: 200, y: y)); p.curve(to: NSPoint(x: 824, y: y), controlPoint1: NSPoint(x: 400, y: y + (y - 506) * 0.24), controlPoint2: NSPoint(x: 624, y: y + (y - 506) * 0.24)); p.lineWidth = 13; c(0x0B5C47, 0.42).setStroke(); p.stroke() }
    glow(410, 700, 260, c(0xFFFFFF, 0.38))
    g.restoreGraphicsState()
    let mask = NSBezierPath(), mx: CGFloat = 512, my: CGFloat = 520
    func at(_ x: CGFloat, _ y: CGFloat) -> NSPoint { NSPoint(x: mx + x, y: my + y) }
    mask.move(to: at(-356, 92))
    mask.curve(to: at(0, 92), controlPoint1: at(-250, 164), controlPoint2: at(-96, 168))
    mask.curve(to: at(356, 92), controlPoint1: at(96, 168), controlPoint2: at(250, 164))
    mask.curve(to: at(0, -44), controlPoint1: at(338, -148), controlPoint2: at(92, -188))
    mask.curve(to: at(-356, 92), controlPoint1: at(-92, -188), controlPoint2: at(-338, -148))
    mask.close()
    for s in [-1.0, 1.0] { // the eyes
        let e = NSBezierPath()
        e.move(to: at(s * 236, 40)); e.curve(to: at(s * 72, -6), controlPoint1: at(s * 186, 82), controlPoint2: at(s * 104, 66)); e.curve(to: at(s * 236, 40), controlPoint1: at(s * 112, -62), controlPoint2: at(s * 222, -52)); e.close()
        mask.append(s < 0 ? e : e.reversed)
    }
    mask.windingRule = .evenOdd
    shadowed(36, -16, c(0x0A0628, 0.55)) { c(0xF2553A).setFill(); mask.fill() }
    fill(mask, c(0xFF9A76), c(0xEE4630)); mask.lineWidth = 5; c(0xFFD2BF, 0.75).setStroke(); mask.stroke()
case "Injector":
    // A payload shooting out of a tunnel.
    gradient(c(0x1F5A5E), c(0x061315))
    let steps = 7
    for i in 0..<steps {
        let t = CGFloat(i) / CGFloat(steps - 1), r = 400 - 290 * pow(t, 0.8), x = 512 + 62 * t, y = 512 + 40 * t
        fill(circle(x, y, r), NSColor(srgbRed: 0.10 - 0.08 * t, green: 0.33 - 0.24 * t, blue: 0.35 - 0.25 * t, alpha: 1), NSColor(srgbRed: 0.03, green: 0.13 - 0.08 * t, blue: 0.14 - 0.08 * t, alpha: 1))
        let ring = circle(x, y, r); ring.lineWidth = 7; c(0xC8F04B, 0.10 + 0.5 * t).setStroke(); ring.stroke()
    }
    glow(574, 552, 200, c(0xE9FF8A, 0.95)); c(0xFBFFE8).setFill(); circle(574, 552, 40).fill()
    g.saveGraphicsState()
    let turn = NSAffineTransform(); turn.translateX(by: 440, yBy: 408); turn.rotate(byDegrees: 47); turn.concat()
    shadowed(44, -18, c(0, 0.6)) { c(0xC8F04B).setFill(); round(-214, -96, 372, 192, 96).fill() }
    fill(round(-214, -96, 372, 192, 96), c(0xEBFF86), c(0xA5D61F))
    fill(round(-184, 34, 300, 34, 17), c(0xFFFFFF, 0.65), c(0xFFFFFF, 0.1))
    let v = NSBezierPath(); v.move(to: NSPoint(x: -62, y: 48)); v.line(to: NSPoint(x: -116, y: 0)); v.line(to: NSPoint(x: -62, y: -48)); line(v, 32, c(0x16300A))
    let u = NSBezierPath(); u.move(to: NSPoint(x: 42, y: 48)); u.line(to: NSPoint(x: -12, y: 0)); u.line(to: NSPoint(x: 42, y: -48)); line(u, 32, c(0x16300A, 0.5))
    g.restoreGraphicsState()
default: // VPNHotspot
    // A Mac sending its connection to the phone beside it.
    gradient(c(0x6FC3FF), c(0x1747D1)); glow(470, 560, 480, c(0xD6F0FF, 0.55))
    for (i, r) in [404.0, 310, 216].enumerated() { let p = NSBezierPath(); p.appendArc(withCenter: NSPoint(x: 470, y: 500), radius: r, startAngle: 38, endAngle: 142); line(p, 34, c(0xFFFFFF, [0.35, 0.62, 0.95][i])) }
    shadowed(46, -20, c(0x06206B, 0.5)) { c(0xFFFFFF).setFill(); round(238, 314, 464, 314, 40).fill() }
    fill(round(238, 314, 464, 314, 40), c(0xFFFFFF), c(0xDCE8FB)); fill(round(262, 340, 416, 264, 20), c(0x2A62E8), c(0x0B2A86))
    shadowed(22, -10, c(0x06206B, 0.45)) { c(0xF2F7FF).setFill(); round(176, 262, 588, 62, 31).fill() }
    fill(round(176, 262, 588, 62, 31), c(0xFFFFFF), c(0xBFD2F2)); fill(round(408, 300, 124, 24, 12), c(0x9FB8E4), c(0xB9CDEE))
    shadowed(40, -16, c(0x06206B, 0.6)) { c(0x0A1738).setFill(); round(640, 216, 196, 370, 46).fill() }
    fill(round(640, 216, 196, 370, 46), c(0xFFFFFF), c(0xC9DAF5)); fill(round(656, 232, 164, 338, 32), c(0x5CF0B4), c(0x10A56C)); c(0x0A3B28, 0.75).setFill(); round(706, 536, 64, 18, 9).fill()
    let tick = NSBezierPath(); tick.move(to: NSPoint(x: 696, y: 396)); tick.line(to: NSPoint(x: 727, y: 364)); tick.line(to: NSPoint(x: 782, y: 428)); line(tick, 28, c(0xFFFFFF))
}
g.restoreGraphicsState()
let rim = NSBezierPath(roundedRect: box.insetBy(dx: 2, dy: 2), xRadius: 184, yRadius: 184); rim.lineWidth = 4; c(0xFFFFFF, 0.14).setStroke(); rim.stroke()
try! rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: a[3]))
