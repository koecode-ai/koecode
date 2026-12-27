//! Android's `VoiceDebugCommand`: one development command and its options, parsed from `name key=value…`.

use std::path::PathBuf;

use serde_json::{json, Value};

use crate::audio::VadPreset;
use crate::tone::Tone;

/// Which recognizer `listen` uses.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ListenRecognizer {
    /// The effective one (on the desktop, Parakeet: `auto` and `parakeet` are the same).
    Parakeet,
    /// The VAD only: utterances, no transcripts.
    None,
}

/// The options of `listen`.
#[derive(Clone, Debug, PartialEq)]
pub struct ListenOptions {
    pub wav: PathBuf,
    pub recognizer: ListenRecognizer,
    pub locale: String,
    pub preset: VadPreset,
    /// The user's silence, 0.5–3.0 s, over the preset's (`silence=`); the preset's own when `None`.
    pub user_silence_sec: Option<f64>,
    /// How fast the WAV is fed: 0 as fast as it goes (`fast`, the default), 1 in real time (`realtime`), or a factor.
    pub speed: f64,
}

/// One development command.
#[derive(Clone, Debug, PartialEq)]
pub enum DevCommand {
    Listen(ListenOptions),
    Speak {
        text: String,
        locale: String,
        voice: Option<String>,
        speed: f32,
    },
    Tone(Tone),
    Stop,
    Routes,
    Voices {
        locale: Option<String>,
    },
    Recognizer {
        locale: String,
        install: bool,
    },
}

/// The language when a command names none (Android's `es-ES`).
pub const DEFAULT_LOCALE: &str = "es-ES";

impl DevCommand {
    /// The command's name, as typed.
    pub fn name(&self) -> &'static str {
        match self {
            DevCommand::Listen(_) => "listen",
            DevCommand::Speak { .. } => "speak",
            DevCommand::Tone(_) => "tone",
            DevCommand::Stop => "stop",
            DevCommand::Routes => "routes",
            DevCommand::Voices { .. } => "voices",
            DevCommand::Recognizer { .. } => "recognizer",
        }
    }

    /// The command's options as the `command` event logs them.
    pub fn to_json(&self) -> Value {
        match self {
            DevCommand::Listen(o) => json!({
                "wav": o.wav.to_string_lossy(),
                "recognizer": match o.recognizer { ListenRecognizer::Parakeet => "parakeet", ListenRecognizer::None => "none" },
                "locale": o.locale,
                "preset": preset_name(o.preset),
                "silence": o.user_silence_sec,
                "speed": o.speed,
            }),
            DevCommand::Speak {
                text,
                locale,
                voice,
                speed,
            } => {
                json!({"chars": text.chars().count(), "locale": locale, "voice": voice, "speed": speed})
            }
            DevCommand::Tone(tone) => json!({"tone": tone.kind()}),
            DevCommand::Stop | DevCommand::Routes => json!({}),
            DevCommand::Voices { locale } => json!({ "locale": locale }),
            DevCommand::Recognizer { locale, install } => {
                json!({"locale": locale, "install": install})
            }
        }
    }

    /// Parses `words`: the command's name and then its options, each `key=value`.
    pub fn parse<S: AsRef<str>>(words: &[S]) -> Result<Self, String> {
        let (name, rest) = words
            .split_first()
            .ok_or_else(|| "no command".to_string())?;
        let mut options = Options::new(rest)?;
        let command = match name.as_ref() {
            "listen" => {
                let wav = options
                    .take("wav")
                    .ok_or("listen needs wav=FILE")?
                    .to_string();
                let recognizer = match options.take("recognizer").unwrap_or("auto") {
                    "auto" | "parakeet" => ListenRecognizer::Parakeet,
                    "none" => ListenRecognizer::None,
                    other => {
                        return Err(format!("unknown recognizer {other} (auto, parakeet, none)"))
                    }
                };
                let preset = match options.take("preset") {
                    None => VadPreset::Default,
                    Some(name) => VadPreset::ALL
                        .into_iter()
                        .find(|p| preset_name(*p) == name)
                        .ok_or_else(|| format!("unknown preset {name}"))?,
                };
                let user_silence_sec = options
                    .take("silence")
                    .map(|s| number(s, "silence"))
                    .transpose()?;
                if user_silence_sec.is_some_and(|s| !(0.5..=3.0).contains(&s)) {
                    return Err("silence must be 0.5–3.0".into());
                }
                let speed = match options.take("speed").unwrap_or("fast") {
                    "fast" => 0.0,
                    "realtime" => 1.0,
                    factor => number(factor, "speed")?,
                };
                if speed < 0.0 {
                    return Err("speed must be fast, realtime or a factor ≥ 0".into());
                }
                DevCommand::Listen(ListenOptions {
                    wav: PathBuf::from(wav),
                    recognizer,
                    locale: options.locale(),
                    preset,
                    user_silence_sec,
                    speed,
                })
            }
            "speak" => {
                let text = options
                    .take("text")
                    .ok_or("speak needs text=…")?
                    .to_string();
                let speed = options
                    .take("speed")
                    .map(|s| number(s, "speed"))
                    .transpose()?
                    .unwrap_or(1.0);
                if !(0.5..=2.0).contains(&speed) {
                    return Err("speed must be 0.5–2.0".into());
                }
                DevCommand::Speak {
                    text,
                    voice: options.take("voice").map(str::to_string),
                    locale: options.locale(),
                    speed: speed as f32,
                }
            }
            "tone" => {
                let name = options.take("name").ok_or("tone needs name=…")?;
                let kind = format!("tone.{}", name.replace('_', ""));
                let tone = Tone::ALL
                    .into_iter()
                    .find(|t| t.kind() == kind)
                    .ok_or_else(|| format!("unknown tone {name}"))?;
                DevCommand::Tone(tone)
            }
            "stop" => DevCommand::Stop,
            "routes" => DevCommand::Routes,
            "voices" => DevCommand::Voices {
                locale: options.take("locale").map(str::to_string),
            },
            "recognizer" => {
                if let Some(choice) = options.take("choice") {
                    if choice != "parakeet" {
                        return Err(format!(
                            "unknown recognizer {choice} (the desktop has parakeet only)"
                        ));
                    }
                }
                let install = match options.take("install") {
                    None | Some("false") => false,
                    Some("true") => true,
                    Some(other) => {
                        return Err(format!("install must be true or false, not {other}"))
                    }
                };
                DevCommand::Recognizer {
                    locale: options.locale(),
                    install,
                }
            }
            other => return Err(format!("unknown command {other}")),
        };
        options.done()?;
        Ok(command)
    }
}

/// A preset's name in the commands (`default`, `fast`, `dictation`, `relaxed`, `permission`).
pub fn preset_name(preset: VadPreset) -> &'static str {
    match preset {
        VadPreset::Default => "default",
        VadPreset::Fast => "fast",
        VadPreset::Dictation => "dictation",
        VadPreset::Relaxed => "relaxed",
        VadPreset::Permission => "permission",
    }
}

fn number(text: &str, what: &str) -> Result<f64, String> {
    text.parse::<f64>()
        .ok()
        .filter(|n| n.is_finite())
        .ok_or_else(|| format!("{what} must be a number, not {text}"))
}

/// The `key=value` options of a command; each must be taken once, and none may be left.
struct Options<'a> {
    pairs: Vec<(&'a str, &'a str)>,
}

impl<'a> Options<'a> {
    fn new<S: AsRef<str>>(words: &'a [S]) -> Result<Self, String> {
        let mut pairs: Vec<(&str, &str)> = Vec::new();
        for word in words {
            let word = word.as_ref();
            let (key, value) = word
                .split_once('=')
                .ok_or_else(|| format!("option {word} is not key=value"))?;
            if pairs.iter().any(|(k, _)| *k == key) {
                return Err(format!("option {key} given twice"));
            }
            pairs.push((key, value));
        }
        Ok(Self { pairs })
    }

    fn take(&mut self, key: &str) -> Option<&'a str> {
        let at = self.pairs.iter().position(|(k, _)| *k == key)?;
        Some(self.pairs.remove(at).1)
    }

    fn locale(&mut self) -> String {
        self.take("locale").unwrap_or(DEFAULT_LOCALE).to_string()
    }

    fn done(self) -> Result<(), String> {
        match self.pairs.first() {
            Some((key, _)) => Err(format!("unknown option {key}")),
            None => Ok(()),
        }
    }
}

/// Splits one line of commands into words, as a shell would for the simple cases: spaces separate, and double or
/// single quotes keep spaces inside a word (`speak text="Hola. Esto es una prueba."`).
pub fn split_line(line: &str) -> Result<Vec<String>, String> {
    let mut words = Vec::new();
    let mut word = String::new();
    let mut in_word = false;
    let mut quote: Option<char> = None;
    for c in line.chars() {
        match quote {
            Some(q) if c == q => quote = None,
            Some(_) => word.push(c),
            None if c == '"' || c == '\'' => {
                quote = Some(c);
                in_word = true;
            }
            None if c.is_whitespace() => {
                if in_word {
                    words.push(std::mem::take(&mut word));
                    in_word = false;
                }
            }
            None => {
                word.push(c);
                in_word = true;
            }
        }
    }
    if quote.is_some() {
        return Err("unclosed quote".into());
    }
    if in_word {
        words.push(word);
    }
    Ok(words)
}
