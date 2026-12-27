//! The capture's watchdog (Swift's `checkWatchdog`, Android's `AudioCapture`): the clocks of the last frame and of
//! the last frame that was not pure silence, kept by the capture thread, and the verdict, asked for every
//! [`WATCHDOG_INTERVAL_MS`] while the route machine is `capturing` (the adapter's timer).

use std::sync::atomic::{AtomicBool, AtomicI64, Ordering};

/// How often the watchdog is asked while capturing (Swift's period).
pub const WATCHDOG_INTERVAL_MS: i64 = 5_000;
/// No frame for longer than this is a dead capture: `WatchdogTapStale`, and the route machine restarts it.
pub const TAP_STALE_MS: i64 = 5_000;
/// Only zeros for longer than this: a revoked permission (macOS) or a mic muted at the source.
pub const SILENT_MS: i64 = 10_000;

/// What the watchdog found.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum WatchdogVerdict {
    /// Frames arrive and something is heard (or the silence was already signalled).
    Fine,
    /// No frame for more than [`TAP_STALE_MS`]: `AudioRouteEvent.WatchdogTapStale`.
    TapStale,
    /// Only zeros for more than [`SILENT_MS`] and the permission is gone: `AudioRouteEvent.MicPermissionRevoked`.
    PermissionRevoked,
    /// Only zeros for more than [`SILENT_MS`] with the permission: the interface hears
    /// `onHearingSilenceChanged(true)`, once; restarting does not fix a muted mic.
    SilenceBegan,
}

/// The watchdog's clocks. The capture thread notes frames, the voice loop checks; both through `&self`.
#[derive(Debug, Default)]
pub struct CaptureWatchdog {
    last_frame_at_ms: AtomicI64,
    last_audible_at_ms: AtomicI64,
    silence_signaled: AtomicBool,
}

impl CaptureWatchdog {
    pub fn new() -> Self {
        Self::default()
    }

    /// A capture run started at `now_ms`: both clocks start there. True when a signalled silence ends with it (the
    /// interface hears `onHearingSilenceChanged(false)`).
    pub fn started(&self, now_ms: i64) -> bool {
        self.last_frame_at_ms.store(now_ms, Ordering::SeqCst);
        self.last_audible_at_ms.store(now_ms, Ordering::SeqCst);
        self.clear_silence()
    }

    /// Capture thread: `frame` arrived at `now_ms`. A non-zero sample means the mic hears something. True when a
    /// signalled silence ends with it.
    pub fn note_frame(&self, frame: &[i16], now_ms: i64) -> bool {
        self.last_frame_at_ms.store(now_ms, Ordering::SeqCst);
        if frame.iter().any(|&s| s != 0) {
            self.last_audible_at_ms.store(now_ms, Ordering::SeqCst);
            return self.clear_silence();
        }
        false
    }

    /// The verdict at `now_ms`, while capturing. `has_mic_permission` is asked only after [`SILENT_MS`] of zeros.
    pub fn check(&self, now_ms: i64, has_mic_permission: impl FnOnce() -> bool) -> WatchdogVerdict {
        if now_ms - self.last_frame_at_ms.load(Ordering::SeqCst) > TAP_STALE_MS {
            return WatchdogVerdict::TapStale;
        }
        if now_ms - self.last_audible_at_ms.load(Ordering::SeqCst) <= SILENT_MS {
            return WatchdogVerdict::Fine;
        }
        if !has_mic_permission() {
            return WatchdogVerdict::PermissionRevoked;
        }
        if self.silence_signaled.swap(true, Ordering::SeqCst) {
            WatchdogVerdict::Fine
        } else {
            WatchdogVerdict::SilenceBegan
        }
    }

    /// The capture stopped: a signalled silence ends. True when there was one.
    pub fn stopped(&self) -> bool {
        self.clear_silence()
    }

    /// Whether the silence is signalled now.
    pub fn is_silence_signaled(&self) -> bool {
        self.silence_signaled.load(Ordering::SeqCst)
    }

    fn clear_silence(&self) -> bool {
        self.silence_signaled.swap(false, Ordering::SeqCst)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const LOUD: [i16; 4] = [0, 12, -40, 0];
    const ZEROS: [i16; 4] = [0; 4];

    #[test]
    fn frames_that_keep_coming_are_fine() {
        let w = CaptureWatchdog::new();
        w.started(1_000);
        for t in (1_032..=20_000).step_by(32) {
            w.note_frame(&LOUD, t);
        }
        assert_eq!(
            WatchdogVerdict::Fine,
            w.check(20_000, || panic!("not asked"))
        );
    }

    #[test]
    fn no_frame_for_more_than_five_seconds_is_a_stale_tap() {
        let w = CaptureWatchdog::new();
        w.started(1_000);
        w.note_frame(&LOUD, 2_000);
        assert_eq!(WatchdogVerdict::Fine, w.check(7_000, || true));
        assert_eq!(WatchdogVerdict::TapStale, w.check(7_001, || true));
    }

    #[test]
    fn ten_seconds_of_zeros_with_the_permission_signal_the_silence_once() {
        let w = CaptureWatchdog::new();
        w.started(0);
        for t in (32..=10_032).step_by(32) {
            w.note_frame(&ZEROS, t);
        }
        assert_eq!(WatchdogVerdict::Fine, w.check(10_000, || true));
        assert_eq!(WatchdogVerdict::SilenceBegan, w.check(10_032, || true));
        assert!(w.is_silence_signaled());
        assert_eq!(WatchdogVerdict::Fine, w.check(10_032, || true));
        // The mic hears something again: the silence ends, once.
        assert!(w.note_frame(&LOUD, 10_064));
        assert!(!w.note_frame(&LOUD, 10_096));
        assert!(!w.is_silence_signaled());
    }

    #[test]
    fn ten_seconds_of_zeros_without_the_permission_is_a_revoked_permission() {
        let w = CaptureWatchdog::new();
        w.started(0);
        w.note_frame(&ZEROS, 10_001);
        assert_eq!(
            WatchdogVerdict::PermissionRevoked,
            w.check(10_001, || false)
        );
        assert!(!w.is_silence_signaled());
    }

    #[test]
    fn a_new_run_or_a_stop_ends_the_signalled_silence() {
        let w = CaptureWatchdog::new();
        w.started(0);
        w.note_frame(&ZEROS, 10_500);
        assert_eq!(WatchdogVerdict::SilenceBegan, w.check(10_500, || true));
        assert!(w.stopped());
        assert!(!w.stopped());
        w.note_frame(&ZEROS, 21_000);
        assert_eq!(WatchdogVerdict::SilenceBegan, w.check(21_000, || true));
        assert!(w.started(21_100));
        assert_eq!(WatchdogVerdict::Fine, w.check(21_200, || true));
    }
}
