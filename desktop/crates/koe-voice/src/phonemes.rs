//! Text to phonemes with espeak-ng, through `piper-phonemize-sys` (GPL-3.0-or-later, static).
//!
//! `sherpa-onnx` 2.x no longer phonemizes (it dropped espeak-ng), so the TTS phonemizes here and passes the
//! phonemes' codepoints to it (`GenerationConfig::phoneme_codepoints`). Piper and Kokoro were trained on espeak-ng's
//! IPA, so their Spanish sounds as trained.
//!
//! espeak-ng reads its data from a folder: the `espeak-ng-data` that every voice archive of `sherpa-onnx` carries
//! (the same files in all of them, pinned in [`crate::catalog::ESPEAK_NG_DATA_FILES`]). The safe crate
//! `piper-phonemize` is not used: it embeds that data at compile time, found by a build script that only looks under a
//! folder named `target`, which breaks with `KOECODE_BUILD_DIR`.
//!
//! espeak-ng is global and not thread-safe: one initialization per process (the first folder wins) and one call at a
//! time.

use std::ffi::{CStr, CString};
use std::path::{Path, PathBuf};
use std::sync::{Mutex, OnceLock};

use piper_phonemize_sys as sys;

static INITIALIZED: OnceLock<Result<PathBuf, String>> = OnceLock::new();
static CALLS: Mutex<()> = Mutex::new(());

/// Initializes espeak-ng with `data_dir` (a folder `espeak-ng-data`). Only the first call of the process takes effect;
/// later ones return its result.
pub fn initialize(data_dir: &Path) -> Result<(), String> {
    let result = INITIALIZED.get_or_init(|| {
        if !data_dir.join("phontab").is_file() {
            return Err(format!(
                "{}: not an espeak-ng-data folder",
                data_dir.display()
            ));
        }
        let c_dir =
            CString::new(data_dir.to_string_lossy().as_bytes()).map_err(|e| e.to_string())?;
        let _guard = CALLS.lock().unwrap_or_else(|e| e.into_inner());
        // SAFETY: a valid C string; espeak-ng copies the path.
        let rate = unsafe { sys::PiperPhonemizeInitialize(c_dir.as_ptr()) };
        if rate < 0 {
            Err(format!(
                "espeak-ng failed to initialize with {}",
                data_dir.display()
            ))
        } else {
            Ok(data_dir.to_path_buf())
        }
    });
    result.clone().map(|_| ())
}

/// The phonemes of `text` in `voice` (an espeak-ng voice: `es`, `en-us`…), as Unicode codepoints, one list per
/// sentence espeak-ng found; empty sentences dropped. Needs [`initialize`] first.
pub fn phonemize(text: &str, voice: &str) -> Result<Vec<Vec<i32>>, String> {
    match INITIALIZED.get() {
        Some(Ok(_)) => {}
        Some(Err(e)) => return Err(e.clone()),
        None => return Err("espeak-ng is not initialized".into()),
    }
    let c_text = CString::new(text).map_err(|e| e.to_string())?;
    let c_voice = CString::new(voice).map_err(|e| e.to_string())?;
    let _guard = CALLS.lock().unwrap_or_else(|e| e.into_inner());
    // SAFETY: valid C strings; the result is read and destroyed under the same lock.
    unsafe {
        let result = sys::PiperPhonemizeText(c_text.as_ptr(), c_voice.as_ptr());
        if result.is_null() {
            return Err(format!("espeak-ng could not phonemize with voice {voice}"));
        }
        let mut sentences = Vec::new();
        for i in 0..sys::PiperPhonemizeResultGetNumSentences(result) {
            let n = sys::PiperPhonemizeResultGetNumPhonemes(result, i);
            let ptr = sys::PiperPhonemizeResultGetPhonemes(result, i);
            if n > 0 && !ptr.is_null() {
                sentences.push(std::slice::from_raw_parts(ptr, n as usize).to_vec());
            }
        }
        sys::PiperPhonemizeDestroyResult(result as *mut _);
        Ok(sentences)
    }
}

/// The version of piper-phonemize.
pub fn version() -> String {
    // SAFETY: a static C string owned by the library.
    unsafe {
        let ptr = sys::PiperPhonemizeGetVersionStr();
        if ptr.is_null() {
            String::new()
        } else {
            CStr::from_ptr(ptr).to_string_lossy().into_owned()
        }
    }
}
