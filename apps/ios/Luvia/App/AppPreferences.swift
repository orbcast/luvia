import Foundation
import SwiftUI

enum AppearanceMode: String, CaseIterable, Identifiable, Sendable {
    case system
    case light
    case dark

    var id: String { rawValue }

    var colorScheme: ColorScheme? {
        switch self {
        case .system: return nil
        case .light: return .light
        case .dark: return .dark
        }
    }
}

enum AppLanguage: String, CaseIterable, Identifiable, Sendable {
    case zhHans = "zh-Hans"
    case en = "en"

    var id: String { rawValue }

    var locale: Locale {
        Locale(identifier: rawValue)
    }

    /// Native self-name shown directly in the picker per repo convention.
    var nativeName: String {
        switch self {
        case .zhHans: return "简体中文"
        case .en: return "English"
        }
    }
}

@MainActor
@Observable
final class AppPreferences {
    private static let appearanceKey = "luvia.preferences.appearance"
    private static let languageKey = "luvia.preferences.language"
    private static let sourceIDKey = "luvia.preferences.sourceID"

    private let defaults: UserDefaults

    var appearance: AppearanceMode {
        didSet { defaults.set(appearance.rawValue, forKey: Self.appearanceKey) }
    }

    var language: AppLanguage {
        didSet { defaults.set(language.rawValue, forKey: Self.languageKey) }
    }

    var selectedSourceID: String {
        didSet { defaults.set(selectedSourceID, forKey: Self.sourceIDKey) }
    }

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        let savedAppearance = defaults.string(forKey: Self.appearanceKey) ?? ""
        self.appearance = AppearanceMode(rawValue: savedAppearance) ?? .system

        let savedLanguage = defaults.string(forKey: Self.languageKey) ?? ""
        // Default fallback is zh-Hans per apps/ios/AGENTS.md.
        self.language = AppLanguage(rawValue: savedLanguage) ?? .zhHans

        self.selectedSourceID = defaults.string(forKey: Self.sourceIDKey) ?? ""
    }
}
