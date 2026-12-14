import AppKit
import Foundation
import Darwin

/// Supervises one embedded `wx-cli mcp serve` child.
///
/// This is not `WxCLI.runProcess`. The child is long-lived. The app keeps
/// the stdin pipe open and passes `--parent-pid` plus `--exit-on-stdin-close`,
/// so the child exits if the app is killed without `applicationWillTerminate`.
///
/// Stop signals only the pid this supervisor spawned, or a pidfile child
/// whose parent pid is already dead, and only after `verify` matches
/// wx/wx-cli plus `mcp serve`. pid 0, pid -1, and any other pid are not
/// signaled. spawn throws when `processIdentifier` is <= 1 and does not
/// signal that pid. There is no process-group kill.
@MainActor
final class MCPServerSupervisor: ObservableObject {
    static let shared = MCPServerSupervisor()

    enum Phase: String {
        case stopped
        case running
        case restarting
        case error
    }

    private enum Existing {
        case none
        case adopt(pid: Int32, exe: String)
        case recycle(pid: Int32, exe: String)
        case refuse(String)
    }

    private struct PIDFile: Decodable {
        var pid: Int
        var exe: String
        var argv0: String?
        var args: [String]
    }

    @Published private(set) var phase: Phase = .stopped
    @Published private(set) var statusDetail: String = "Stopped"
    @Published private(set) var port: Int = 9742

    private var process: Process?
    private var stdinPipe: Pipe?
    private var stdoutPipe: Pipe?
    private var stderrPipe: Pipe?
    private var spawnedPID: Int32 = 0
    private var serveBinary: String = ""
    private var wantsRun = false
    private var stopIntentional = false
    private var restartAttempt = 0
    private var childStartedAt: Date?
    private var restartTask: Task<Void, Never>?
    private var lifecycleTask: Task<Void, Never>?
    private var generation = 0
    private var stderrTail = ""
    private var redactionSecret = ""

    /// Matches mcp.RestartDelay: attempts 1...5 wait 0.5, 1, 2, 4, 8 seconds.
    static let maxRestarts = 5
    private let stableUptime: TimeInterval = 30

    private init() {}

    /// XCUI launches with WX_UI_TEST=1. Those runs must not bind the MCP port.
    private static var isUITest: Bool {
        ProcessInfo.processInfo.environment["WX_UI_TEST"] == "1"
    }

    func startIfEnabled() {
        if Self.isUITest {
            phase = .stopped
            statusDetail = "Stopped"
            return
        }
        refreshPort()
        if WxConfig.load().mcp?.enabled == true {
            wantsRun = true
            stopIntentional = false
            beginStart(resetBudget: true)
        } else {
            wantsRun = false
            phase = .stopped
            statusDetail = "Stopped"
        }
    }

    func setEnabled(_ on: Bool) {
        if Self.isUITest {
            // The Settings UI test flips the toggle and reads config JSON.
            // Do not spawn wx mcp serve; that binds 127.0.0.1:9742.
            wantsRun = false
            phase = .stopped
            statusDetail = "Stopped"
            return
        }
        if !on {
            wantsRun = false
            generation &+= 1
            let gen = generation
            let owned = detachOwnedChild()
            phase = .stopped
            statusDetail = "Stopped"
            stopIntentional = false
            lifecycleTask?.cancel()
            lifecycleTask = Task.detached(priority: .utility) {
                await Self.stopChildAsync(pid: owned.pid, exe: owned.exe, proc: owned.proc)
                _ = gen
            }
            return
        }
        wantsRun = true
        stopIntentional = false
        beginStart(resetBudget: true)
    }

    /// Toggle stayed on. The child must reload require_token from config.
    func restartForConfigChange() {
        if Self.isUITest {
            return
        }
        guard wantsRun else { return }
        generation &+= 1
        let gen = generation
        let owned = detachOwnedChild()
        stopIntentional = false
        lifecycleTask?.cancel()
        lifecycleTask = Task { @MainActor [weak self] in
            await Task.detached(priority: .utility) {
                await Self.stopChildAsync(pid: owned.pid, exe: owned.exe, proc: owned.proc)
            }.value
            guard let self, self.generation == gen, self.wantsRun else { return }
            self.beginStart(resetBudget: true)
        }
    }

    func stopForQuit() {
        wantsRun = false
        lifecycleTask?.cancel()
        lifecycleTask = nil
        stopOwnedChildSync()
        phase = .stopped
        statusDetail = "Stopped"
    }

    static func restartDelay(attempt: Int) -> TimeInterval? {
        guard (1...maxRestarts).contains(attempt) else { return nil }
        return min(0.5 * pow(2.0, Double(attempt - 1)), 8)
    }

    private func beginStart(resetBudget: Bool) {
        if resetBudget {
            restartAttempt = 0
        }
        refreshPort()
        refreshSecret()
        if process?.isRunning == true {
            phase = .running
            statusDetail = "Running on 127.0.0.1:\(port)"
            return
        }
        generation &+= 1
        let gen = generation
        let pidURL = WxConfig.configURL.deletingLastPathComponent().appendingPathComponent("mcp.pid")
        let me = ProcessInfo.processInfo.processIdentifier
        lifecycleTask?.cancel()
        lifecycleTask = Task { @MainActor [weak self] in
            let existing = await Task.detached(priority: .utility) {
                await Self.inspectAndPrepareExisting(pidURL: pidURL, me: me)
            }.value
            guard let self, self.generation == gen, self.wantsRun, !self.stopIntentional else { return }

            switch existing {
            case .refuse(let message):
                self.phase = .error
                self.statusDetail = message
                return
            case .adopt(let pid, let exe):
                self.spawnedPID = pid
                self.serveBinary = exe
                self.phase = .running
                self.statusDetail = "Running on 127.0.0.1:\(self.port)"
                return
            case .recycle, .none:
                break
            }

            guard let binary = self.locateServeBinary() else {
                self.phase = .error
                self.statusDetail = "Embedded wx-cli was not found. Rebuild with make mac-build."
                return
            }
            do {
                try self.spawn(binary: binary, generation: gen)
            } catch {
                self.phase = .error
                self.statusDetail = error.localizedDescription
            }
        }
    }

    private func spawn(binary: String, generation gen: Int) throws {
        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: binary)
        let parent = ProcessInfo.processInfo.processIdentifier
        proc.arguments = [
            "mcp", "serve",
            "--config", WxConfig.configURL.path,
            "--parent-pid", String(parent),
            "--exit-on-stdin-close",
        ]
        let stdin = Pipe()
        let stdout = Pipe()
        let stderr = Pipe()
        proc.standardInput = stdin
        proc.standardOutput = stdout
        proc.standardError = stderr
        proc.terminationHandler = { [weak self] exited in
            let code = exited.terminationStatus
            Task { @MainActor in
                self?.handleExit(generation: gen, code: code)
            }
        }
        try proc.run()
        let pid = proc.processIdentifier
        // pid <= 1 throws inside rejectInvalidSpawnPID. That function does not
        // run the terminate closure, and this call passes an empty one.
        try MCPSpawnGuard.rejectInvalidSpawnPID(pid, terminate: {})
        process = proc
        stdinPipe = stdin
        stdoutPipe = stdout
        stderrPipe = stderr
        spawnedPID = pid
        serveBinary = binary
        childStartedAt = Date()
        stderrTail = ""
        drain(stdout)
        drain(stderr)
        phase = .running
        statusDetail = "Running on 127.0.0.1:\(port)"
    }

    private func handleExit(generation gen: Int, code: Int32) {
        guard gen == generation else { return }
        let started = childStartedAt
        process = nil
        spawnedPID = 0
        closeStdin()
        clearDrains()
        guard wantsRun, !stopIntentional else {
            phase = .stopped
            statusDetail = "Stopped"
            return
        }
        let tail = stderrTail
        if isTerminal(tail) {
            phase = .error
            statusDetail = tail.isEmpty ? "wx mcp serve exited \(code) and will not retry." : String(tail.suffix(500))
            return
        }
        if let started, Date().timeIntervalSince(started) >= stableUptime {
            restartAttempt = 0
        }
        restartAttempt += 1
        guard let delay = Self.restartDelay(attempt: restartAttempt) else {
            phase = .error
            statusDetail = "MCP server stopped after \(Self.maxRestarts) restarts. The toggle is still on."
            return
        }
        phase = .restarting
        statusDetail = "Restarting (attempt \(restartAttempt) of \(Self.maxRestarts))"
        restartTask?.cancel()
        restartTask = Task { @MainActor in
            try? await Task.sleep(nanoseconds: UInt64(delay * 1_000_000_000))
            guard !Task.isCancelled, wantsRun, !stopIntentional else { return }
            beginStart(resetBudget: false)
        }
    }

    private func detachOwnedChild() -> (pid: Int32, exe: String, proc: Process?) {
        restartTask?.cancel()
        restartTask = nil
        stopIntentional = true
        let pid = spawnedPID
        let exe = serveBinary
        let proc = process
        spawnedPID = 0
        process = nil
        closeStdin()
        clearDrains()
        return (pid, exe, proc)
    }

    private func stopOwnedChildSync() {
        generation &+= 1
        let owned = detachOwnedChild()
        if owned.pid > 1 {
            _ = Self.signalVerifiedSync(pid: owned.pid, exe: owned.exe)
            Self.waitUntilDeadSync(owned.pid)
        }
        if let proc = owned.proc {
            let deadline = Date().addingTimeInterval(2)
            while proc.isRunning && Date() < deadline {
                Thread.sleep(forTimeInterval: 0.05)
            }
        }
    }

    nonisolated private static func stopChildAsync(pid: Int32, exe: String, proc: Process?) async {
        if pid > 1 {
            _ = await signalVerifiedAsync(pid: pid, exe: exe)
            await waitUntilDeadAsync(pid)
        }
        if let proc {
            let deadline = Date().addingTimeInterval(2)
            while proc.isRunning && Date() < deadline {
                try? await Task.sleep(nanoseconds: 50_000_000)
            }
        }
    }

    nonisolated private static func inspectAndPrepareExisting(pidURL: URL, me: Int32) async -> Existing {
        let state = existingChild(pidURL: pidURL, me: me)
        if case .recycle(let pid, let exe) = state {
            _ = await signalVerifiedAsync(pid: pid, exe: exe)
            await waitUntilDeadAsync(pid)
        }
        return state
    }

    /// Signals one pid after a fresh wx-cli mcp serve check. Returns false
    /// without calling kill when the check fails. Never uses pid <= 1.
    @discardableResult
    nonisolated private static func signalVerifiedSync(pid: Int32, exe: String) -> Bool {
        guard pid > 1 else { return false }
        guard verify(pid: pid, expectedExe: exe) else { return false }
        guard kill(pid, SIGTERM) == 0 else { return false }
        let deadline = Date().addingTimeInterval(2)
        while Date() < deadline {
            if !processAlive(pid) {
                reap(pid)
                return true
            }
            Thread.sleep(forTimeInterval: 0.05)
        }
        guard pid > 1, verify(pid: pid, expectedExe: exe) else { return false }
        _ = kill(pid, SIGKILL)
        waitUntilDeadSync(pid)
        reap(pid)
        return true
    }

    @discardableResult
    nonisolated private static func signalVerifiedAsync(pid: Int32, exe: String) async -> Bool {
        guard pid > 1 else { return false }
        guard verify(pid: pid, expectedExe: exe) else { return false }
        guard kill(pid, SIGTERM) == 0 else { return false }
        let deadline = Date().addingTimeInterval(2)
        while Date() < deadline {
            if !processAlive(pid) {
                reap(pid)
                return true
            }
            try? await Task.sleep(nanoseconds: 50_000_000)
        }
        guard pid > 1, verify(pid: pid, expectedExe: exe) else { return false }
        _ = kill(pid, SIGKILL)
        await waitUntilDeadAsync(pid)
        reap(pid)
        return true
    }

    nonisolated private static func reap(_ pid: Int32) {
        guard pid > 1 else { return }
        var status: Int32 = 0
        _ = waitpid(pid, &status, WNOHANG)
    }

    nonisolated private static func waitUntilDeadSync(_ pid: Int32) {
        guard pid > 1 else { return }
        let deadline = Date().addingTimeInterval(2)
        while Date() < deadline && processAlive(pid) {
            Thread.sleep(forTimeInterval: 0.05)
        }
        reap(pid)
    }

    nonisolated private static func waitUntilDeadAsync(_ pid: Int32) async {
        guard pid > 1 else { return }
        let deadline = Date().addingTimeInterval(2)
        while Date() < deadline && processAlive(pid) {
            try? await Task.sleep(nanoseconds: 50_000_000)
        }
        reap(pid)
    }

    nonisolated private static func verify(pid: Int32, expectedExe: String) -> Bool {
        guard pid > 1, isWXBinary(expectedExe) else { return false }
        guard let observed = procPath(pid), pathsMatch(observed, expectedExe), isWXBinary(observed) else {
            return false
        }
        guard let command = processCommand(pid), commandHasMCPServe(command) else {
            return false
        }
        return true
    }

    nonisolated private static func existingChild(pidURL: URL, me: Int32) -> Existing {
        guard let data = try? Data(contentsOf: pidURL),
              let rec = try? JSONDecoder().decode(PIDFile.self, from: data),
              rec.pid > 1 else {
            return .none
        }
        let pid = Int32(rec.pid)
        let exe = rec.exe
        guard verify(pid: pid, expectedExe: exe) else {
            // Stale pidfile or a foreign holder. Do not signal it.
            // The new child fails closed if that process still owns the port.
            return .none
        }
        if let parent = parentPID(rec.args) {
            if parent == me {
                return .adopt(pid: pid, exe: exe)
            }
            if parent > 1 && processAlive(parent) {
                return .refuse("Another wx MCP server is already running (pid \(pid)). This copy will not take the port.")
            }
            return .recycle(pid: pid, exe: exe)
        }
        return .refuse("wx mcp serve is already running (pid \(pid)). Refusing to start a second listener.")
    }

    nonisolated private static func parentPID(_ args: [String]) -> Int32? {
        guard let index = args.firstIndex(of: "--parent-pid"), index + 1 < args.count else {
            return nil
        }
        guard let value = Int32(args[index + 1]), value > 1 else {
            return nil
        }
        return value
    }

    private func locateServeBinary() -> String? {
        if let bundled = Bundle.main.url(forAuxiliaryExecutable: "wx-cli")?.path,
           FileManager.default.isExecutableFile(atPath: bundled) {
            return bundled
        }
        return WxCLI.locateBinary()
    }

    private func refreshPort() {
        let configured = WxConfig.load().mcp?.port ?? 0
        port = configured == 0 ? 9742 : configured
    }

    private func refreshSecret() {
        redactionSecret = (try? WxConfig.readMCPToken()) ?? ""
    }

    private func closeStdin() {
        if let pipe = stdinPipe {
            try? pipe.fileHandleForWriting.close()
        }
        stdinPipe = nil
    }

    private func clearDrains() {
        stdoutPipe?.fileHandleForReading.readabilityHandler = nil
        stderrPipe?.fileHandleForReading.readabilityHandler = nil
        stdoutPipe = nil
        stderrPipe = nil
    }

    private func drain(_ pipe: Pipe) {
        pipe.fileHandleForReading.readabilityHandler = { [weak self] handle in
            let data = handle.availableData
            if data.isEmpty {
                handle.readabilityHandler = nil
                return
            }
            let text = String(data: data, encoding: .utf8) ?? ""
            Task { @MainActor in
                self?.noteOutput(text)
            }
        }
    }

    private func noteOutput(_ text: String) {
        var safe = text
        if !redactionSecret.isEmpty {
            safe = safe.replacingOccurrences(of: redactionSecret, with: "[redacted]")
        }
        if safe.localizedCaseInsensitiveContains("authorization:") {
            safe = "[redacted]\n"
        }
        stderrTail.append(safe)
        if stderrTail.count > 4000 {
            stderrTail = String(stderrTail.suffix(4000))
        }
    }

    private func isTerminal(_ text: String) -> Bool {
        let lowered = text.lowercased()
        let keys = [
            "already running",
            "in use",
            "refusing",
            "disabled",
            "require_token",
            "not mode 0600",
            "parent pid",
            "not running",
        ]
        return keys.contains { lowered.contains($0) }
    }
}

private func isWXBinary(_ path: String) -> Bool {
    let base = URL(fileURLWithPath: path).lastPathComponent
    return base == "wx" || base == "wx-cli"
}

private func pathsMatch(_ lhs: String, _ rhs: String) -> Bool {
    if lhs == rhs {
        return true
    }
    let left = URL(fileURLWithPath: lhs).resolvingSymlinksInPath().path
    let right = URL(fileURLWithPath: rhs).resolvingSymlinksInPath().path
    return left == right
}

private func procPath(_ pid: Int32) -> String? {
    guard pid > 1 else { return nil }
    var buf = [CChar](repeating: 0, count: Int(MAXPATHLEN))
    let n = proc_pidpath(pid, &buf, UInt32(buf.count))
    guard n > 0 else { return nil }
    return String(cString: buf)
}

private func processCommand(_ pid: Int32) -> String? {
    guard pid > 1 else { return nil }
    let proc = Process()
    proc.executableURL = URL(fileURLWithPath: "/bin/ps")
    proc.arguments = ["-p", String(pid), "-ww", "-o", "command="]
    let out = Pipe()
    proc.standardOutput = out
    proc.standardError = Pipe()
    do {
        try proc.run()
    } catch {
        return nil
    }
    proc.waitUntilExit()
    let text = String(data: out.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8)?
        .trimmingCharacters(in: .whitespacesAndNewlines)
    if text?.isEmpty ?? true {
        return nil
    }
    return text
}

private func commandHasMCPServe(_ command: String) -> Bool {
    let fields = command.split(whereSeparator: { $0 == " " || $0 == "\t" }).map(String.init)
    guard fields.count >= 2 else { return false }
    for index in 0..<(fields.count - 1) where fields[index] == "mcp" && fields[index + 1] == "serve" {
        return true
    }
    return false
}

private func processAlive(_ pid: Int32) -> Bool {
    guard pid > 1 else { return false }
    return kill(pid, 0) == 0
}
