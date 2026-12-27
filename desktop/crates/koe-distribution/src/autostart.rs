//! «Iniciar con el sistema»: the app's entry that opens the installed app when the user logs in. On Linux, a file
//! in `~/.config/autostart/` (the XDG autostart spec); on Windows, a value of the user's `Run` key. With the AppImage
//! it opens the `.AppImage` file, never its mount; an app moved elsewhere rewrites the entry the next time it opens
//! ([`AutostartControl::refresh`]).

use std::fs;
use std::io;
use std::path::Path;

use serde::Serialize;

use crate::host::Host;

/// The autostart entry's state.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Autostart {
    pub enabled: bool,
    /// False where there is no autostart (not Linux nor Windows, no home): the switch is not offered.
    pub available: bool,
}

/// The state after a change, and why it failed when it did (in English).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct AutostartChange {
    pub autostart: Autostart,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub error: Option<String>,
}

/// The text of the entry that opens `target`.
pub fn entry(target: &Path) -> String {
    format!(
        "[Desktop Entry]\nType=Application\nName=KoeCode\nExec={}\nIcon=koecode-desktop\nTerminal=false\nX-GNOME-Autostart-enabled=true\n",
        exec_word(&target.to_string_lossy())
    )
}

/// One argument of `Exec`, by the Desktop Entry spec: in double quotes with `"`, `` ` ``, `$` and `\` escaped
/// (the quoting rule), then every `\` doubled (the string rule, applied before it when read) and `%` doubled
/// (field codes).
fn exec_word(word: &str) -> String {
    let mut quoted = String::from("\"");
    for c in word.chars() {
        if matches!(c, '"' | '`' | '$' | '\\') {
            quoted.push('\\');
        }
        quoted.push(c);
    }
    quoted.push('"');
    quoted.replace('\\', "\\\\").replace('%', "%%")
}

/// Whether the entry's text turns it off (`Hidden=true`, as desktop settings write it).
fn hidden(text: &str) -> bool {
    text.lines()
        .any(|line| line.trim().replace(' ', "") == "Hidden=true")
}

/// Where this system keeps the autostart entry, as text: the XDG file on Linux, the `Run` value on Windows.
trait EntryStore {
    /// The entry that opens `target`.
    fn entry(&self, target: &Path) -> String;
    /// The entry's text, `None` when there is none.
    fn read(&self) -> io::Result<Option<String>>;
    /// Writes the entry, on: whatever turned it off outside the app goes with it (on Linux the file is rewritten
    /// without `Hidden=true`; on Windows, Startup apps' mark is removed). The app only writes it at the user's word
    /// ([`AutostartControl::set`]) or to follow the app ([`AutostartControl::refresh`], never for one turned off).
    fn write(&self, text: &str) -> io::Result<()>;
    /// Takes the entry away; none is no error.
    fn remove(&self) -> io::Result<()>;
    /// Whether the user turned the entry off outside the app (the desktop's settings, Windows' Startup apps): it
    /// reads as off and is never rewritten.
    fn turned_off(&self, text: &str) -> bool;
}

/// The XDG autostart file.
struct DesktopFile(std::path::PathBuf);

impl EntryStore for DesktopFile {
    fn entry(&self, target: &Path) -> String {
        entry(target)
    }

    fn read(&self) -> io::Result<Option<String>> {
        match fs::read_to_string(&self.0) {
            Ok(text) => Ok(Some(text)),
            Err(error) if error.kind() == io::ErrorKind::NotFound => Ok(None),
            Err(error) => Err(error),
        }
    }

    fn write(&self, text: &str) -> io::Result<()> {
        write_atomic(&self.0, text)
    }

    fn remove(&self) -> io::Result<()> {
        match fs::remove_file(&self.0) {
            Err(error) if error.kind() != io::ErrorKind::NotFound => Err(error),
            _ => Ok(()),
        }
    }

    fn turned_off(&self, text: &str) -> bool {
        hidden(text)
    }
}

/// Reads and changes the app's autostart entry.
pub struct AutostartControl<'a> {
    pub host: &'a Host,
}

impl AutostartControl<'_> {
    /// This system's store of the entry; `None` where there is no autostart or nothing to open.
    fn store(&self) -> Option<Box<dyn EntryStore>> {
        self.host.launch_target()?;
        if self.host.linux {
            return Some(Box::new(DesktopFile(self.host.autostart_path()?)));
        }
        #[cfg(windows)]
        if self.host.windows {
            return Some(Box::new(run_key::RunKey::user()));
        }
        None
    }

    /// The entry's state: on when it is there and not turned off.
    pub fn read(&self) -> Autostart {
        let Some(store) = self.store() else {
            return Autostart {
                enabled: false,
                available: false,
            };
        };
        let enabled = store
            .read()
            .ok()
            .flatten()
            .is_some_and(|text| !store.turned_off(&text));
        Autostart {
            enabled,
            available: true,
        }
    }

    /// Writes the entry (on) or takes it away (off).
    pub fn set(&self, enabled: bool) -> AutostartChange {
        let result = match (self.store(), self.host.launch_target()) {
            (Some(store), Some(target)) => {
                if enabled {
                    store.write(&store.entry(&target))
                } else {
                    store.remove()
                }
            }
            _ => Err(io::Error::new(
                io::ErrorKind::Unsupported,
                "there is no autostart on this system",
            )),
        };
        AutostartChange {
            autostart: self.read(),
            error: result.err().map(|error| error.to_string()),
        }
    }

    /// Rewrites an entry that opens another path (an AppImage moved, an app installed elsewhere). Writes nothing
    /// when there is no entry or the user turned it off. Whether it rewrote it.
    pub fn refresh(&self) -> io::Result<bool> {
        let (Some(store), Some(target)) = (self.store(), self.host.launch_target()) else {
            return Ok(false);
        };
        let Some(text) = store.read()? else {
            return Ok(false);
        };
        let expected = store.entry(&target);
        if store.turned_off(&text) || text == expected {
            return Ok(false);
        }
        store.write(&expected)?;
        Ok(true)
    }
}

/// The autostart entry on Windows: a value of the user's `Run` key, `KoeCode`, whose text is the app's command
/// line. Windows' Startup apps (Settings, Task Manager) turn it off in `StartupApproved\Run`, a value of the same
/// name whose first byte is odd when off.
#[cfg(windows)]
mod run_key {
    use std::io;
    use std::path::Path;

    use super::EntryStore;

    /// The value's name in both keys.
    const NAME: &str = "KoeCode";
    /// `ERROR_FILE_NOT_FOUND` as an HRESULT: no such key or value.
    const NOT_FOUND: i32 = 0x8007_0002_u32 as i32;

    pub struct RunKey {
        run: String,
        approved: String,
    }

    impl RunKey {
        /// The user's keys.
        pub fn user() -> RunKey {
            RunKey::at(r"Software\Microsoft\Windows\CurrentVersion")
        }

        /// The `Run` key under `base`, and its `Explorer\StartupApproved\Run` (the tests give their own).
        pub fn at(base: &str) -> RunKey {
            RunKey {
                run: format!(r"{base}\Run"),
                approved: format!(r"{base}\Explorer\StartupApproved\Run"),
            }
        }
    }

    /// A command line that runs `target`: its path in quotes (the path never holds one).
    pub fn command(target: &Path) -> String {
        format!("\"{}\"", target.display())
    }

    /// Removes the value [`NAME`] of the user's key `path`; none, or no key, is no error.
    fn remove_value(path: &str) -> io::Result<()> {
        let key = match windows_registry::CURRENT_USER
            .options()
            .read()
            .write()
            .open(path)
        {
            Ok(key) => key,
            Err(error) if error.code().0 == NOT_FOUND => return Ok(()),
            Err(error) => return Err(io::Error::from(error)),
        };
        match key.remove_value(NAME) {
            Err(error) if error.code().0 != NOT_FOUND => Err(io::Error::from(error)),
            _ => Ok(()),
        }
    }

    impl EntryStore for RunKey {
        fn entry(&self, target: &Path) -> String {
            command(target)
        }

        fn read(&self) -> io::Result<Option<String>> {
            let key = match windows_registry::CURRENT_USER.open(&self.run) {
                Ok(key) => key,
                Err(error) if error.code().0 == NOT_FOUND => return Ok(None),
                Err(error) => return Err(io::Error::from(error)),
            };
            match key.get_string(NAME) {
                Ok(text) => Ok(Some(text)),
                Err(error) if error.code().0 == NOT_FOUND => Ok(None),
                Err(error) => Err(io::Error::from(error)),
            }
        }

        fn write(&self, text: &str) -> io::Result<()> {
            windows_registry::CURRENT_USER
                .create(&self.run)
                .and_then(|key| key.set_string(NAME, text))
                .map_err(io::Error::from)?;
            // Startup apps' mark: without its value the entry is on, as one Windows never saw turned off.
            remove_value(&self.approved)
        }

        fn remove(&self) -> io::Result<()> {
            remove_value(&self.run)
        }

        fn turned_off(&self, _text: &str) -> bool {
            windows_registry::CURRENT_USER
                .open(&self.approved)
                .and_then(|key| key.get_value(NAME))
                .is_ok_and(|state| state.first().is_some_and(|first| first % 2 == 1))
        }
    }

    #[cfg(test)]
    mod tests {
        use super::*;

        #[test]
        fn the_run_value_is_written_read_turned_off_and_removed() {
            let base = format!(r"Software\KoeCodeTest-{}", std::process::id());
            let store = RunKey::at(&base);
            assert_eq!(store.read().unwrap(), None);
            let line = store.entry(Path::new(r"C:\Program Files\KoeCode\koecode.exe"));
            assert_eq!(line, r#""C:\Program Files\KoeCode\koecode.exe""#);
            store.write(&line).unwrap();
            assert_eq!(store.read().unwrap().as_deref(), Some(line.as_str()));
            assert!(!store.turned_off(&line));
            // As Startup apps writes it: 3 is off, 2 on.
            let approved = windows_registry::CURRENT_USER
                .create(&store.approved)
                .unwrap();
            approved
                .set_bytes(NAME, windows_registry::Type::Bytes, &[3, 0, 0, 0])
                .unwrap();
            assert!(store.turned_off(&line));
            approved
                .set_bytes(NAME, windows_registry::Type::Bytes, &[2, 0, 0, 0])
                .unwrap();
            assert!(!store.turned_off(&line));
            // Turned off in Startup apps, then on in the app: the app's word wins, and the mark goes.
            approved
                .set_bytes(NAME, windows_registry::Type::Bytes, &[3, 0, 0, 0])
                .unwrap();
            store.write(&line).unwrap();
            assert!(!store.turned_off(&line));
            assert!(approved.get_value(NAME).is_err());
            store.write(&line).unwrap();
            store.remove().unwrap();
            store.remove().unwrap();
            assert_eq!(store.read().unwrap(), None);
            windows_registry::CURRENT_USER.remove_tree(&base).unwrap();
        }
    }
}

fn write_atomic(path: &Path, text: &str) -> io::Result<()> {
    let dir = path
        .parent()
        .ok_or_else(|| io::Error::new(io::ErrorKind::InvalidInput, "no folder"))?;
    fs::create_dir_all(dir)?;
    let temporary = dir.join(format!(".koecode.desktop.{}.tmp", std::process::id()));
    let result = fs::write(&temporary, text).and_then(|()| fs::rename(&temporary, path));
    if result.is_err() {
        let _ = fs::remove_file(&temporary);
    }
    result
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn exec_quotes_by_the_desktop_entry_spec() {
        assert_eq!(
            exec_word("/usr/bin/koecode-desktop"),
            "\"/usr/bin/koecode-desktop\""
        );
        assert_eq!(
            exec_word("/home/a b/K.AppImage"),
            "\"/home/a b/K.AppImage\""
        );
        assert_eq!(exec_word("/x/100%$"), "\"/x/100%%\\\\$\"");
        assert_eq!(exec_word("/x/a\"b"), "\"/x/a\\\\\"b\"");
    }
}
