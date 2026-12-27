//! `core:voice` `speech/SpeechText`: the text that goes to the TTS, from what voice is asked to read (Swift's
//! `MarkdownSanitizer.stripTagsForSpeech`, which `SharedTTSService.speak` applies to everything it reads). The agent's
//! words lose their markdown before, in the adapter (`MarkdownText` of `@koe/voice`).

/// `text` with every `<tag>`-like run reduced to its name (`<b>` → `b`, `</div>` → `/div`), as Swift does: a TTS
/// engine may stop at the first bracket, and keeping the name reads naturally. A tag is `<`, an optional `/`, an
/// ASCII letter, and anything but `<` and `>` up to the next `>` (Kotlin's `<(/?[A-Za-z][^<>]*)>`).
pub fn strip_tags(text: &str) -> String {
    let mut out = String::with_capacity(text.len());
    let mut rest = text;
    while let Some(open) = rest.find('<') {
        out.push_str(&rest[..open]);
        let after = &rest[open + 1..];
        match tag_name(after) {
            Some(name) => {
                out.push_str(name);
                // The name and its closing `>`.
                rest = &after[name.len() + 1..];
            }
            None => {
                out.push('<');
                rest = after;
            }
        }
    }
    out.push_str(rest);
    out
}

/// The name of the tag `after` starts with (what follows its `<`), up to its `>`, or `None` when it is not a tag.
fn tag_name(after: &str) -> Option<&str> {
    let body = after.strip_prefix('/').unwrap_or(after);
    if !body.starts_with(|c: char| c.is_ascii_alphabetic()) {
        return None;
    }
    let close = after.find(['<', '>'])?;
    (after.as_bytes()[close] == b'>').then(|| &after[..close])
}
