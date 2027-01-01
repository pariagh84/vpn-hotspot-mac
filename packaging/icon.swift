import AppKit
// icon.swift <app> <assets folder> <out.png>: draws a 1024 px icon on Apple's grid.
let a = CommandLine.arguments, app = a[1], assets = a[2], square = a.count > 4 // square: the picture alone, without rounded corners
func c(_ h: UInt32, _ al: CGFloat = 1) -> NSColor { NSColor(srgbRed: CGFloat(h >> 16 & 255) / 255, green: CGFloat(h >> 8 & 255) / 255, blue: CGFloat(h & 255) / 255, alpha: al) }
let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 1024, pixelsHigh: 1024, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
let g = NSGraphicsContext.current!; g.imageInterpolation = .high; g.shouldAntialias = true
let box = NSRect(x: 100, y: 100, width: 824, height: 824), plate = NSBezierPath(roundedRect: box, xRadius: square ? 0 : 186, yRadius: square ? 0 : 186)
func shadowed(_ blur: CGFloat, _ dy: CGFloat, _ color: NSColor, _ draw: () -> Void) { g.saveGraphicsState(); let s = NSShadow(); s.shadowBlurRadius = blur; s.shadowOffset = NSSize(width: 0, height: dy); s.shadowColor = color; s.set(); draw(); g.restoreGraphicsState() }
func gradient(_ top: NSColor, _ bottom: NSColor) { NSGradient(starting: top, ending: bottom)!.draw(in: plate, angle: -90) }
func line(_ p: NSBezierPath, _ w: CGFloat, _ color: NSColor) { p.lineWidth = w; p.lineCapStyle = .round; p.lineJoinStyle = .round; color.setStroke(); p.stroke() }
func image(_ n: String) -> NSImage { NSImage(contentsOfFile: assets + "/" + n)! }
func fill(_ p: NSBezierPath, _ top: NSColor, _ bottom: NSColor) { NSGradient(starting: top, ending: bottom)!.draw(in: p, angle: -90) }
func circle(_ x: CGFloat, _ y: CGFloat, _ r: CGFloat) -> NSBezierPath { NSBezierPath(ovalIn: NSRect(x: x - r, y: y - r, width: r * 2, height: r * 2)) }
func round(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat, _ r: CGFloat) -> NSBezierPath { NSBezierPath(roundedRect: NSRect(x: x, y: y, width: w, height: h), xRadius: r, yRadius: r) }
func glow(_ x: CGFloat, _ y: CGFloat, _ r: CGFloat, _ color: NSColor) { NSGradient(starting: color, ending: color.withAlphaComponent(0))!.draw(fromCenter: NSPoint(x: x, y: y), radius: 0, toCenter: NSPoint(x: x, y: y), radius: r, options: []) }
if !square { shadowed(28, -12, c(0, 0.35)) { c(0x222222).setFill(); plate.fill() } }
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
case "Kabootar":
    // A niche of a pigeon tower, lit, with a pigeon that came home.
    fill(NSBezierPath(rect: box), c(0xEBC79B), c(0xB87445))
    func niche(_ x: CGFloat, _ low: CGFloat, _ w: CGFloat, _ h: CGFloat) -> NSBezierPath {
        let p = NSBezierPath(), l = x - w / 2, r = x + w / 2, top = low + h, spring = top - w * 0.62
        p.move(to: NSPoint(x: l, y: low)); p.line(to: NSPoint(x: l, y: spring))
        p.curve(to: NSPoint(x: x, y: top), controlPoint1: NSPoint(x: l, y: spring + w * 0.36), controlPoint2: NSPoint(x: x - w * 0.16, y: top - w * 0.10))
        p.curve(to: NSPoint(x: r, y: spring), controlPoint1: NSPoint(x: x + w * 0.16, y: top - w * 0.10), controlPoint2: NSPoint(x: r, y: spring + w * 0.36))
        p.line(to: NSPoint(x: r, y: low)); p.close(); return p
    }
    for x: CGFloat in [118, 906] { fill(niche(x, 262, 150, 300), c(0x5E3A22), c(0x8C5B39)) }
    for x: CGFloat in [172, 852] { fill(niche(x, 690, 150, 300), c(0x6B452B), c(0x9A683F)) }
    for y: CGFloat in [236, 664] { for (x, w) in [(100, 158), (766, 158)] as [(CGFloat, CGFloat)] { c(0x7B4B2B, 0.45).setFill(); NSRect(x: x, y: y, width: w, height: 9).fill(); c(0xFFE9C9, 0.55).setFill(); NSRect(x: x, y: y - 7, width: w, height: 7).fill() } }
    shadowed(34, -10, c(0x4A2A14, 0.55)) { c(0xF4DDBC).setFill(); niche(512, 196, 540, 664).fill() }
    let door = niche(512, 196, 462, 612)
    fill(door, c(0x0E5D58), c(0x35C2B2))
    g.saveGraphicsState(); door.addClip()
    glow(512, 430, 330, c(0xD8FFF4, 0.75))
    c(0x0A4A46, 0.55).setFill(); NSRect(x: 260, y: 196, width: 504, height: 16).fill(); g.restoreGraphicsState()
    // the sill
    shadowed(18, -8, c(0x4A2A14, 0.45)) { fill(round(206, 158, 612, 52, 20), c(0xFBE9CF), c(0xE2BC8C)) }
    let bird = NSBezierPath(); bird.move(to: NSPoint(x: 276, y: 236))
    bird.curve(to: NSPoint(x: 428, y: 366), controlPoint1: NSPoint(x: 322, y: 272), controlPoint2: NSPoint(x: 360, y: 322))
    bird.curve(to: NSPoint(x: 560, y: 470), controlPoint1: NSPoint(x: 482, y: 400), controlPoint2: NSPoint(x: 528, y: 424))
    bird.curve(to: NSPoint(x: 655, y: 552), controlPoint1: NSPoint(x: 574, y: 524), controlPoint2: NSPoint(x: 606, y: 554))
    bird.curve(to: NSPoint(x: 722, y: 500), controlPoint1: NSPoint(x: 692, y: 550), controlPoint2: NSPoint(x: 716, y: 528))
    bird.line(to: NSPoint(x: 764, y: 482)); bird.line(to: NSPoint(x: 720, y: 470))
    bird.curve(to: NSPoint(x: 668, y: 296), controlPoint1: NSPoint(x: 738, y: 414), controlPoint2: NSPoint(x: 722, y: 338))
    bird.curve(to: NSPoint(x: 500, y: 244), controlPoint1: NSPoint(x: 624, y: 260), controlPoint2: NSPoint(x: 566, y: 244))
    bird.curve(to: NSPoint(x: 330, y: 230), controlPoint1: NSPoint(x: 440, y: 244), controlPoint2: NSPoint(x: 392, y: 256))
    bird.line(to: NSPoint(x: 268, y: 206)); bird.close()
    for x: CGFloat in [536, 590] { let leg = NSBezierPath(); leg.move(to: NSPoint(x: x, y: 262)); leg.line(to: NSPoint(x: x + 4, y: 214)); leg.line(to: NSPoint(x: x + 34, y: 212)); line(leg, 13, c(0xE2683C)) }
    shadowed(22, -10, c(0x06302D, 0.5)) { c(0xFFFFFF).setFill(); bird.fill() }
    fill(bird, c(0xFFFFFF), c(0xE9DDCB))
    g.saveGraphicsState(); bird.addClip()
    glow(640, 440, 92, c(0x35C2B2, 0.55)); glow(672, 420, 70, c(0xA87BD0, 0.35))  // the shimmer on the neck
    g.restoreGraphicsState()
    let wing = NSBezierPath(); wing.move(to: NSPoint(x: 596, y: 404))
    wing.curve(to: NSPoint(x: 318, y: 264), controlPoint1: NSPoint(x: 508, y: 446), controlPoint2: NSPoint(x: 396, y: 340))
    wing.curve(to: NSPoint(x: 600, y: 320), controlPoint1: NSPoint(x: 420, y: 268), controlPoint2: NSPoint(x: 560, y: 262))
    wing.curve(to: NSPoint(x: 596, y: 404), controlPoint1: NSPoint(x: 622, y: 350), controlPoint2: NSPoint(x: 618, y: 384)); wing.close()
    fill(wing, c(0xE8DAC5), c(0xC7B195))
    g.saveGraphicsState(); wing.addClip()
    for d: CGFloat in [0, 46] { let bar = NSBezierPath(); bar.move(to: NSPoint(x: 470 - d, y: 420 - d * 0.5)); bar.curve(to: NSPoint(x: 520 - d, y: 262), controlPoint1: NSPoint(x: 500 - d, y: 370), controlPoint2: NSPoint(x: 522 - d, y: 320)); line(bar, 15, c(0x8B7358, 0.75)) }
    g.restoreGraphicsState()
    c(0xFFFFFF).setFill(); circle(664, 502, 17).fill(); c(0xE2683C).setFill(); circle(664, 502, 14).fill(); c(0x2A1A10).setFill(); circle(664, 502, 8).fill()
    let beak = NSBezierPath(); beak.move(to: NSPoint(x: 719, y: 503)); beak.line(to: NSPoint(x: 770, y: 481)); beak.line(to: NSPoint(x: 719, y: 468)); beak.close(); c(0xC98A5B).setFill(); beak.fill()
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
let rim = NSBezierPath(roundedRect: box.insetBy(dx: 2, dy: 2), xRadius: 184, yRadius: 184); rim.lineWidth = 4; c(0xFFFFFF, 0.14).setStroke(); if !square { rim.stroke() }
try! rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: a[3]))
