//! `SentenceSplitterTest`.

use crate::speech::SentenceSplitter;

fn split(text: &str) -> Vec<String> {
    SentenceSplitter::default().split(text)
}

fn strings(items: &[&str]) -> Vec<String> {
    items.iter().map(|s| s.to_string()).collect()
}

#[test]
fn splits_at_the_end_of_each_sentence() {
    assert_eq!(
        strings(&[
            "He terminado.",
            "¿Quieres que lo pruebe?",
            "¡Vale!",
            "Sigo…",
            "Ya está."
        ]),
        split("He terminado. ¿Quieres que lo pruebe? ¡Vale! Sigo… Ya está.")
    );
}

#[test]
fn a_text_without_terminator_is_one_sentence() {
    assert_eq!(strings(&["Listo"]), split("  Listo  "));
    assert!(split("").is_empty());
    assert!(split("  \n . \n").is_empty());
}

#[test]
fn numbers_do_not_split() {
    assert_eq!(
        strings(&[
            "Pi vale 3.14 y hay 1.000 ficheros.",
            "La versión 2.0.1 sale hoy."
        ]),
        split("Pi vale 3.14 y hay 1.000 ficheros. La versión 2.0.1 sale hoy.")
    );
    assert_eq!(
        strings(&["Son las 10.30.", "Vamos."]),
        split("Son las 10.30. Vamos.")
    );
    assert_eq!(
        strings(&["Mira koecode.ai, es la web."]),
        split("Mira koecode.ai, es la web.")
    );
}

#[test]
fn a_sentence_can_start_with_a_number() {
    assert_eq!(
        strings(&["Hay tres errores.", "2 son de tipos."]),
        split("Hay tres errores. 2 son de tipos.")
    );
}

#[test]
fn abbreviations_do_not_split() {
    for text in [
        "El Sr. García y la Dra. López llegan.",
        "Usa un mapa, p. ej. Un HashMap.",
        "Viven en EE. UU. desde 2020.",
        "Use a map, e.g. A HashMap, i.e. Fast.",
        "Lo escribió J. R. R. Tolkien.",
        "Mira la pág. 12 del manual.",
    ] {
        assert_eq!(strings(&[text]), split(text));
    }
}

#[test]
fn a_period_before_a_lowercase_word_does_not_split() {
    let text = "Quedamos a las 10 a. m. y luego comemos.";
    assert_eq!(strings(&[text]), split(text));
}

#[test]
fn no_in_spanish_ends_the_sentence() {
    assert_eq!(
        strings(&["Te dije que no.", "Luego vemos."]),
        split("Te dije que no. Luego vemos.")
    );
}

#[test]
fn closing_quotes_and_brackets_stay_with_their_sentence() {
    assert_eq!(
        strings(&["Dijo «hecho».", "(Todo bien.)", "\"Sí.\"", "Fin."]),
        split("Dijo «hecho». (Todo bien.) \"Sí.\" Fin.")
    );
}

#[test]
fn opening_marks_start_a_new_sentence() {
    assert_eq!(
        strings(&["Hecho.", "«Perfecto», dijo."]),
        split("Hecho. «Perfecto», dijo.")
    );
}

#[test]
fn line_breaks_split_and_list_numbers_stay_with_their_item() {
    assert_eq!(
        strings(&["Pasos:", "1. Abre el fichero", "2. Guarda"]),
        split("Pasos:\n1. Abre el fichero\n\n2. Guarda")
    );
}

#[test]
fn a_long_sentence_is_cut_at_a_pause_or_a_space() {
    let small = SentenceSplitter::new(40);
    let text =
        "Primero reviso los tests del módulo, después compilo la app entera y por último lo subo.";
    let parts = small.split(text);
    assert!(parts.iter().all(|p| p.chars().count() <= 40), "{parts:?}");
    assert_eq!("Primero reviso los tests del módulo,", parts[0]);
    assert_eq!(text, parts.join(" "));

    let no_pause = format!("{} {}", "a".repeat(30), "b".repeat(30));
    assert_eq!(vec!["a".repeat(30), "b".repeat(30)], small.split(&no_pause));
    assert_eq!(
        vec!["c".repeat(40), "c".repeat(10)],
        small.split(&"c".repeat(50))
    );
}

#[test]
#[should_panic(expected = "maxChars 5 < 20")]
fn max_chars_has_a_floor() {
    SentenceSplitter::new(5);
}
