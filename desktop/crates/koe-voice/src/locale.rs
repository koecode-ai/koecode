//! A language and region (the part of Java's `Locale` the voice uses): the language shared by the recognizer and the
//! TTS, and the language of each voice.

use std::fmt;

/// A BCP-47 language with an optional region: `es`, `es-ES`, `en-US`. The language is lowercase and the region
/// uppercase, so `es_es` and `ES-es` are the same locale.
#[derive(Clone, Debug, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub struct Locale {
    language: String,
    country: String,
}

impl Locale {
    /// `tag` (`es-ES`, `es_ES`, `es`); a script or variant after the region is ignored.
    pub fn for_language_tag(tag: &str) -> Self {
        let mut parts = tag.split(['-', '_']).filter(|p| !p.is_empty());
        let language = parts.next().unwrap_or_default().to_ascii_lowercase();
        let country = parts
            .find(|p| p.len() == 2 || (p.len() == 3 && p.chars().all(|c| c.is_ascii_digit())))
            .unwrap_or_default()
            .to_ascii_uppercase();
        Self { language, country }
    }

    /// The language, lowercase (`es`).
    pub fn language(&self) -> &str {
        &self.language
    }

    /// The region, uppercase (`ES`), or empty.
    pub fn country(&self) -> &str {
        &self.country
    }

    /// `es-ES`, or `es` without region.
    pub fn to_language_tag(&self) -> String {
        if self.country.is_empty() {
            self.language.clone()
        } else {
            format!("{}-{}", self.language, self.country)
        }
    }
}

impl fmt::Display for Locale {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.to_language_tag())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn tags_are_normalized() {
        let es = Locale::for_language_tag("es-ES");
        assert_eq!("es", es.language());
        assert_eq!("ES", es.country());
        assert_eq!(es, Locale::for_language_tag("ES_es"));
        assert_eq!("es-ES", es.to_string());
        assert_eq!("en", Locale::for_language_tag("en").to_language_tag());
        assert_eq!("", Locale::for_language_tag("en").country());
        assert_eq!("419", Locale::for_language_tag("es-419").country());
        assert_eq!("CN", Locale::for_language_tag("zh-Hans-CN").country());
    }
}
