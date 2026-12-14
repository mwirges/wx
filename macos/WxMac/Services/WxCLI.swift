import Foundation

enum WxCLIError: LocalizedError, Equatable {
    case binaryMissing
    case timeout(TimeInterval)
    case failed(status: Int32, stderr: String)
    case decode(String)
    case configFailed(String)

    var errorDescription: String? {
        switch self {
        case .binaryMissing:
            return "wx CLI binary not found. Build the project (`make build` or `make mac-build`) or ensure `wx` is installed on PATH."
        case .timeout(let seconds):
            return "wx timed out after \(Int(max(1, seconds.rounded())))s."
        case .failed(let status, let stderr):
            let trimmed = stderr.trimmingCharacters(in: .whitespacesAndNewlines)
            return trimmed.isEmpty ? "wx exited with status \(status)." : trimmed
        case .decode(let msg):
            return "Failed to decode wx JSON: \(msg)"
        case .configFailed(let msg):
            return msg
        }
    }
}

/// Lock-protected cancellation handle so cancelling a Swift Task terminates its child `Process`.
final class WxProcessToken: @unchecked Sendable {
    private let lock = NSLock()
    private var process: Process?
    private var cancelled = false

    func attach(_ proc: Process) throws {
        lock.lock()
        defer { lock.unlock() }
        if cancelled {
            throw CancellationError()
        }
        process = proc
    }

    func detach() {
        lock.lock()
        defer { lock.unlock() }
        process = nil
    }

    func cancel() {
        lock.lock()
        cancelled = true
        let proc = process
        lock.unlock()
        if let proc, proc.isRunning {
            proc.terminate()
        }
    }

    var isCancelled: Bool {
        lock.lock()
        defer { lock.unlock() }
        return cancelled
    }
}

enum WxCLI {
    static func locateBinary() -> String? {
        // 1. Explicit environment override
        if let path = ProcessInfo.processInfo.environment["WX_BINARY"], !path.isEmpty,
           FileManager.default.isExecutableFile(atPath: path) {
            return path
        }

        // 2. Embedded helper in the app bundle (Contents/MacOS/wx-cli)
        if let bundled = Bundle.main.url(forAuxiliaryExecutable: "wx-cli")?.path,
           FileManager.default.isExecutableFile(atPath: bundled) {
            return bundled
        }
        if let bundledAux = Bundle.main.url(forAuxiliaryExecutable: "wx")?.path,
           bundledAux != Bundle.main.executablePath,
           FileManager.default.isExecutableFile(atPath: bundledAux) {
            return bundledAux
        }

        // 3. Resources inside app bundle (Contents/Resources/wx-cli or wx)
        if let resURL = Bundle.main.resourceURL {
            let resCli = resURL.appendingPathComponent("wx-cli").path
            if FileManager.default.isExecutableFile(atPath: resCli) { return resCli }
            let resWx = resURL.appendingPathComponent("wx").path
            if FileManager.default.isExecutableFile(atPath: resWx) { return resWx }
        }

        // 4. Sibling binary in build directory during local dev
        let siblingBuild = Bundle.main.bundleURL.deletingLastPathComponent().appendingPathComponent("wx").path
        if FileManager.default.isExecutableFile(atPath: siblingBuild) {
            return siblingBuild
        }

        // 5. User PATH entries
        if let pathVar = ProcessInfo.processInfo.environment["PATH"] {
            for dir in pathVar.split(separator: ":") {
                let candidate = URL(fileURLWithPath: String(dir)).appendingPathComponent("wx").path
                if FileManager.default.isExecutableFile(atPath: candidate) {
                    return candidate
                }
            }
        }

        // 6. Common macOS install locations (Homebrew, user ~/bin, Go bin, local bin)
        let home = FileManager.default.homeDirectoryForCurrentUser
        let commonLocations: [String] = [
            home.appendingPathComponent("bin/wx").path,
            home.appendingPathComponent("go/bin/wx").path,
            home.appendingPathComponent(".local/bin/wx").path,
            "/opt/homebrew/bin/wx",
            "/usr/local/bin/wx",
            "/usr/bin/wx",
        ]
        for candidate in commonLocations {
            if FileManager.default.isExecutableFile(atPath: candidate) {
                return candidate
            }
        }

        return nil
    }

    private struct ProcessResult {
        let stdout: Data
        let stderr: String
        let exitCode: Int32
        let timedOut: Bool
    }

    private static func runProcess(
        binary: String,
        args: [String],
        timeoutSeconds: TimeInterval,
        token: WxProcessToken? = nil
    ) throws -> ProcessResult {
        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: binary)
        proc.arguments = args
        let outPipe = Pipe()
        let errPipe = Pipe()
        proc.standardOutput = outPipe
        proc.standardError = errPipe

        try token?.attach(proc)
        defer { token?.detach() }

        let stateLock = NSLock()
        var timedOut = false
        let timer = DispatchSource.makeTimerSource(queue: .global())
        timer.schedule(deadline: .now() + timeoutSeconds)
        timer.setEventHandler {
            stateLock.lock()
            let shouldTerminate = proc.isRunning
            if shouldTerminate {
                timedOut = true
            }
            stateLock.unlock()
            if shouldTerminate {
                proc.terminate()
            }
        }
        timer.resume()

        try proc.run()

        var stdoutData = Data()
        var stderrData = Data()
        let readGroup = DispatchGroup()

        readGroup.enter()
        DispatchQueue.global().async {
            stdoutData = outPipe.fileHandleForReading.readDataToEndOfFile()
            readGroup.leave()
        }

        readGroup.enter()
        DispatchQueue.global().async {
            stderrData = errPipe.fileHandleForReading.readDataToEndOfFile()
            readGroup.leave()
        }

        proc.waitUntilExit()
        readGroup.wait()
        timer.cancel()

        if token?.isCancelled == true {
            throw CancellationError()
        }

        stateLock.lock()
        let didTimeout = timedOut
        stateLock.unlock()

        let stderr = String(data: stderrData, encoding: .utf8) ?? ""
        return ProcessResult(
            stdout: stdoutData,
            stderr: stderr,
            exitCode: proc.terminationStatus,
            timedOut: didTimeout
        )
    }

    private static func runJSON<T: Decodable>(
        args: [String],
        timeoutSeconds: TimeInterval,
        token: WxProcessToken? = nil
    ) throws -> T {
        guard let binary = locateBinary() else { throw WxCLIError.binaryMissing }
        let res = try runProcess(binary: binary, args: args, timeoutSeconds: timeoutSeconds, token: token)
        if res.timedOut { throw WxCLIError.timeout(timeoutSeconds) }

        if res.exitCode != 0 && res.stdout.isEmpty {
            throw WxCLIError.failed(status: res.exitCode, stderr: res.stderr)
        }

        do {
            return try JSONDecoder().decode(T.self, from: res.stdout)
        } catch let e as WxCLIError {
            throw e
        } catch {
            throw WxCLIError.decode(error.localizedDescription)
        }
    }

    static func buildFetchArgs(location: String?, units: String?, hourly: Bool = false) -> [String] {
        var args = ["--json", "--forecast", "--alerts"]
        if hourly {
            args += ["--hourly", "--hours", "24"]
        }
        if let location {
            let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
            if !clean.isEmpty {
                args += ["--location", clean]
            }
        }
        if let units, !units.isEmpty {
            args += ["--units", units]
        }
        return args
    }

    static func buildRadarArgs(
        location: String?,
        product: String? = nil,
        radiusKm: Double? = nil,
        bbox: RadarBBox? = nil,
        raw: Bool = true,
        loop: Bool = true,
        frames: Int = 8
    ) -> [String] {
        var args = ["radar", "--json"]
        if raw {
            args.append("--raw")
        }
        if loop {
            args += ["--loop", "--frames", String(max(2, frames))]
        }
        if let bbox {
            args += ["--bbox", String(format: "%.4f,%.4f,%.4f,%.4f", bbox.minLat, bbox.minLon, bbox.maxLat, bbox.maxLon)]
        }
        if let location {
            let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
            if !clean.isEmpty {
                args += ["--location", clean]
            }
        }
        if let product, !product.isEmpty {
            args += ["--product", product]
        }
        if bbox == nil, let radius = radiusKm, radius > 0 {
            args += ["--radius", String(format: "%.0f", radius)]
        }
        return args
    }

    static func fetch(
        location: String?,
        units: String?,
        timeoutSeconds: TimeInterval = 35,
        hourly: Bool = false,
        token: WxProcessToken? = nil
    ) throws -> WxPayload {
        guard let binary = locateBinary() else { throw WxCLIError.binaryMissing }

        let args = buildFetchArgs(location: location, units: units, hourly: hourly)
        let res = try runProcess(binary: binary, args: args, timeoutSeconds: timeoutSeconds, token: token)
        if res.timedOut { throw WxCLIError.timeout(timeoutSeconds) }

        // Conditions hard-fail → non-zero. Forecast/alerts may still produce partial JSON with warnings on stderr.
        if res.exitCode != 0 && res.stdout.isEmpty {
            throw WxCLIError.failed(status: res.exitCode, stderr: res.stderr)
        }

        do {
            var payload = try JSONDecoder().decode(WxPayload.self, from: res.stdout)
            if payload.conditions == nil && res.exitCode != 0 {
                throw WxCLIError.failed(status: res.exitCode, stderr: res.stderr)
            }
            if payload.warning == nil {
                let warn = res.stderr.trimmingCharacters(in: .whitespacesAndNewlines)
                if !warn.isEmpty { payload.warning = warn }
            }
            return payload
        } catch let e as WxCLIError {
            throw e
        } catch {
            throw WxCLIError.decode(error.localizedDescription)
        }
    }

    static func fetchRadar(
        location: String?,
        product: String? = nil,
        radiusKm: Double? = nil,
        bbox: RadarBBox? = nil,
        raw: Bool = true,
        loop: Bool = true,
        frames: Int = 8,
        timeoutSeconds: TimeInterval = 45,
        token: WxProcessToken? = nil
    ) throws -> RadarPayload {
        let args = buildRadarArgs(
            location: location,
            product: product,
            radiusKm: radiusKm,
            bbox: bbox,
            raw: raw,
            loop: loop,
            frames: frames
        )
        return try runJSON(args: args, timeoutSeconds: timeoutSeconds, token: token)
    }

    static func fetchCPC(
        location: String?,
        timeoutSeconds: TimeInterval = 20,
        token: WxProcessToken? = nil
    ) throws -> CPCPayloadDTO {
        var args = ["outlook", "--json"]
        if let location {
            let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
            if !clean.isEmpty {
                args += ["--location", clean]
            }
        }
        return try runJSON(args: args, timeoutSeconds: timeoutSeconds, token: token)
    }

    static func fetchSPC(
        location: String? = nil,
        timeoutSeconds: TimeInterval = 20,
        token: WxProcessToken? = nil
    ) throws -> SPCPayloadDTO {
        var args = ["spc", "--json"]
        if let loc = location?.trimmingCharacters(in: .whitespacesAndNewlines), !loc.isEmpty {
            args += ["--location", loc]
        }
        return try runJSON(args: args, timeoutSeconds: timeoutSeconds, token: token)
    }

    static func fetchChase(
        timeoutSeconds: TimeInterval = 20,
        token: WxProcessToken? = nil
    ) throws -> ChasePayloadDTO {
        try runJSON(args: ["chase", "--list", "--json"], timeoutSeconds: timeoutSeconds, token: token)
    }

    static func fetchHistory(
        location: String?,
        days: Int = 14,
        units: String? = nil,
        timeoutSeconds: TimeInterval = 25,
        token: WxProcessToken? = nil
    ) throws -> HistoryPayloadDTO {
        var args = ["history", "--json", "--days", String(days)]
        if let location {
            let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
            if !clean.isEmpty {
                args += ["--location", clean]
            }
        }
        if let units, !units.isEmpty {
            args += ["--units", units]
        }
        return try runJSON(args: args, timeoutSeconds: timeoutSeconds, token: token)
    }

    static func fetchNowcast(
        location: String?,
        units: String? = nil,
        timeoutSeconds: TimeInterval = 20,
        token: WxProcessToken? = nil
    ) throws -> NowcastPayloadDTO {
        var args = ["nowcast", "--json"]
        if let location {
            let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
            if !clean.isEmpty {
                args += ["--location", clean]
            }
        }
        if let units, !units.isEmpty {
            args += ["--units", units]
        }
        return try runJSON(args: args, timeoutSeconds: timeoutSeconds, token: token)
    }

    static func fetchClimate(
        location: String?,
        date: String? = nil,
        units: String? = nil,
        timeoutSeconds: TimeInterval = 25,
        token: WxProcessToken? = nil
    ) throws -> ClimatePayloadDTO {
        var args = ["climate", "--json"]
        if let location {
            let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
            if !clean.isEmpty {
                args += ["--location", clean]
            }
        }
        if let date {
            let cleanDate = date.trimmingCharacters(in: .whitespacesAndNewlines)
            if !cleanDate.isEmpty {
                args += ["--date", cleanDate]
            }
        }
        if let units, !units.isEmpty {
            args += ["--units", units]
        }
        return try runJSON(args: args, timeoutSeconds: timeoutSeconds, token: token)
    }

    static func fetchSounding(
        location: String?,
        station: String? = nil,
        units: String? = nil,
        timeoutSeconds: TimeInterval = 25,
        token: WxProcessToken? = nil
    ) throws -> SoundingPayloadDTO {
        var args = ["sounding", "--json"]
        if let location {
            let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
            if !clean.isEmpty {
                args += ["--location", clean]
            }
        }
        if let station {
            let cleanStation = station.trimmingCharacters(in: .whitespacesAndNewlines)
            if !cleanStation.isEmpty {
                args += ["--station", cleanStation]
            }
        }
        if let units, !units.isEmpty {
            args += ["--units", units]
        }
        return try runJSON(args: args, timeoutSeconds: timeoutSeconds, token: token)
    }

    static func fetchTropics(
        location: String? = nil,
        storm: String? = nil,
        units: String? = nil,
        timeoutSeconds: TimeInterval = 25,
        token: WxProcessToken? = nil
    ) throws -> TropicsPayloadDTO {
        var args = ["tropics", "--json"]
        if let location {
            let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
            if !clean.isEmpty {
                args += ["--location", clean]
            }
        }
        if let storm {
            let cleanStorm = storm.trimmingCharacters(in: .whitespacesAndNewlines)
            if !cleanStorm.isEmpty {
                args += ["--storm", cleanStorm]
            }
        }
        if let units, !units.isEmpty {
            args += ["--units", units]
        }
        return try runJSON(args: args, timeoutSeconds: timeoutSeconds, token: token)
    }

    static func fetchBriefing(
        location: String? = nil,
        timeoutSeconds: TimeInterval = 25,
        token: WxProcessToken? = nil
    ) throws -> BriefingPayloadDTO {
        var args = ["briefing", "--json"]
        if let location {
            let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
            if !clean.isEmpty {
                args += ["--location", clean]
            }
        }
        return try runJSON(args: args, timeoutSeconds: timeoutSeconds, token: token)
    }

    static func fetchWindow(
        location: String? = nil,
        activity: String? = nil,
        units: String? = nil,
        timeoutSeconds: TimeInterval = 25,
        token: WxProcessToken? = nil
    ) throws -> WindowReportDTO {
        var args = ["window", "--json"]
        if let location {
            let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
            if !clean.isEmpty {
                args += ["--location", clean]
            }
        }
        if let activity, !activity.isEmpty {
            args += ["--activity", activity]
        }
        if let units, !units.isEmpty {
            args += ["--units", units]
        }
        return try runJSON(args: args, timeoutSeconds: timeoutSeconds, token: token)
    }
}



