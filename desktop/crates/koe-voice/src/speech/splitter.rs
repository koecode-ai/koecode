//! `core:voice` `speech/SentenceSplitter`.

/// Cuts a message into the sentences the TTS synthesizes one by one, so the first one sounds while the next ones are
/// synthesized.
///
/// A sentence ends at `.`, `!`, `?`, `…` (with the closing quotes and brackets after them) when what follows is a
/// space and then the start of a new sentence (a capital, a digit, `¿`, `¡`, an opening quote), or the end of the
/// text; and at every line break. A period does not end a sentence:
/// - inside a number or a name (`3.14`, `1.000`, `v2.0.1`, `koecode.ai`): no space follows;
/// - after an abbreviation (`Sr.`, `p. ej.`, `EE. UU.`, `e.g.`…) or a single letter (`J. R. R. Tolkien`);
/// - after the number of a list item (`1. Abre el fichero`);
/// - before a lowercase word (`10 a. m. y`).
///
/// A sentence longer than `max_chars` is cut at its last comma, semicolon, colon or space before the limit, so
/// neither the engine's input limit nor the time to the first sound grow with it. Lengths count characters.
#[derive(Clone, Debug)]
pub struct SentenceSplitter {
    max_chars: usize,
}

impl Default for SentenceSplitter {
    fn default() -> Self {
        Self {
            max_chars: Self::DEFAULT_MAX_CHARS,
        }
    }
}

const TERMINATORS: &[char] = &['.', '!', '?', '…'];
const CLOSERS: &[char] = &['"', '\'', '”', '’', '»', ')', ']'];
const OPENERS: &[char] = &['¿', '¡', '"', '\'', '“', '‘', '«', '(', '['];
const PAUSES: &[char] = &[';', ':', ','];

/// Abbreviations of Spanish and English that end in a period, lowercase and without inner dots.
pub const ABBREVIATIONS: &[&str] = &[
    // Spanish
    "sr", "sra", "srta", "sres", "dr", "dra", "dres", "d", "dña", "ud", "uds", "vd", "vds", "lic",
    "ing", "arq", "prof", "profa", "pág", "págs", "núm", "art", "cap", "fig", "vol", "tel", "av",
    "avda", "aprox", "ej", "admón", "dpto", "depto", "ee", "uu", "cía", "excmo", "excma", "ilmo",
    "ilma", "sto", "sta", "pp", "vid", "op", "cit", "máx",
    "mín", // English («no.» is left out: in Spanish it ends sentences)
    "mr", "mrs", "ms", "st", "jr", "vs", "approx", "dept", "est", "inc", "ltd", "co", "corp",
];

fn text(chars: &[char]) -> String {
    chars.iter().collect()
}

fn trim(chars: &[char]) -> &[char] {
    let start = chars
        .iter()
        .position(|c| !c.is_whitespace())
        .unwrap_or(chars.len());
    let end = chars
        .iter()
        .rposition(|c| !c.is_whitespace())
        .map_or(start, |i| i + 1);
    &chars[start..end.max(start)]
}

impl SentenceSplitter {
    /// Long enough for a normal sentence, short enough for a quick first sound.
    pub const DEFAULT_MAX_CHARS: usize = 300;
    pub const MIN_MAX_CHARS: usize = 20;

    /// Panics when `max_chars` is below [`SentenceSplitter::MIN_MAX_CHARS`] (Kotlin's `require`).
    pub fn new(max_chars: usize) -> Self {
        assert!(
            max_chars >= Self::MIN_MAX_CHARS,
            "maxChars {max_chars} < {}",
            Self::MIN_MAX_CHARS
        );
        Self { max_chars }
    }

    pub fn split(&self, text: &str) -> Vec<String> {
        let mut out = Vec::new();
        for line in text.split('\n') {
            let chars: Vec<char> = line.chars().collect();
            self.split_line(&chars, &mut out);
        }
        out
    }

    fn split_line(&self, line: &[char], out: &mut Vec<String>) {
        let mut start = 0;
        let mut i = 0;
        while i < line.len() {
            if !TERMINATORS.contains(&line[i]) {
                i += 1;
                continue;
            }
            let mut end = i + 1;
            while end < line.len()
                && (TERMINATORS.contains(&line[end]) || CLOSERS.contains(&line[end]))
            {
                end += 1;
            }
            if Self::ends_sentence(line, start, i, end) {
                self.add(&line[start..end], out);
                start = end;
            }
            i = end;
        }
        self.add(&line[start..], out);
    }

    /// Whether the terminators at `at` (up to `end`, closers included) end the sentence begun at `start`.
    fn ends_sentence(line: &[char], start: usize, at: usize, end: usize) -> bool {
        let mut next = end;
        while next < line.len() && line[next].is_whitespace() {
            next += 1;
        }
        if next == line.len() {
            return true;
        }
        // «3.14», «koecode.ai», «¿sí?»: no space after it.
        if next == end {
            return false;
        }
        let first = line[next];
        if !(first.is_uppercase() || first.is_numeric() || OPENERS.contains(&first)) {
            return false;
        }
        // Only a lone period can belong to an abbreviation: «?», «!» and «…» always end the sentence.
        let marks = &line[at..end];
        let marks_end = marks
            .iter()
            .rposition(|c| !CLOSERS.contains(c))
            .map_or(0, |p| p + 1);
        if marks[..marks_end] != ['.'] {
            return true;
        }
        // «1. Abre el fichero»: a list number is not a sentence.
        if trim(&line[start..at]).iter().all(|c| c.is_numeric()) {
            return false;
        }
        let mut from = at;
        while from > 0 && (line[from - 1].is_alphanumeric() || line[from - 1] == '.') {
            from -= 1;
        }
        !Self::is_abbreviation(&text(&line[from..at]))
    }

    fn is_abbreviation(word: &str) -> bool {
        if word.contains('.') {
            // «e.g.», «i.e.», «a.m.», «EE.UU.», «p.ej.»: short letter groups joined by periods.
            word.split('.').all(|part| {
                let count = part.chars().count();
                (1..=2).contains(&count) && part.chars().all(char::is_alphabetic)
            })
        } else if word.chars().count() == 1 {
            // An initial: «J. R. R. Tolkien».
            word.chars().all(char::is_alphabetic)
        } else {
            ABBREVIATIONS.contains(&word.to_lowercase().as_str())
        }
    }

    fn add(&self, piece: &[char], out: &mut Vec<String>) {
        let mut rest = trim(piece);
        while rest.len() > self.max_chars {
            let cut = self.cut_point(rest);
            self.add(trim(&rest[..cut]), out);
            rest = trim(&rest[cut..]);
        }
        if rest.iter().any(|c| c.is_alphanumeric()) {
            out.push(text(rest));
        }
    }

    /// Where to cut a `text` longer than `max_chars`: after the last pause, else the last space, else hard.
    fn cut_point(&self, text: &[char]) -> usize {
        let window = &text[..self.max_chars + 1];
        let pause = window
            .windows(2)
            .rposition(|pair| PAUSES.contains(&pair[0]) && pair[1] == ' ');
        if let Some(pause) = pause {
            if pause >= self.max_chars / 2 {
                return pause + 1;
            }
        }
        match window.iter().rposition(|&c| c == ' ') {
            Some(space) if space > 0 => space,
            _ => self.max_chars,
        }
    }
}
