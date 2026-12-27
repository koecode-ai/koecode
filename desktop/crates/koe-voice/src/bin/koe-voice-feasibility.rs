//! `koe-voice-feasibility`: the feasibility check (development only, feature `dev`).
//!
//! ```text
//! koe-voice-feasibility missing --models <dir> [--models <dir>…]
//!     one line per model archive installed in none of the folders: <dir_name> <sha256> <size> <url>, for
//!     scripts/voice-feasibility.sh to download
//! koe-voice-feasibility check --models <dir> [--models <dir>…] --wavs <dir> [--verify] [--voice <id>…]
//!     Silero, Parakeet and the TTS over Android's test WAVs; exit code 0 when every step passes
//! ```

use std::path::PathBuf;
use std::process::ExitCode;

use koe_voice::catalog::{self, Packing, ARCHIVES, TTS_VOICES};
use koe_voice::feasibility::{self, Inputs};

fn main() -> ExitCode {
    let args: Vec<String> = std::env::args().skip(1).collect();
    match args.first().map(String::as_str) {
        Some("missing") => match parse_check(&args[1..]) {
            Ok(inputs) => {
                for archive in ARCHIVES {
                    match feasibility::locate(archive, &inputs.model_dirs, false) {
                        Ok(Some(_)) => {}
                        // The last field: `tar` for a .tar.bz2, `file:<name>` for a model that is its only file.
                        Ok(None) => println!(
                            "{} {} {} {} {}",
                            archive.dir_name,
                            archive.sha256,
                            archive.size,
                            archive.url,
                            match archive.packing {
                                Packing::TarBz2 => "tar".to_string(),
                                Packing::File => format!("file:{}", archive.files[0].name),
                            }
                        ),
                        Err(e) => {
                            eprintln!("{e}");
                            return ExitCode::FAILURE;
                        }
                    }
                }
                ExitCode::SUCCESS
            }
            Err(e) => {
                eprintln!("{e}");
                ExitCode::from(2)
            }
        },
        Some("check") => match parse_check(&args[1..]) {
            Ok(inputs) => {
                if feasibility::run(&inputs) {
                    println!("OK");
                    ExitCode::SUCCESS
                } else {
                    println!("FAILED");
                    ExitCode::FAILURE
                }
            }
            Err(e) => {
                eprintln!("{e}");
                ExitCode::from(2)
            }
        },
        _ => {
            eprintln!("usage: koe-voice-feasibility missing --models <dir>… | check --models <dir>… --wavs <dir> [--verify] [--voice <id>…]");
            ExitCode::from(2)
        }
    }
}

fn parse_check(args: &[String]) -> Result<Inputs, String> {
    let mut model_dirs = Vec::new();
    let mut wavs = None;
    let mut verify = false;
    let mut voices = Vec::new();
    let mut it = args.iter();
    while let Some(arg) = it.next() {
        match arg.as_str() {
            "--models" => {
                model_dirs.push(PathBuf::from(it.next().ok_or("--models needs a folder")?))
            }
            "--wavs" => wavs = Some(PathBuf::from(it.next().ok_or("--wavs needs a folder")?)),
            "--verify" => verify = true,
            "--voice" => {
                let id = it.next().ok_or("--voice needs an id")?;
                voices.push(catalog::voice(id).ok_or_else(|| format!("unknown voice {id}"))?);
            }
            other => return Err(format!("unknown option {other}")),
        }
    }
    if voices.is_empty() {
        voices = TTS_VOICES.iter().collect();
    }
    Ok(Inputs {
        model_dirs,
        wavs: wavs.unwrap_or_default(),
        verify,
        voices,
    })
}
