//! `SpeechTextTest`: Swift's `MarkdownSanitizer.stripTagsForSpeech`: tags lose their brackets, the rest reads as
//! written.

use crate::speech::speech_text::strip_tags;

#[test]
fn tags_keep_their_name_without_the_brackets() {
    assert_eq!(
        "Usa el componente Button y cierra con /div.",
        strip_tags("Usa el componente <Button> y cierra con </div>.")
    );
}

#[test]
fn comparisons_are_left_as_they_are() {
    let text = "Si a < b y b > 3, mira esto.";
    assert_eq!(text, strip_tags(text));
}

/// Not in Android's class: markdown is not this rule's (the adapter takes it off the agent's words before, with
/// `MarkdownText` of `@koe/voice`), so what is left of it reads as written.
#[test]
fn markdown_is_left_as_it_is() {
    let text = "mira **esto** en `main.kt`.";
    assert_eq!(text, strip_tags(text));
}

/// Not in Android's class: the edges of the tag pattern (`<(/?[A-Za-z][^<>]*)>`).
#[test]
fn only_whole_tags_lose_their_brackets() {
    assert_eq!("a <b <c", strip_tags("a <b <c"));
    assert_eq!("x <<y>", strip_tags("x <<<y>>"));
    assert_eq!(
        "img src=\"a.png\" fin",
        strip_tags("<img src=\"a.png\"> fin")
    );
    assert_eq!("</ b>", strip_tags("</ b>"));
    assert_eq!("ñ <1>", strip_tags("ñ <1>"));
}
