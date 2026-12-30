import Foundation
import LuviaCore

public enum DanmakuArea: Int, CaseIterable, Codable, Sendable, Identifiable {
    case full = 0
    case top = 1
    case middle = 2
    case bottom = 3

    public var id: Int { rawValue }

    /// Normalized vertical range `(startY, endY)` within the video surface.
    public var verticalBand: (start: Double, end: Double) {
        switch self {
        case .full: return (0.04, 0.92)
        case .top: return (0.04, 0.45)
        case .middle: return (0.28, 0.72)
        case .bottom: return (0.52, 0.92)
        }
    }
}

public enum PanelViewMode: Int, CaseIterable, Codable, Sendable, Identifiable {
    case auto = 0
    case filter = 1
    case grid = 2
    case grouped = 3
    case list = 4

    public var id: Int { rawValue }
}

public enum PanelSortOrder: Int, CaseIterable, Codable, Sendable, Identifiable {
    case byDate = 0
    case byKind = 1

    public var id: Int { rawValue }
}

public struct PanelChoice: Codable, Sendable, Hashable {
    public var view: PanelViewMode
    public var sort: PanelSortOrder

    public init(view: PanelViewMode = .auto, sort: PanelSortOrder = .byDate) {
        self.view = view
        self.sort = sort
    }

    public func clamped() -> PanelChoice {
        PanelChoice(view: view, sort: sort)
    }

    private enum CodingKeys: String, CodingKey {
        case view
        case sort
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        let rawView = (try? container.decode(Int.self, forKey: .view)) ?? 0
        let rawSort = (try? container.decode(Int.self, forKey: .sort)) ?? 0
        self.view = PanelViewMode(rawValue: rawView) ?? .auto
        self.sort = PanelSortOrder(rawValue: rawSort) ?? .byDate
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        if view != .auto {
            try container.encode(view.rawValue, forKey: .view)
        }
        if sort != .byDate {
            try container.encode(sort.rawValue, forKey: .sort)
        }
    }
}

public struct DanmakuSettings: Sendable, Hashable {
    public static let slowestSpeed: Double = 14.0
    public static let fastestSpeed: Double = 4.0
    public static let slowestCrossing: Double = 22.0
    public static let fastestCrossing: Double = 6.0

    public var area: DanmakuArea
    public var opacity: Double
    public var size: Double
    public var bold: Bool
    public var speed: Double
    public var lanes: Int
    public var scroll: Bool
    public var top: Bool
    public var bottom: Bool

    public init(
        area: DanmakuArea = .full,
        opacity: Double = 0.9,
        size: Double = 18,
        bold: Bool = false,
        speed: Double = 8,
        lanes: Int = 8,
        scroll: Bool = true,
        top: Bool = true,
        bottom: Bool = true
    ) {
        self.area = area
        self.opacity = opacity
        self.size = size
        self.bold = bold
        self.speed = speed
        self.lanes = lanes
        self.scroll = scroll
        self.top = top
        self.bottom = bottom
    }

    public func clamped() -> DanmakuSettings {
        var out = self
        if out.opacity <= 0 || out.opacity > 1 { out.opacity = 0.9 }
        if out.size < 12 || out.size > 30 { out.size = 18 }
        if out.speed < Self.fastestSpeed || out.speed > Self.slowestSpeed { out.speed = 8 }
        if out.lanes < 1 || out.lanes > 14 { out.lanes = 8 }
        return out
    }

    public var speedShare: Double {
        let clampedSpeed = min(max(speed, Self.fastestSpeed), Self.slowestSpeed)
        return (Self.slowestSpeed - clampedSpeed) / (Self.slowestSpeed - Self.fastestSpeed)
    }

    public var crossingSeconds: TimeInterval {
        Self.slowestCrossing - (Self.slowestCrossing - Self.fastestCrossing) * speedShare
    }

    public static func speed(at share: Double) -> Double {
        let clamped = min(max(share, 0), 1)
        return slowestSpeed - clamped * (slowestSpeed - fastestSpeed)
    }
}

public struct PlayerPrefs: Codable, Sendable, Hashable {
    public static let defaultVolume: Double = 0.7

    public var volume: Double
    public var muted: Bool
    public var danmakuEnabled: Bool
    public var sharpen: Bool

    public init(
        volume: Double = defaultVolume,
        muted: Bool = false,
        danmakuEnabled: Bool = true,
        sharpen: Bool = false
    ) {
        self.volume = min(max(volume, 0), 1)
        self.muted = muted
        self.danmakuEnabled = danmakuEnabled
        self.sharpen = sharpen
    }
}

public struct PlayerStateSnapshot: Sendable, Hashable {
    public var danmaku: DanmakuSettings
    public var prefs: PlayerPrefs
    public var panels: [String: PanelChoice]

    public init(
        danmaku: DanmakuSettings = DanmakuSettings(),
        prefs: PlayerPrefs = PlayerPrefs(),
        panels: [String: PanelChoice] = [:]
    ) {
        self.danmaku = danmaku.clamped()
        self.prefs = prefs
        self.panels = panels
    }
}

/// Persists player settings, danmaku preferences, and per-title episode panel choices
/// using the same `player.json` field layout as desktop `internal/player/panelsettings.go`.
public actor PlayerSettingsStore {
    private struct DiskFormat: Codable {
        var Area: Int?
        var Opacity: Double?
        var Size: Double?
        var Bold: Bool?
        var Speed: Double?
        var Lanes: Int?
        var Scroll: Bool?
        var Top: Bool?
        var Bottom: Bool?
        var panels: [String: PanelChoice]?
        var prefs: DiskPrefs?
    }

    private struct DiskPrefs: Codable {
        var volume: Double?
        var muted: Bool?
        var danmakuEnabled: Bool?
        var sharpen: Bool?
    }

    private let fileURL: URL?
    private var state: PlayerStateSnapshot

    public init(fileURL: URL? = nil) {
        self.fileURL = fileURL
        self.state = Self.load(from: fileURL)
    }

    public func current() -> PlayerStateSnapshot {
        state
    }

    public func panelChoice(for ref: MediaRef) -> PanelChoice {
        state.panels[ref.description]?.clamped() ?? PanelChoice()
    }

    public func updateDanmaku(_ settings: DanmakuSettings) {
        state.danmaku = settings.clamped()
        save()
    }

    public func updatePrefs(_ prefs: PlayerPrefs) {
        state.prefs = PlayerPrefs(
            volume: prefs.volume,
            muted: prefs.muted,
            danmakuEnabled: prefs.danmakuEnabled,
            sharpen: prefs.sharpen
        )
        save()
    }

    public func setPanelChoice(_ choice: PanelChoice, for ref: MediaRef) {
        guard !ref.isEmpty else { return }
        let clamped = choice.clamped()
        if clamped.view == .auto && clamped.sort == .byDate {
            state.panels.removeValue(forKey: ref.description)
        } else {
            state.panels[ref.description] = clamped
        }
        save()
    }

    private func save() {
        guard let fileURL else { return }
        let d = state.danmaku.clamped()
        let p = state.prefs
        let disk = DiskFormat(
            Area: d.area.rawValue,
            Opacity: d.opacity,
            Size: d.size,
            Bold: d.bold,
            Speed: d.speed,
            Lanes: d.lanes,
            Scroll: d.scroll,
            Top: d.top,
            Bottom: d.bottom,
            panels: state.panels.isEmpty ? nil : state.panels,
            prefs: DiskPrefs(
                volume: p.volume,
                muted: p.muted,
                danmakuEnabled: p.danmakuEnabled,
                sharpen: p.sharpen
            )
        )
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        guard var data = try? encoder.encode(disk) else { return }
        data.append(UInt8(ascii: "\n"))
        let fm = FileManager.default
        let dir = fileURL.deletingLastPathComponent()
        try? fm.createDirectory(at: dir, withIntermediateDirectories: true)
        let temp = dir.appendingPathComponent(".\(fileURL.lastPathComponent)-\(UUID().uuidString).tmp")
        do {
            try data.write(to: temp, options: [])
            if fm.fileExists(atPath: fileURL.path) {
                _ = try fm.replaceItemAt(fileURL, withItemAt: temp)
            } else {
                try fm.moveItem(at: temp, to: fileURL)
            }
        } catch {
            try? fm.removeItem(at: temp)
        }
    }

    private static func load(from fileURL: URL?) -> PlayerStateSnapshot {
        guard let fileURL,
              let data = try? Data(contentsOf: fileURL),
              let disk = try? JSONDecoder().decode(DiskFormat.self, from: data)
        else {
            return PlayerStateSnapshot()
        }
        let defaults = DanmakuSettings()
        let danmaku = DanmakuSettings(
            area: DanmakuArea(rawValue: disk.Area ?? defaults.area.rawValue) ?? defaults.area,
            opacity: disk.Opacity ?? defaults.opacity,
            size: disk.Size ?? defaults.size,
            bold: disk.Bold ?? defaults.bold,
            speed: disk.Speed ?? defaults.speed,
            lanes: disk.Lanes ?? defaults.lanes,
            scroll: disk.Scroll ?? defaults.scroll,
            top: disk.Top ?? defaults.top,
            bottom: disk.Bottom ?? defaults.bottom
        ).clamped()

        let prefs = PlayerPrefs(
            volume: disk.prefs?.volume ?? PlayerPrefs.defaultVolume,
            muted: disk.prefs?.muted ?? false,
            danmakuEnabled: disk.prefs?.danmakuEnabled ?? true,
            sharpen: disk.prefs?.sharpen ?? false
        )
        return PlayerStateSnapshot(
            danmaku: danmaku,
            prefs: prefs,
            panels: disk.panels ?? [:]
        )
    }
}
