//! The engine's version, and the stable copy of the engine the service runs.
//!
//! With the AppImage the engine the app carries is inside the AppImage's mount, which goes away when the app
//! closes. On Windows the installer cannot write over a `koecode.exe` that runs. So the service runs a copy instead
//! (`~/.local/lib/koecode/` with the AppImage, `%LOCALAPPDATA%\KoeCode\engine\bin\` on Windows): made on the first
//! start, and again whenever the app's engine is of another version. The copy is written next to its place and
//! renamed over it, so a running engine keeps its old file and a copy cut halfway never takes its place.
//!
//! Windows refuses a rename over a program that runs, but lets the program's own file be renamed: the running copy
//! is first renamed aside (a `.<name>.<pid>.old` file beside it), and removed once nothing runs it, on that start or
//! a later one.

use std::fs;
use std::io::{self, Write as _};
use std::path::{Path, PathBuf};

use crate::runner::{Invocation, Runner};

/// The version in the first line of `koecode version`: `koecode <version> (…)`.
pub fn parse_version_output(output: &str) -> Option<String> {
    let line = output.lines().next()?;
    let mut words = line.split_whitespace();
    if words.next()? != "koecode" {
        return None;
    }
    words.next().map(str::to_owned)
}

/// The version of the engine at `binary` (`<binary> version`), or `None` when it cannot run or does not say. The
/// first line comes before anything that can fail, so it is read whatever the exit status.
pub fn engine_version(runner: &dyn Runner, binary: &Path) -> Option<String> {
    let output = runner.run(&Invocation::new(binary).arg("version")).ok()?;
    parse_version_output(&output.stdout)
}

/// What [`ensure_stable_copy`] did.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum CopyOutcome {
    /// The copy was already of the same version: untouched.
    Current,
    /// The copy was made, or replaced (`previous`: the version it had, when it had one that could be read).
    Copied { previous: Option<String> },
}

/// Why the stable copy could not be made.
#[derive(Debug, thiserror::Error)]
pub enum CopyError {
    #[error("the engine's binary is not at {0}")]
    SourceMissing(PathBuf),
    #[error("the engine's copy could not be written to {path}: {source}")]
    Write {
        path: PathBuf,
        #[source]
        source: io::Error,
    },
}

/// Makes `target` a copy of the engine at `source` when it is missing or of another version.
pub fn ensure_stable_copy(
    runner: &dyn Runner,
    source: &Path,
    target: &Path,
) -> Result<CopyOutcome, CopyError> {
    if !source.is_file() {
        return Err(CopyError::SourceMissing(source.to_path_buf()));
    }
    remove_retired(target);
    let previous = if target.is_file() {
        engine_version(runner, target)
    } else {
        None
    };
    if let Some(previous) = &previous {
        // A source whose version cannot be read is copied: the copy must be the app's engine.
        if engine_version(runner, source).as_deref() == Some(previous.as_str()) {
            return Ok(CopyOutcome::Current);
        }
    }
    replace_file(source, target).map_err(|source| CopyError::Write {
        path: target.to_path_buf(),
        source,
    })?;
    Ok(CopyOutcome::Copied { previous })
}

/// Copies `source` to a new file next to `target`, executable and on disk, and renames it over `target`. A
/// failure leaves `target` as it was and no temporary file behind.
fn replace_file(source: &Path, target: &Path) -> io::Result<()> {
    let dir = target
        .parent()
        .ok_or_else(|| io::Error::new(io::ErrorKind::InvalidInput, "no folder"))?;
    create_private_dir(dir)?;
    let name = target
        .file_name()
        .map(|name| name.to_string_lossy().into_owned())
        .unwrap_or_default();
    let temporary = dir.join(format!(".{name}.{}.tmp", std::process::id()));
    let result = (|| {
        let mut input = fs::File::open(source)?;
        let mut output = fs::File::create(&temporary)?;
        io::copy(&mut input, &mut output)?;
        output.flush()?;
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt as _;
            output.set_permissions(fs::Permissions::from_mode(0o755))?;
        }
        output.sync_all()?;
        drop(output);
        put_in_place(
            &temporary,
            target,
            &dir.join(format!(".{name}.{}.old", std::process::id())),
        )?;
        // The rename itself reaches the disk with the folder.
        if let Ok(folder) = fs::File::open(dir) {
            let _ = folder.sync_all();
        }
        Ok(())
    })();
    if result.is_err() {
        let _ = fs::remove_file(&temporary);
    }
    result
}

/// Renames `temporary` to `target`. On Windows a `target` that runs cannot be renamed over: it is renamed to
/// `retired` first (and back if the second rename fails), and removed when nothing runs it any more.
fn put_in_place(temporary: &Path, target: &Path, retired: &Path) -> io::Result<()> {
    if !cfg!(windows) || !target.exists() {
        return fs::rename(temporary, target);
    }
    fs::rename(target, retired)?;
    if let Err(error) = fs::rename(temporary, target) {
        let _ = fs::rename(retired, target);
        return Err(error);
    }
    // The engine that runs it keeps it until it ends: a later start removes it.
    let _ = fs::remove_file(retired);
    Ok(())
}

/// Removes the copies retired beside `target` that nothing runs any more (`.<name>.<pid>.old`).
fn remove_retired(target: &Path) {
    let (Some(dir), Some(name)) = (target.parent(), target.file_name()) else {
        return;
    };
    let prefix = format!(".{}.", name.to_string_lossy());
    let Ok(entries) = fs::read_dir(dir) else {
        return;
    };
    for entry in entries.flatten() {
        let file = entry.file_name();
        let file = file.to_string_lossy();
        if file.starts_with(&prefix) && file.ends_with(".old") {
            // One that still runs stays until the next start.
            let _ = fs::remove_file(entry.path());
        }
    }
}

fn create_private_dir(dir: &Path) -> io::Result<()> {
    #[cfg(unix)]
    {
        use std::os::unix::fs::DirBuilderExt as _;
        fs::DirBuilder::new()
            .recursive(true)
            .mode(0o755)
            .create(dir)
    }
    #[cfg(not(unix))]
    {
        fs::create_dir_all(dir)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_version_is_the_second_word_of_the_first_line() {
        assert_eq!(
            parse_version_output("koecode 0.9.1 (linux/arm64, protocol 5 (min 5))\nengine_id x\n"),
            Some("0.9.1".to_owned())
        );
        assert_eq!(parse_version_output("koecode\n"), None);
        assert_eq!(parse_version_output("other 1.0\n"), None);
        assert_eq!(parse_version_output(""), None);
    }

    /// Windows refuses a rename over a program that runs: the running copy is renamed aside, the new one takes its
    /// place, and the retired one is removed by a later start once nothing runs it.
    #[cfg(windows)]
    #[test]
    fn a_running_copy_is_renamed_aside_and_replaced() {
        use crate::runner::RunOutput;

        /// The copy in place is always of the old version, the app's engine of the new one.
        struct Versions {
            target: std::path::PathBuf,
        }
        impl Runner for Versions {
            fn run(&self, invocation: &Invocation) -> io::Result<RunOutput> {
                let version = if Path::new(&invocation.program) == self.target {
                    "1.0.0"
                } else {
                    "2.0.0"
                };
                Ok(RunOutput {
                    success: true,
                    code: Some(0),
                    stdout: format!("koecode {version} (windows/amd64)\n"),
                    stderr: String::new(),
                })
            }
            fn exists(&self, _: &str) -> bool {
                false
            }
            fn engine_pid(&self, _: &Path) -> Option<u32> {
                None
            }
        }
        fn retired(dir: &Path) -> Vec<String> {
            fs::read_dir(dir)
                .unwrap()
                .map(|entry| entry.unwrap().file_name().to_string_lossy().into_owned())
                .filter(|name| name.ends_with(".old"))
                .collect()
        }

        let system =
            std::path::PathBuf::from(std::env::var_os("SystemRoot").unwrap()).join("System32");
        let root = tempfile::tempdir().unwrap();
        let dir = root.path().join("bin");
        let target = dir.join("koecode.exe");
        fs::create_dir_all(&dir).unwrap();
        fs::copy(system.join("PING.EXE"), &target).unwrap();
        let source = root.path().join("app-koecode.exe");
        fs::copy(system.join("findstr.exe"), &source).unwrap();
        let mut running = std::process::Command::new(&target)
            .args(["-n", "60", "127.0.0.1"])
            .stdout(std::process::Stdio::null())
            .spawn()
            .unwrap();
        let runner = Versions {
            target: target.clone(),
        };

        let outcome = ensure_stable_copy(&runner, &source, &target);
        assert_eq!(
            outcome.unwrap(),
            CopyOutcome::Copied {
                previous: Some("1.0.0".to_owned())
            }
        );
        assert_eq!(fs::read(&target).unwrap(), fs::read(&source).unwrap());
        assert_eq!(retired(&dir).len(), 1, "the running copy waits beside it");

        running.kill().unwrap();
        running.wait().unwrap();
        ensure_stable_copy(&runner, &source, &target).unwrap();
        assert!(retired(&dir).is_empty(), "{:?}", retired(&dir));
        assert_eq!(fs::read(&target).unwrap(), fs::read(&source).unwrap());
    }
}
