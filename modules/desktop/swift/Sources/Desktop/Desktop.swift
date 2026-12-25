import Foundation
import AppKit
import ApplicationServices
import CoreGraphics
import Vision

// The implementation of package desktop on macOS: the accessibility API,
// simulated keystrokes, the clipboard and Vision.

func makeSystem() throws -> any System { MacDesktop() }

/// AXFailure is an accessibility call that failed, which Go reports as a
/// native error without a code.
struct AXFailure: Error {
    let message: String
}

final class MacDesktop: System {
    // MARK: Permissions

    func trusted(p: Permission) -> Bool {
        switch p {
        case .accessibility:
            return AXIsProcessTrusted()
        case .screenRecording:
            return CGPreflightScreenCaptureAccess()
        case .inputMonitoring:
            return CGPreflightListenEventAccess()
        }
    }

    func requestAccess(p: Permission) throws -> Bool {
        switch p {
        case .accessibility:
            let options = [kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: true]
            return AXIsProcessTrustedWithOptions(options as CFDictionary)
        case .screenRecording:
            return CGRequestScreenCaptureAccess()
        case .inputMonitoring:
            return CGRequestListenEventAccess()
        }
    }

    // MARK: The frontmost app and its focused element

    func focusedApp() throws -> App {
        guard let app = NSWorkspace.shared.frontmostApplication else {
            throw DesktopError.noTarget
        }
        return Self.info(for: app)
    }

    func runningApps() throws -> [App] {
        NSWorkspace.shared.runningApplications
            .filter { $0.activationPolicy == .regular && !$0.isTerminated }
            .map(Self.info)
            .filter { !$0.name.isEmpty }
            .sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }

    func findApp(bundleID: String) throws -> App {
        guard let app = NSRunningApplication.runningApplications(withBundleIdentifier: bundleID).first else {
            throw DesktopError.noTarget
        }
        return Self.info(for: app)
    }

    // MARK: Browser tabs

    func browserPages() throws -> [BrowserPage] {
        var pages: [BrowserPage] = []
        var firstError: Error?
        for browser in Self.scriptableBrowsers {
            guard let app = NSRunningApplication.runningApplications(withBundleIdentifier: browser.id).first,
                  !app.isTerminated else { continue }
            do {
                pages += try Self.pages(ofBrowser: browser.id, named: app.localizedName ?? browser.name)
            } catch {
                if firstError == nil { firstError = error }
            }
        }
        if pages.isEmpty, let firstError { throw firstError }
        return pages
    }

    /// scriptableBrowsers are the browsers whose AppleScript dictionary lists
    /// the tabs of their windows.
    private static let scriptableBrowsers: [(id: String, name: String)] = [
        ("com.apple.Safari", "Safari"),
        ("com.apple.SafariTechnologyPreview", "Safari Technology Preview"),
        ("com.google.Chrome", "Google Chrome"),
        ("com.google.Chrome.beta", "Google Chrome Beta"),
        ("com.google.Chrome.canary", "Google Chrome Canary"),
        ("org.chromium.Chromium", "Chromium"),
        ("com.brave.Browser", "Brave Browser"),
        ("com.microsoft.edgemac", "Microsoft Edge"),
        ("com.vivaldi.Vivaldi", "Vivaldi"),
        ("com.operasoftware.Opera", "Opera"),
    ]

    private static func pages(ofBrowser bundleID: String, named appName: String) throws -> [BrowserPage] {
        let source = """
        tell application id "\(bundleID)"
            set out to ""
            repeat with w in windows
                repeat with t in tabs of w
                    try
                        set out to out & (URL of t as text) & (ASCII character 9) & (name of t as text) & (ASCII character 10)
                    end try
                end repeat
            end repeat
            return out
        end tell
        """
        guard let script = NSAppleScript(source: source) else {
            throw AXFailure(message: "cannot compile the AppleScript for \(appName)")
        }
        var errorInfo: NSDictionary?
        let result = script.executeAndReturnError(&errorInfo)
        if let info = errorInfo {
            let message = info["NSAppleScriptErrorBriefMessage"] as? String ?? "AppleScript failed"
            throw AXFailure(message: message)
        }
        let output = result.stringValue ?? ""
        var pages: [BrowserPage] = []
        for line in output.split(whereSeparator: \.isNewline) {
            let columns = line.split(separator: "\t", maxSplits: 1, omittingEmptySubsequences: false)
            guard let raw = columns.first else { continue }
            let url = String(raw).trimmingCharacters(in: .whitespaces)
            if url.isEmpty { continue }
            let title = columns.count > 1 ? String(columns[1]) : ""
            pages.append(BrowserPage(app: appName, title: title, url: url))
        }
        return pages
    }

    /// info is the app as the settings page shows it. Electron apps often
    /// report "Electron" as their name and keep the name the user knows in
    /// CFBundleDisplayName.
    private static func info(for app: NSRunningApplication) -> App {
        var name = app.localizedName ?? ""
        if let url = app.bundleURL,
           let bundle = Bundle(url: url),
           let display = bundle.object(forInfoDictionaryKey: "CFBundleDisplayName") as? String,
           !display.isEmpty {
            name = display
        }
        return App(
            pid: Int(app.processIdentifier),
            name: name,
            bundleID: app.bundleIdentifier ?? ""
        )
    }

    func windowBounds(pid: Int) throws -> Bounds {
        guard pid > 0 else { throw DesktopError.noTarget }
        // The window list needs no permission: the accessibility API does, and
        // the permission guide asks for that permission.
        let options: CGWindowListOption = [.optionOnScreenOnly, .excludeDesktopElements]
        guard let windows = CGWindowListCopyWindowInfo(options, kCGNullWindowID) as? [[String: Any]] else {
            throw DesktopError.noTarget
        }
        var best: Bounds?
        var bestArea = 0.0
        for window in windows {
            guard let owner = window[kCGWindowOwnerPID as String] as? Int, owner == pid else { continue }
            guard let layer = window[kCGWindowLayer as String] as? Int, layer == 0 else { continue }
            guard let rect = window[kCGWindowBounds as String] as? [String: Any],
                  let frame = CGRect(dictionaryRepresentation: rect as CFDictionary) else { continue }
            let area = Double(frame.width * frame.height)
            if area > bestArea {
                bestArea = area
                best = Bounds(x: Double(frame.origin.x), y: Double(frame.origin.y),
                              width: Double(frame.width), height: Double(frame.height))
            }
        }
        guard let best else { throw DesktopError.noTarget }
        return best
    }

    func focusedTarget(pid: Int) throws -> any Target {
        guard pid > 0 else { throw DesktopError.noTarget }
        let appEl = AXUIElementCreateApplication(pid_t(pid))
        AXUIElementSetMessagingTimeout(appEl, 3.0)

        // Three tries with a short pause: the app may still be handling the
        // key press that asked for this.
        for attempt in 0..<3 {
            if attempt > 0 { usleep(100_000) }
            if let el = Self.focusedElement(of: appEl) {
                AXUIElementSetMessagingTimeout(el, 3.0)
                return AXTarget(element: el)
            }
            let system = AXUIElementCreateSystemWide()
            var value: CFTypeRef?
            if AXUIElementCopyAttributeValue(
                system, kAXFocusedApplicationAttribute as CFString, &value) == .success,
               let focusedApp = value {
                let focused = focusedApp as! AXUIElement
                AXUIElementSetMessagingTimeout(focused, 3.0)
                if let el = Self.focusedElement(of: focused) {
                    AXUIElementSetMessagingTimeout(el, 3.0)
                    return AXTarget(element: el)
                }
            }
        }

        // Nothing focused that holds text: the app itself may still answer for
        // a selection, as a web view does.
        return AXTarget(element: appEl)
    }

    private static func focusedElement(of element: AXUIElement) -> AXUIElement? {
        var value: CFTypeRef?
        guard AXUIElementCopyAttributeValue(
            element, kAXFocusedUIElementAttribute as CFString, &value) == .success,
            let focused = value else { return nil }
        return (focused as! AXUIElement)
    }

    // MARK: Simulated input

    /// copySelection presses Cmd+C and reads the text it copied, then puts
    /// back what the clipboard held, every item with every type, so a
    /// screenshot or a copied file survives the read.
    ///
    /// Clipboard history apps record every change of the clipboard, so the
    /// copy is careful to make as few as it can:
    ///   - nothing is written back when Cmd+C copied nothing;
    ///   - nothing is written back when something else wrote the clipboard
    ///     after the copy, such as a screenshot landing: that is newer than
    ///     what was saved, and putting the old contents back would bury it;
    ///   - what is written back carries nspasteboard.org's transient mark,
    ///     which history apps that follow the convention leave out, so the
    ///     old contents do not show again at the top of their list.
    func copySelection(pid: Int) throws -> String {
        let pasteboard = NSPasteboard.general
        var saved = PasteboardSnapshot(pasteboard)
        var base = pasteboard.changeCount
        postKey(8, flags: .maskCommand) // C, kVK_ANSI_C
        // Wait for the copy to land: the app may take a moment.
        let deadline = Date().addingTimeInterval(1.5)
        while Date() < deadline {
            let count = pasteboard.changeCount
            if count != base {
                if let text = pasteboard.string(forType: .string), !text.isEmpty {
                    if let saved, pasteboard.changeCount == count {
                        saved.restore(to: pasteboard)
                    }
                    return text
                }
                if Self.holdsContent(pasteboard) {
                    // Something without text landed before the copy did,
                    // such as a screenshot: it is what the clipboard holds
                    // now, and what goes back once the text has been read.
                    saved = PasteboardSnapshot(pasteboard)
                    base = saved?.changeCount ?? count
                }
            }
            usleep(30_000)
        }
        // Cmd+C copied no text. Whatever changed the clipboard, if anything
        // did, stays: writing the old contents back would be one more change
        // for a history app, and could bury a screenshot that just landed.
        throw DesktopError.noCopy
    }

    /// holdsContent reports whether the pasteboard holds an item with a type
    /// of its own, rather than being empty halfway through a write.
    private static func holdsContent(_ pasteboard: NSPasteboard) -> Bool {
        for item in pasteboard.pasteboardItems ?? [] where !item.types.isEmpty {
            return true
        }
        return false
    }

    func typeText(pid: Int, text: String) throws {
        guard !text.isEmpty else { return }
        var units = Array(text.utf16)
        var index = 0
        while index < units.count {
            var end = min(index + 20, units.count)
            // Never split a surrogate pair across two events.
            if end < units.count, units[end - 1] >= 0xD800, units[end - 1] <= 0xDBFF {
                end -= 1
            }
            var chunk = Array(units[index..<end])
            let source = CGEventSource(stateID: .combinedSessionState)
            guard let down = CGEvent(keyboardEventSource: source, virtualKey: 0, keyDown: true),
                  let up = CGEvent(keyboardEventSource: source, virtualKey: 0, keyDown: false)
            else {
                throw AXFailure(message: "cannot create a keyboard event")
            }
            down.keyboardSetUnicodeString(stringLength: chunk.count, unicodeString: &chunk)
            down.post(tap: .cghidEventTap)
            up.post(tap: .cghidEventTap)
            index = end
            usleep(4_000)
        }
    }

    /// pasteText puts text on the clipboard, presses Cmd+V and, once the app
    /// has had time to read it, puts back what the clipboard held. The text
    /// and what goes back both carry the transient mark, so a clipboard
    /// history app that follows the convention records neither.
    func pasteText(pid: Int, text: String) throws {
        let pasteboard = NSPasteboard.general
        let saved = PasteboardSnapshot(pasteboard)
        pasteboard.clearContents()
        let item = NSPasteboardItem()
        item.setString(text, forType: .string)
        item.setData(Data(), forType: .transient)
        pasteboard.writeObjects([item])
        let ours = pasteboard.changeCount
        usleep(20_000)
        postKey(9, flags: .maskCommand) // V, kVK_ANSI_V
        // The app reads the clipboard when it handles Cmd+V, a moment after
        // it is sent.
        usleep(600_000)
        if let saved, pasteboard.changeCount == ours {
            saved.restore(to: pasteboard)
        }
    }

    func selectAll(pid: Int) throws {
        postKey(0, flags: .maskCommand) // A, kVK_ANSI_A
    }

    private func postKey(_ code: CGKeyCode, flags: CGEventFlags) {
        let source = CGEventSource(stateID: .combinedSessionState)
        if let down = CGEvent(keyboardEventSource: source, virtualKey: code, keyDown: true) {
            down.flags = flags
            down.post(tap: .cghidEventTap)
        }
        if let up = CGEvent(keyboardEventSource: source, virtualKey: code, keyDown: false) {
            up.flags = flags
            up.post(tap: .cghidEventTap)
        }
    }

    func documentURL(pid: Int) -> String {
        guard pid > 0 else { return "" }
        let appEl = AXUIElementCreateApplication(pid_t(pid))
        AXUIElementSetMessagingTimeout(appEl, 3.0)
        // The window, then the focused element, may each carry the document.
        var window: CFTypeRef?
        if AXUIElementCopyAttributeValue(appEl, kAXFocusedWindowAttribute as CFString, &window) == .success,
           let window {
            if let url = AXTarget.string(window as! AXUIElement, "AXDocument"), !url.isEmpty {
                return url
            }
        }
        if let element = Self.focusedElement(of: appEl) {
            if let url = AXTarget.string(element, "AXDocument"), !url.isEmpty {
                return url
            }
            if let url = AXTarget.string(element, "AXURL") {
                return url
            }
        }
        return ""
    }

    func mouseDown() -> Bool {
        CGEventSource.buttonState(.combinedSessionState, button: .left)
    }

    func modifiersDown() -> Bool {
        let flags = CGEventSource.flagsState(.combinedSessionState)
        return flags.contains(.maskControl) || flags.contains(.maskAlternate)
            || flags.contains(.maskShift) || flags.contains(.maskCommand)
    }

    /// screenshotActive reports whether a window of the system's screenshot
    /// tool shows: the crosshair of Cmd+Shift+4, the toolbar of Cmd+Shift+5,
    /// or the thumbnail of a screenshot just taken. A drag then draws a
    /// region rather than selecting text.
    func screenshotActive() -> Bool {
        guard let windows = CGWindowListCopyWindowInfo(
            [.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]]
        else { return false }
        for info in windows {
            guard let pid = info[kCGWindowOwnerPID as String] as? Int else { continue }
            // A window too small to see is no overlay.
            if let bounds = info[kCGWindowBounds as String] as? [String: Any],
               let rect = CGRect(dictionaryRepresentation: bounds as CFDictionary),
               rect.width < 40 || rect.height < 40 {
                continue
            }
            if let alpha = info[kCGWindowAlpha as String] as? Double, alpha <= 0 {
                continue
            }
            let owner = info[kCGWindowOwnerName as String] as? String ?? ""
            if owner == "screencapture" || owner == "screencaptureui" {
                return true
            }
            if NSRunningApplication(processIdentifier: pid_t(pid))?.bundleIdentifier
                == "com.apple.screencaptureui" {
                return true
            }
        }
        return false
    }

    // MARK: The screen

    func screenCapture(path: String) throws {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/usr/sbin/screencapture")
        process.arguments = ["-i", "-x", "-s", path]
        try process.run()
        process.waitUntilExit()
        let size = (try? FileManager.default.attributesOfItem(atPath: path)[.size] as? Int) ?? 0
        if process.terminationStatus != 0 || (size ?? 0) == 0 {
            try? FileManager.default.removeItem(atPath: path)
            throw DesktopError.captureCanceled
        }
    }

    func ocrImage(path: String) throws -> String {
        let url = URL(fileURLWithPath: path)
        guard let image = NSImage(contentsOf: url),
              let cgImage = image.cgImage(forProposedRect: nil, context: nil, hints: nil)
        else {
            throw AXFailure(message: "cannot read the image at \(path)")
        }

        let request = VNRecognizeTextRequest()
        request.recognitionLevel = .accurate
        request.usesLanguageCorrection = true
        request.recognitionLanguages = ["en"]

        var lines: [(top: CGFloat, left: CGFloat, text: String)] = []
        let handler = VNImageRequestHandler(cgImage: cgImage, options: [:])
        try handler.perform([request])
        for observation in request.results ?? [] {
            guard let candidate = observation.topCandidates(1).first else { continue }
            let box = observation.boundingBox
            lines.append((top: box.origin.y + box.size.height, left: box.origin.x, text: candidate.string))
        }
        // Vision's origin is at the bottom left: the top line has the largest y.
        lines.sort { a, b in
            abs(a.top - b.top) > 0.01 ? a.top > b.top : a.left < b.left
        }
        return joinLines(lines.map(\.text))
    }

    /// joinLines merges the lines of OCR text, undoing the hyphenation of
    /// words broken across lines.
    private func joinLines(_ lines: [String]) -> String {
        var merged: [String] = []
        var carry = ""
        for raw in lines {
            var line = raw.trimmingCharacters(in: .whitespaces)
            if line.isEmpty { continue }
            if !carry.isEmpty {
                if let first = line.first, first.isLowercase {
                    line = carry + line
                } else {
                    line = carry + "-" + line
                }
                carry = ""
            }
            if line.hasSuffix("-"), !line.hasSuffix("--") {
                carry = String(line.dropLast())
            } else {
                merged.append(line)
            }
        }
        if !carry.isEmpty { merged.append(carry) }
        return merged.joined(separator: "\n")
    }
}

// MARK: - Pasteboard

extension NSPasteboard.PasteboardType {
    /// transient is nspasteboard.org's mark of contents put on the clipboard
    /// for a moment, which clipboard history apps leave out of their list.
    static let transient = NSPasteboard.PasteboardType("org.nspasteboard.TransientType")
}

/// PasteboardSnapshot is what the pasteboard held, read out in full: every
/// item with the data of every type it offers, so writing it back gives the
/// clipboard the same contents, images and files included.
struct PasteboardSnapshot {
    /// limit is the most the snapshot reads; a bigger clipboard is not saved,
    /// and so not written back either.
    static let limit = 64 << 20

    let changeCount: Int
    private let items: [[(NSPasteboard.PasteboardType, Data)]]

    init?(_ pasteboard: NSPasteboard) {
        let count = pasteboard.changeCount
        var total = 0
        var items: [[(NSPasteboard.PasteboardType, Data)]] = []
        for item in pasteboard.pasteboardItems ?? [] {
            var reps: [(NSPasteboard.PasteboardType, Data)] = []
            for type in item.types {
                guard let data = item.data(forType: type) else { continue }
                total += data.count
                if total > Self.limit { return nil }
                reps.append((type, data))
            }
            if !reps.isEmpty { items.append(reps) }
        }
        // Contents that changed while being read are no snapshot.
        guard pasteboard.changeCount == count else { return nil }
        self.changeCount = count
        self.items = items
    }

    /// restore writes the saved contents back, marked transient.
    func restore(to pasteboard: NSPasteboard) {
        pasteboard.clearContents()
        guard !items.isEmpty else { return }
        let objects = items.map { reps -> NSPasteboardItem in
            let item = NSPasteboardItem()
            for (type, data) in reps {
                item.setData(data, forType: type)
            }
            if !reps.contains(where: { $0.0 == .transient }) {
                item.setData(Data(), forType: .transient)
            }
            return item
        }
        pasteboard.writeObjects(objects)
    }
}

// MARK: - Target

final class AXTarget: Target {
    private let element: AXUIElement

    init(element: AXUIElement) {
        self.element = element
    }

    func role() -> String {
        (Self.string(self.element, kAXRoleAttribute as String)) ?? ""
    }

    func text() throws -> Text {
        let role = role()
        let toolbar = inToolbar()
        if let selected = Self.string(element, kAXSelectedTextAttribute as String),
           !selected.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return Text(value: selected, wholeValue: false, role: role, inToolbar: toolbar)
        }
        if let value = Self.string(element, "AXValue"),
           !value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return Text(value: value, wholeValue: true, role: role, inToolbar: toolbar)
        }
        throw DesktopError.noTarget
    }

    /// inToolbar reports whether the element sits inside a toolbar, as a
    /// browser's address bar does: a selection there is the app's own chrome,
    /// not the page the user is reading.
    private func inToolbar() -> Bool {
        var current: AXUIElement? = element
        // A handful of levels is enough: toolbars sit near the window's top.
        for _ in 0..<8 {
            guard let e = current else { return false }
            if Self.string(e, kAXRoleAttribute as String) == "AXToolbar" {
                return true
            }
            var parent: CFTypeRef?
            guard AXUIElementCopyAttributeValue(e, kAXParentAttribute as CFString, &parent) == .success,
                  let p = parent else { return false }
            current = (p as! AXUIElement)
        }
        return false
    }

    func replace(text: String, wholeValue: Bool) throws {
        let attribute = wholeValue ? "AXValue" : (kAXSelectedTextAttribute as String)
        let error = AXUIElementSetAttributeValue(element, attribute as CFString, text as CFTypeRef)
        if error != .success {
            throw AXFailure(message: "AXUIElementSetAttributeValue(\(attribute)) failed: \(error.rawValue)")
        }
    }

    func selectAll() throws {
        let source = CGEventSource(stateID: .combinedSessionState)
        if let down = CGEvent(keyboardEventSource: source, virtualKey: 0, keyDown: true) {
            down.flags = .maskCommand
            down.post(tap: .cghidEventTap)
        }
        if let up = CGEvent(keyboardEventSource: source, virtualKey: 0, keyDown: false) {
            up.flags = .maskCommand
            up.post(tap: .cghidEventTap)
        }
    }

    /// string reads an attribute that holds text, whatever Core Foundation
    /// type it comes as.
    static func string(_ element: AXUIElement, _ name: String) -> String? {
        var value: CFTypeRef?
        guard AXUIElementCopyAttributeValue(element, name as CFString, &value) == .success,
              let value else { return nil }
        if let text = value as? String { return text }
        if let attributed = value as? NSAttributedString { return attributed.string }
        return nil
    }
}
