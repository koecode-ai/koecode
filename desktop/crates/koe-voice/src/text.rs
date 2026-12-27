//! Text normalization for comparing transcripts: lowercase, no punctuation, no accents, single spaces.

/// `text` lowercased, with its accents removed (`á` → `a`, `ü` → `u`; `ñ` stays), its punctuation turned into
/// spaces and its spaces collapsed.
pub fn normalize(text: &str) -> String {
    let mut out = String::with_capacity(text.len());
    for c in text.chars().flat_map(char::to_lowercase) {
        let c = strip_accent(c);
        if c.is_alphanumeric() {
            out.push(c);
        } else if !out.ends_with(' ') {
            out.push(' ');
        }
    }
    out.trim().to_string()
}

fn strip_accent(c: char) -> char {
    match c {
        'á' | 'à' | 'â' | 'ä' => 'a',
        'é' | 'è' | 'ê' | 'ë' => 'e',
        'í' | 'ì' | 'î' | 'ï' => 'i',
        'ó' | 'ò' | 'ô' | 'ö' => 'o',
        'ú' | 'ù' | 'û' | 'ü' => 'u',
        other => other,
    }
}

/// Word error rate of `hypothesis` against `reference`, both normalized first: word-level edit distance over the
/// reference's word count (0 when both are empty).
pub fn word_error_rate(reference: &str, hypothesis: &str) -> f64 {
    match word_edits(reference, hypothesis) {
        (0, 0) => 0.0,
        (edits, 0) => edits.min(1) as f64,
        (edits, words) => edits as f64 / words as f64,
    }
}

/// The word-level edit distance between `reference` and `hypothesis`, both normalized first, and the reference's
/// word count: a battery's WER is the sum of the edits over the sum of the words.
pub fn word_edits(reference: &str, hypothesis: &str) -> (usize, usize) {
    let reference = normalize(reference);
    let hypothesis = normalize(hypothesis);
    let r: Vec<&str> = reference.split_whitespace().collect();
    let h: Vec<&str> = hypothesis.split_whitespace().collect();
    let mut previous: Vec<usize> = (0..=h.len()).collect();
    for (i, rw) in r.iter().enumerate() {
        let mut current = vec![i + 1; h.len() + 1];
        for (j, hw) in h.iter().enumerate() {
            let substitution = previous[j] + usize::from(rw != hw);
            current[j + 1] = substitution.min(previous[j + 1] + 1).min(current[j] + 1);
        }
        previous = current;
    }
    (previous[h.len()], r.len())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn lowercases_and_drops_punctuation_and_accents() {
        assert_eq!(
            normalize("Haz commit de los cambios."),
            "haz commit de los cambios"
        );
        assert_eq!(normalize("  ¿Sí, permítelo?  "), "si permitelo");
        assert_eq!(normalize("Añade un test: ¡ya!"), "añade un test ya");
    }

    #[test]
    fn word_error_rate_counts_edits_over_the_reference() {
        assert_eq!(
            word_error_rate("haz commit de los cambios", "Haz commit de los cambios."),
            0.0
        );
        assert_eq!(
            word_error_rate("haz commit de los cambios", "haz comit de los cambios"),
            0.2
        );
        assert_eq!(word_error_rate("uno dos", ""), 1.0);
        assert_eq!(word_error_rate("", ""), 0.0);
        assert_eq!(
            word_edits("compila el proyecto", "compila el el proyecto"),
            (1, 3)
        );
    }
}
