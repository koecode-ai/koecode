//! The voice's phrases that this crate says, from the common catalog (`assets/texts`, area `spoken`, README «The
//! voice: `spoken`»): `build.rs` runs its generator into `OUT_DIR` on every build, so nothing here is written by hand
//! and a broken catalog fails the build. Only the test phrase, which the feasibility check speaks with each voice.

include!(concat!(env!("OUT_DIR"), "/spoken_test_phrase.rs"));

/// The voice's language of a locale, as the catalog names it: «es» for «es_ES», «es-ES» or «ES».
pub fn language(locale: &str) -> String {
    locale.split(['-', '_']).next().unwrap_or("").to_lowercase()
}

/// The phrase that tries a voice, in `locale`'s language: the catalog's `spoken_test_phrase`, already complete by its
/// rule for a missing phrase; a code that is not a language of the voice says the fallback.
pub fn test_phrase(locale: &str) -> &'static str {
    let language = language(locale);
    TEST_PHRASES
        .iter()
        .find(|(code, _)| *code == language)
        .map_or(TEST_PHRASE_FALLBACK, |(_, phrase)| phrase)
}
