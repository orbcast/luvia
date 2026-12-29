import Foundation

/// Runtime localization lookup honoring the in-app language picker immediately.
/// Falls back to `zh-Hans`, then `en`, then the raw key.
enum L10n {
    static func string(_ key: String, language: AppLanguage) -> String {
        if let bundle = localizedBundle(for: language.rawValue) {
            let value = bundle.localizedString(forKey: key, value: nil, table: nil)
            if value != key { return value }
        }
        if language != .zhHans, let fallback = localizedBundle(for: AppLanguage.zhHans.rawValue) {
            let value = fallback.localizedString(forKey: key, value: nil, table: nil)
            if value != key { return value }
        }
        if language != .en, let english = localizedBundle(for: AppLanguage.en.rawValue) {
            let value = english.localizedString(forKey: key, value: nil, table: nil)
            if value != key { return value }
        }
        return Bundle.main.localizedString(forKey: key, value: key, table: nil)
    }

    static func format(_ key: String, language: AppLanguage, _ arguments: CVarArg...) -> String {
        let formatString = string(key, language: language)
        return String(format: formatString, locale: language.locale, arguments: arguments)
    }

    private static func localizedBundle(for identifier: String) -> Bundle? {
        guard let path = Bundle.main.path(forResource: identifier, ofType: "lproj") else {
            return nil
        }
        return Bundle(path: path)
    }
}
