//! Starting the system's programs from the app: never with a console window, and the engine detached from the app.
//!
//! On Windows a program of the console subsystem (the engine, `schtasks`, `git`) that a GUI app starts gets a new
//! console, and with it a window (Windows Terminal's, on Windows 11). [`without_console`] starts it with a console
//! that has no window (`CREATE_NO_WINDOW`), which its own console programs share. [`detached`] does that too and makes
//! the program independent of the app: its own process group (no Ctrl+C or SIGHUP of the app's) and, when the app
//! runs inside a job that lets its processes leave it, out of that job, so closing the job (the app's launcher
//! ending) does not end the engine. Elsewhere [`without_console`] changes nothing, and [`detached`] is a process
//! group of its own.

use std::process::Command;

/// `command` starts without a console window (Windows); elsewhere unchanged.
pub fn without_console(command: &mut Command) -> &mut Command {
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt as _;
        command.creation_flags(windows::CREATE_NO_WINDOW);
    }
    command
}

/// `command` starts detached from the app: a process group of its own, without a console window, and out of the
/// app's job when the job lets it ([`breakaway_allowed`]).
pub fn detached(command: &mut Command) -> &mut Command {
    #[cfg(unix)]
    {
        use std::os::unix::process::CommandExt as _;
        command.process_group(0);
    }
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt as _;
        let mut flags = windows::CREATE_NO_WINDOW | windows::CREATE_NEW_PROCESS_GROUP;
        if breakaway_allowed() {
            flags |= windows::CREATE_BREAKAWAY_FROM_JOB;
        }
        command.creation_flags(flags);
    }
    command
}

/// Whether this process is in a job whose processes may start one outside it (`JOB_OBJECT_LIMIT_BREAKAWAY_OK`).
/// Outside a job, or in one that forbids it, `false`: asking to leave a job that forbids it makes the start fail.
#[cfg(windows)]
pub fn breakaway_allowed() -> bool {
    windows::breakaway_allowed()
}

#[cfg(windows)]
mod windows {
    use windows_sys::Win32::System::JobObjects::{
        IsProcessInJob, JobObjectExtendedLimitInformation, QueryInformationJobObject,
        JOBOBJECT_EXTENDED_LIMIT_INFORMATION, JOB_OBJECT_LIMIT_BREAKAWAY_OK,
    };
    use windows_sys::Win32::System::Threading::GetCurrentProcess;

    pub use windows_sys::Win32::System::Threading::{
        CREATE_BREAKAWAY_FROM_JOB, CREATE_NEW_PROCESS_GROUP, CREATE_NO_WINDOW,
    };

    pub fn breakaway_allowed() -> bool {
        let mut in_job = 0;
        // SAFETY: the pseudo handle of this process; no job given: any job.
        if unsafe { IsProcessInJob(GetCurrentProcess(), std::ptr::null_mut(), &mut in_job) } == 0
            || in_job == 0
        {
            return false;
        }
        // SAFETY: a null job is this process's own; the structure is the size given.
        let mut limits: JOBOBJECT_EXTENDED_LIMIT_INFORMATION = unsafe { std::mem::zeroed() };
        let read = unsafe {
            QueryInformationJobObject(
                std::ptr::null_mut(),
                JobObjectExtendedLimitInformation,
                (&mut limits as *mut JOBOBJECT_EXTENDED_LIMIT_INFORMATION).cast(),
                std::mem::size_of::<JOBOBJECT_EXTENDED_LIMIT_INFORMATION>() as u32,
                std::ptr::null_mut(),
            )
        };
        read != 0 && limits.BasicLimitInformation.LimitFlags & JOB_OBJECT_LIMIT_BREAKAWAY_OK != 0
    }
}

#[cfg(all(test, windows))]
mod tests {
    use super::*;

    /// The test runs in no job, or in one (a CI runner's) whose rule is read, never guessed: starting a program
    /// detached works either way.
    #[test]
    fn a_detached_program_starts_in_or_out_of_a_job() {
        let mut command = Command::new("cmd");
        command.args(["/C", "exit 7"]);
        let status = detached(&mut command).status().unwrap();
        assert_eq!(status.code(), Some(7));
    }
}
