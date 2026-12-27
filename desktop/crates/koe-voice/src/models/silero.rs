//! Silero VAD inside the app: `assets/silero_vad.onnx` is a resource of this crate, compiled into the
//! binary (643 854 bytes, MIT), the same file as Android's assets ([`crate::catalog::SILERO_VAD`] pins it).
//! `sherpa-onnx` loads a model from a path, so [`install_silero`] writes it once into the models folder, atomically,
//! and checks its SHA-256 before handing the path to [`crate::sherpa::SileroVad::load`].

use std::fs::{self, File};
use std::io::{self, Read, Write};
use std::path::{Path, PathBuf};

use sha2::{Digest, Sha256};

use crate::catalog::SILERO_VAD;

use super::store::hex;

/// The model's bytes, as compiled into the app.
pub const SILERO_VAD_ONNX: &[u8] = include_bytes!("../../assets/silero_vad.onnx");

/// The SHA-256 of `bytes`, in lowercase hex.
pub fn sha256_hex(bytes: &[u8]) -> String {
    hex(&Sha256::digest(bytes))
}

/// Whether the file at `path` is the pinned Silero (size and SHA-256).
pub fn is_silero(path: &Path) -> bool {
    let Ok(mut file) = File::open(path) else {
        return false;
    };
    if file.metadata().map(|m| m.len()).ok() != Some(SILERO_VAD.size) {
        return false;
    }
    let mut bytes = Vec::with_capacity(SILERO_VAD.size as usize);
    file.read_to_end(&mut bytes).is_ok() && sha256_hex(&bytes) == SILERO_VAD.sha256
}

/// Silero's file in `dir` (the app's models folder), written from the binary when it is missing or is not the
/// pinned one. Fails when the binary's copy is not the pinned one (never in a good build: a test checks it) or the
/// file cannot be written.
pub fn install_silero(dir: &Path) -> io::Result<PathBuf> {
    if SILERO_VAD_ONNX.len() as u64 != SILERO_VAD.size
        || sha256_hex(SILERO_VAD_ONNX) != SILERO_VAD.sha256
    {
        return Err(io::Error::new(
            io::ErrorKind::InvalidData,
            "the embedded silero_vad.onnx is not the pinned one",
        ));
    }
    let path = dir.join(SILERO_VAD.name);
    if is_silero(&path) {
        return Ok(path);
    }
    fs::create_dir_all(dir)?;
    let temporary = dir.join(format!("{}.tmp", SILERO_VAD.name));
    let written = File::create(&temporary).and_then(|mut f| {
        f.write_all(SILERO_VAD_ONNX)?;
        f.sync_all()
    });
    if let Err(e) = written.and_then(|()| fs::rename(&temporary, &path)) {
        let _ = fs::remove_file(&temporary);
        return Err(e);
    }
    Ok(path)
}
