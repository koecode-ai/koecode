//! What an engine may ask this computer to do (the device calls `clipboard.copy` and `browser.open_url`):
//! put a text in the system's clipboard and open a web page in the system's browser; and a folder of this computer
//! in its file manager (the project menu's «Abrir en Finder»).
//!
//! - [`SystemClipboard`]: the clipboard through `arboard`, one instance kept for as long as the app runs: on X11
//!   the text is served from it, so it must outlive the copy. Linux reaches Wayland's clipboard too
//!   (`wayland-data-control`).
//! - [`open_web_url`]: the system's browser (`open`: `xdg-open` and friends on Linux), for `http` and `https`
//!   only. Anything else (`file:`, `javascript:`, a command) is refused here as well as in the window.
//! - [`open_local_folder`]: an existing folder, by its absolute path, in the system's file manager (Finder,
//!   Explorer, `xdg-open` on Linux), without waiting for it.

use std::path::Path;
use std::sync::Mutex;

/// Why a device call could not be done.
#[derive(Debug, thiserror::Error)]
pub enum DeviceError {
    /// What came is not what the call takes (an empty text, a URL that is not `http`/`https`).
    #[error("{0}")]
    Invalid(&'static str),
    /// The system could not do it (no clipboard, no browser).
    #[error("{0}")]
    Unavailable(String),
}

impl DeviceError {
    /// `invalid` or `unavailable`: the `kind` the window reads.
    pub fn kind(&self) -> &'static str {
        match self {
            DeviceError::Invalid(_) => "invalid",
            DeviceError::Unavailable(_) => "unavailable",
        }
    }
}

/// The schemes [`open_web_url`] opens.
const WEB_SCHEMES: [&str; 2] = ["http://", "https://"];

/// `url` when it is a web page this computer may open: `http://` or `https://` (any case) followed by a host,
/// without spaces or control characters (a browser launcher must never see an argument of its own).
pub fn web_url(url: &str) -> Result<&str, DeviceError> {
    let lower = url.get(..8).unwrap_or(url).to_ascii_lowercase();
    let rest = WEB_SCHEMES
        .iter()
        .find(|scheme| lower.starts_with(*scheme))
        .map(|scheme| &url[scheme.len()..])
        .ok_or(DeviceError::Invalid("not an http or https url"))?;
    if rest.is_empty() || rest.starts_with('/') {
        return Err(DeviceError::Invalid("the url has no host"));
    }
    if url.chars().any(|c| c.is_whitespace() || c.is_control()) {
        return Err(DeviceError::Invalid(
            "the url has spaces or control characters",
        ));
    }
    Ok(url)
}

/// Opens `url` in the system's browser, without waiting for it. Only a [`web_url`].
pub fn open_web_url(url: &str) -> Result<(), DeviceError> {
    let url = web_url(url)?;
    open::that_detached(url).map_err(|e| DeviceError::Unavailable(e.to_string()))
}

/// `path` when it is a folder this computer may open: absolute and an existing directory.
pub fn local_folder(path: &str) -> Result<&Path, DeviceError> {
    let folder = Path::new(path);
    if !folder.is_absolute() {
        return Err(DeviceError::Invalid("not an absolute path"));
    }
    if !folder.is_dir() {
        return Err(DeviceError::Invalid("not a folder"));
    }
    Ok(folder)
}

/// Opens the folder at `path` in the system's file manager, without waiting for it. Only a [`local_folder`].
pub fn open_local_folder(path: &str) -> Result<(), DeviceError> {
    let folder = local_folder(path)?;
    open::that_detached(folder).map_err(|e| DeviceError::Unavailable(e.to_string()))
}

/// The system's clipboard, opened on the first copy and kept: on X11 the copied text lives in it.
#[derive(Default)]
pub struct SystemClipboard {
    clipboard: Mutex<Option<arboard::Clipboard>>,
}

impl SystemClipboard {
    /// Puts `text` in the clipboard. An empty text is refused.
    pub fn copy(&self, text: &str) -> Result<(), DeviceError> {
        if text.is_empty() {
            return Err(DeviceError::Invalid("empty text"));
        }
        let mut held = self
            .clipboard
            .lock()
            .map_err(|_| DeviceError::Unavailable("the clipboard is poisoned".to_owned()))?;
        if held.is_none() {
            *held = Some(
                arboard::Clipboard::new().map_err(|e| DeviceError::Unavailable(e.to_string()))?,
            );
        }
        let clipboard = held.as_mut().expect("opened above");
        match clipboard.set_text(text.to_owned()) {
            Ok(()) => Ok(()),
            Err(e) => {
                // One that failed is opened again next time (the display may have changed).
                *held = None;
                Err(DeviceError::Unavailable(e.to_string()))
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn http_and_https_urls_are_web_urls() {
        for url in [
            "http://localhost:5173/app?x=1",
            "https://koecode.ai/docs",
            "HTTPS://Example.com",
            "http://[fd7a:115c::1]:4200/",
        ] {
            assert_eq!(web_url(url).unwrap(), url);
        }
    }

    #[test]
    fn other_schemes_and_forms_are_refused() {
        for url in [
            "",
            "file:///etc/passwd",
            "javascript:alert(1)",
            "mailto:a@b.c",
            "/no-scheme",
            "localhost:4200",
            "http://",
            "http:///path",
            "https://a b.com",
            "https://a.com/\n--flag",
            "-https://a.com",
        ] {
            assert!(
                matches!(web_url(url), Err(DeviceError::Invalid(_))),
                "{url} should be refused"
            );
        }
    }

    #[test]
    fn only_an_existing_absolute_folder_is_opened() {
        let dir = tempfile::tempdir().unwrap();
        let folder = dir.path().to_str().unwrap();
        assert_eq!(local_folder(folder).unwrap(), dir.path());
        let file = dir.path().join("notes.txt");
        std::fs::write(&file, "x").unwrap();
        for path in [
            "relative/folder",
            "",
            file.to_str().unwrap(),
            dir.path().join("missing").to_str().unwrap(),
        ] {
            assert!(
                matches!(local_folder(path), Err(DeviceError::Invalid(_))),
                "{path} should be refused"
            );
        }
    }

    #[test]
    fn an_empty_text_is_not_copied() {
        let clipboard = SystemClipboard::default();
        assert!(matches!(clipboard.copy(""), Err(DeviceError::Invalid(_))));
        assert_eq!(DeviceError::Invalid("x").kind(), "invalid");
        assert_eq!(DeviceError::Unavailable("x".into()).kind(), "unavailable");
    }
}
