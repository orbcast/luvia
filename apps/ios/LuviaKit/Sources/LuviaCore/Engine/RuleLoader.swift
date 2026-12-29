import Foundation

public struct RuleDiagnostic: Error, Sendable, CustomStringConvertible {
    public let path: String
    public let sourceID: String
    public let message: String

    public init(path: String, sourceID: String = "", message: String) {
        self.path = path
        self.sourceID = sourceID
        self.message = message
    }

    public var description: String {
        let whereText = sourceID.isEmpty ? path : "\(sourceID) (\(path))"
        return "\(whereText): \(message)"
    }
}

public struct RuleSet: Sendable {
    public let directory: URL
    public let options: RuleEngineOptions
    public let sources: [RuleSource]
    public let diagnostics: [RuleDiagnostic]

    private let byID: [String: RuleSource]

    public init(directory: URL, options: RuleEngineOptions, sources: [RuleSource], diagnostics: [RuleDiagnostic]) {
        self.directory = directory
        self.options = options
        self.sources = sources
        self.diagnostics = diagnostics
        var map: [String: RuleSource] = [:]
        for source in sources {
            map[source.id] = source
        }
        self.byID = map
    }

    public func source(id: String) -> RuleSource? {
        byID[id]
    }

    public var defaultSource: RuleSource? {
        sources.first { $0.rule.isDefault }
    }

    public func reload() throws -> RuleSet {
        try RuleLoader.load(directory: directory, options: options)
    }
}

public enum RuleLoader {
    public static let ruleFileName = "rule.json"
    public static let envDirectoryKey = "LUVIA_RULES_DIR"

    /// Discovers one rule per subdirectory. Directories prefixed with `.` or `_`
    /// are ignored silently; malformed rules are isolated into `diagnostics`.
    public static func load(directory: URL, options: RuleEngineOptions = RuleEngineOptions()) throws -> RuleSet {
        let fm = FileManager.default
        var isDir: ObjCBool = false
        guard fm.fileExists(atPath: directory.path, isDirectory: &isDir), isDir.boolValue else {
            throw RuleError.invalid("rules directory \"\(directory.path)\" does not exist or is not a directory")
        }
        let entries = try fm.contentsOfDirectory(
            at: directory,
            includingPropertiesForKeys: [.isDirectoryKey],
            options: []
        )
        let subdirs = entries
            .filter { url in
                let name = url.lastPathComponent
                if name.hasPrefix(".") || name.hasPrefix("_") { return false }
                let values = try? url.resourceValues(forKeys: [.isDirectoryKey])
                return values?.isDirectory == true
            }
            .sorted { $0.lastPathComponent < $1.lastPathComponent }

        var sources: [RuleSource] = []
        var diagnostics: [RuleDiagnostic] = []
        var seenIDs = Set<String>()

        for dirURL in subdirs {
            let dirName = dirURL.lastPathComponent
            let ruleURL = dirURL.appendingPathComponent(ruleFileName)
            guard fm.fileExists(atPath: ruleURL.path) else {
                diagnostics.append(RuleDiagnostic(path: ruleURL.path, message: "missing \(ruleFileName)"))
                continue
            }
            let parsed: SourceRule
            do {
                parsed = try RuleDecoder.decodeFile(at: ruleURL)
            } catch {
                diagnostics.append(RuleDiagnostic(path: ruleURL.path, message: String(describing: error)))
                continue
            }
            guard parsed.id == dirName else {
                diagnostics.append(RuleDiagnostic(
                    path: ruleURL.path,
                    sourceID: parsed.id,
                    message: "id \"\(parsed.id)\" must match its directory name \"\(dirName)\""
                ))
                continue
            }
            guard seenIDs.insert(parsed.id).inserted else {
                diagnostics.append(RuleDiagnostic(
                    path: ruleURL.path,
                    sourceID: parsed.id,
                    message: "duplicate source id \"\(parsed.id)\"; keeping the first directory"
                ))
                continue
            }
            do {
                let source = try RuleSource(rule: parsed, options: options)
                sources.append(source)
            } catch {
                diagnostics.append(RuleDiagnostic(
                    path: ruleURL.path,
                    sourceID: parsed.id,
                    message: String(describing: error)
                ))
            }
        }
        return RuleSet(directory: directory, options: options, sources: sources, diagnostics: diagnostics)
    }

    /// Resolution order: `LUVIA_RULES_DIR` -> `documentsDir` (if populated) ->
    /// `userDataDir` (if populated) -> `bundledDir`.
    public static func defaultDirectory(
        documentsDir: URL? = nil,
        userDataDir: URL? = nil,
        bundledDir: URL? = nil,
        environment: any EnvironmentProvider = ProcessEnvironmentProvider()
    ) -> URL? {
        if let override = environment.value(for: envDirectoryKey)?.trimmingCharacters(in: .whitespacesAndNewlines),
           !override.isEmpty
        {
            return URL(fileURLWithPath: override)
        }
        if let documentsDir, hasRuleSubdirectories(in: documentsDir) {
            return documentsDir
        }
        if let userDataDir, hasRuleSubdirectories(in: userDataDir) {
            return userDataDir
        }
        return bundledDir
    }

    /// Discovers sorted `${env:NAME}` placeholder names referenced by rule files in `directory`.
    public static func environmentVariableNames(in directory: URL) -> [String] {
        let fm = FileManager.default
        guard let entries = try? fm.contentsOfDirectory(
            at: directory,
            includingPropertiesForKeys: [.isDirectoryKey],
            options: []
        ) else {
            return []
        }
        guard let regex = try? NSRegularExpression(pattern: #"\$\{env:([A-Za-z_][A-Za-z0-9_]*)\}"#) else {
            return []
        }
        var names = Set<String>()
        for entry in entries {
            let dirName = entry.lastPathComponent
            if dirName.hasPrefix(".") || dirName.hasPrefix("_") { continue }
            let ruleURL = entry.appendingPathComponent(ruleFileName)
            guard let text = try? String(contentsOf: ruleURL, encoding: .utf8) else { continue }
            let range = NSRange(text.startIndex..<text.endIndex, in: text)
            for match in regex.matches(in: text, range: range) {
                guard let capture = Range(match.range(at: 1), in: text) else { continue }
                names.insert(String(text[capture]))
            }
        }
        return names.sorted()
    }

    private static func hasRuleSubdirectories(in directory: URL) -> Bool {
        let fm = FileManager.default
        guard let entries = try? fm.contentsOfDirectory(
            at: directory,
            includingPropertiesForKeys: [.isDirectoryKey],
            options: []
        ) else {
            return false
        }
        return entries.contains { url in
            let name = url.lastPathComponent
            if name.hasPrefix(".") || name.hasPrefix("_") { return false }
            let values = try? url.resourceValues(forKeys: [.isDirectoryKey])
            return values?.isDirectory == true
        }
    }
}
