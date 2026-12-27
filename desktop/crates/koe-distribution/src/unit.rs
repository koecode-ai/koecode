//! Reading the engine's user unit as `koecode service install` wrote it: which binary it runs, and whether it is the
//! desktop app's engine (`serve --embedded`) or the headless one's.

use std::path::{Path, PathBuf};

/// What the installed unit runs.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct UnitCommand {
    /// The engine's binary.
    pub binary: PathBuf,
    /// `serve --embedded`: the desktop app's engine. Without it, the headless engine's service.
    pub embedded: bool,
}

/// The unit at `path`, when there is one with an `ExecStart`.
pub fn read_unit(path: &Path) -> Option<UnitCommand> {
    parse_unit(&std::fs::read_to_string(path).ok()?)
}

/// The `ExecStart` of a unit's text.
pub fn parse_unit(text: &str) -> Option<UnitCommand> {
    let command = text
        .lines()
        .find_map(|line| line.trim().strip_prefix("ExecStart="))?;
    let words = words(command);
    let binary = words.first()?;
    Some(UnitCommand {
        // The engine doubles "%" (a specifier) and "$" (a variable) inside its quotes.
        binary: PathBuf::from(binary.replace("%%", "%").replace("$$", "$")),
        embedded: words
            .iter()
            .skip_while(|word| *word != "serve")
            .any(|word| word == "--embedded" || word == "--embedded=true"),
    })
}

/// systemd's command line as words: blanks split them, double or single quotes keep them, a backslash escapes
/// the next character (the inverse of the engine's `systemdWord`).
fn words(command: &str) -> Vec<String> {
    let mut words = Vec::new();
    let mut current = String::new();
    let mut in_word = false;
    let mut quote: Option<char> = None;
    let mut chars = command.chars();
    while let Some(c) = chars.next() {
        match (quote, c) {
            (_, '\\') => {
                if let Some(next) = chars.next() {
                    current.push(next);
                }
                in_word = true;
            }
            (Some(open), c) if c == open => quote = None,
            (Some(_), c) => current.push(c),
            (None, '"' | '\'') => {
                quote = Some(c);
                in_word = true;
            }
            (None, c) if c.is_whitespace() => {
                if in_word {
                    words.push(std::mem::take(&mut current));
                    in_word = false;
                }
            }
            (None, c) => {
                current.push(c);
                in_word = true;
            }
        }
    }
    if in_word {
        words.push(current);
    }
    words
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reads_the_binary_and_the_mode_of_execstart() {
        let unit = "[Service]\nType=simple\nExecStart=/usr/bin/koecode serve --embedded --listen :8765\nRestart=on-failure\n";
        assert_eq!(
            parse_unit(unit),
            Some(UnitCommand {
                binary: PathBuf::from("/usr/bin/koecode"),
                embedded: true
            })
        );
        let headless = "ExecStart=/home/ana/.local/bin/koecode serve --listen :8765\n";
        assert!(!parse_unit(headless).unwrap().embedded);
        assert_eq!(parse_unit("[Unit]\nDescription=x\n"), None);
    }

    #[test]
    fn a_quoted_binary_keeps_its_spaces() {
        let unit = r#"ExecStart="/home/ana lópez/.local/lib/koecode/koecode" serve --embedded"#;
        assert_eq!(
            parse_unit(unit).unwrap().binary,
            PathBuf::from("/home/ana lópez/.local/lib/koecode/koecode")
        );
        assert_eq!(
            words(r#"a\ b "c \"d\"" 'e f'"#),
            vec!["a b", "c \"d\"", "e f"]
        );
    }
}
