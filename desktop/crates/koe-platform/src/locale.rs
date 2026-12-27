//! The language of the app's texts, from the system's locale, and the system the app runs on.

use serde::Serialize;

/// The languages of the texts: English unless the system is in Spanish (as Android's `values`/`values-es`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum Language {
    En,
    Es,
}

/// The language for a locale such as `es-ES`, `es_ES.UTF-8` or `en-US`: `es*` is Spanish, anything else (or none)
/// English.
pub fn language_of(locale: Option<&str>) -> Language {
    match locale {
        Some(locale) if locale.trim().to_ascii_lowercase().starts_with("es") => {
            let rest = &locale.trim()[2..];
            if rest.is_empty() || rest.starts_with(['-', '_', '.', '@']) {
                Language::Es
            } else {
                Language::En
            }
        }
        _ => Language::En,
    }
}

/// The system's locale and the language of the texts for it.
pub fn system_language() -> (Option<String>, Language) {
    let locale = sys_locale::get_locale();
    let language = language_of(locale.as_deref());
    (locale, language)
}

/// The system the app runs on, as `@koe/state`'s `DesktopOs` names it.
pub fn current_os() -> &'static str {
    if cfg!(target_os = "macos") {
        "macos"
    } else if cfg!(windows) {
        "windows"
    } else {
        "linux"
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn spanish_only_for_spanish_locales() {
        for locale in ["es", "es-ES", "es_ES.UTF-8", "ES-mx", "es@euro"] {
            assert_eq!(language_of(Some(locale)), Language::Es, "{locale}");
        }
        for locale in ["en-US", "fr_FR", "C", "POSIX", "est", ""] {
            assert_eq!(language_of(Some(locale)), Language::En, "{locale}");
        }
        assert_eq!(language_of(None), Language::En);
    }

    #[test]
    fn the_os_is_one_the_state_knows() {
        assert!(["linux", "macos", "windows"].contains(&current_os()));
    }
}
