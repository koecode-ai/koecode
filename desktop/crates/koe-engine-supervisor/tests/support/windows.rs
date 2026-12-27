//! The Windows calls that the engine's double (`fake_engine.rs`) and the supervisor's tests both make: the processes
//! running now and a process opened by its pid. Each includes this file as a module of its own.

use std::io;

use windows_sys::Win32::Foundation::{CloseHandle, HANDLE, INVALID_HANDLE_VALUE};
use windows_sys::Win32::System::Diagnostics::ToolHelp::{
    CreateToolhelp32Snapshot, Process32FirstW, Process32NextW, PROCESSENTRY32W, TH32CS_SNAPPROCESS,
};
use windows_sys::Win32::System::Threading::{
    OpenProcess, WaitForSingleObject, PROCESS_ACCESS_RIGHTS,
};

/// An open handle, closed when dropped.
pub struct Handle(pub HANDLE);

impl Drop for Handle {
    fn drop(&mut self) {
        // SAFETY: the handle is open and owned here.
        unsafe { CloseHandle(self.0) };
    }
}

impl Handle {
    /// Waits until the object is signaled (a process: it has ended), `milliseconds` at most (`INFINITE`: no limit).
    pub fn wait(&self, milliseconds: u32) {
        // SAFETY: the handle is open; one without SYNCHRONIZE access fails the call, which returns at once.
        unsafe { WaitForSingleObject(self.0, milliseconds) };
    }
}

// SAFETY: a kernel object's handle may be used and closed from any thread.
unsafe impl Send for Handle {}

/// The processes running now (a ToolHelp snapshot): each one's pid (`th32ProcessID`), the pid of the process that
/// started it (`th32ParentProcessID`, which may have ended since and its pid be another's now) and its executable's
/// file name (`szExeFile`, NUL-terminated).
pub fn processes() -> Vec<PROCESSENTRY32W> {
    // SAFETY: plain call; failure is INVALID_HANDLE_VALUE.
    let snapshot = unsafe { CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0) };
    assert!(
        snapshot != INVALID_HANDLE_VALUE,
        "the processes' snapshot: {}",
        io::Error::last_os_error()
    );
    let snapshot = Handle(snapshot);
    let mut list = Vec::new();
    // SAFETY: a plain structure of integers and an array, all zero is valid; its size is set as the call requires.
    let mut entry: PROCESSENTRY32W = unsafe { std::mem::zeroed() };
    entry.dwSize = std::mem::size_of::<PROCESSENTRY32W>() as u32;
    // SAFETY: `snapshot` is open and `entry` has its size set; each call overwrites it.
    let mut more = unsafe { Process32FirstW(snapshot.0, &mut entry) } != 0;
    while more {
        list.push(entry);
        more = unsafe { Process32NextW(snapshot.0, &mut entry) } != 0;
    }
    list
}

/// The process `pid`, open with `access`; `None` when there is none (or it may not be opened so).
pub fn open(pid: u32, access: PROCESS_ACCESS_RIGHTS) -> Option<Handle> {
    // SAFETY: plain call; a null handle is an error.
    let process = unsafe { OpenProcess(access, 0, pid) };
    (!process.is_null()).then_some(Handle(process))
}
