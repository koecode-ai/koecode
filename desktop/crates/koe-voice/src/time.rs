//! The voice clock (`core:voice` `time/MonotonicClock`), injected so the tests drive it
//! ([`crate::testing::FakeClock`]).

use std::sync::OnceLock;
use std::time::Instant;

/// Monotonic milliseconds: an instant of it is only comparable with another of the same clock, never a time of day.
/// The pure pieces never read it on their own when the caller can pass the time (`*_at` methods).
pub trait MonotonicClock: Send + Sync {
    fn now_ms(&self) -> i64;
}

/// The process' monotonic clock: milliseconds since its first reading.
#[derive(Clone, Copy, Debug, Default)]
pub struct SystemClock;

static ORIGIN: OnceLock<Instant> = OnceLock::new();

impl MonotonicClock for SystemClock {
    fn now_ms(&self) -> i64 {
        let origin = ORIGIN.get_or_init(Instant::now);
        i64::try_from(origin.elapsed().as_millis()).unwrap_or(i64::MAX)
    }
}

/// The same clock as [`SystemClock`], in nanoseconds (Kotlin's `System.nanoTime`): the outputs compare it with the
/// instants the audio device reports.
pub fn monotonic_nanos() -> i64 {
    let origin = ORIGIN.get_or_init(Instant::now);
    i64::try_from(origin.elapsed().as_nanos()).unwrap_or(i64::MAX)
}

/// Runs work elsewhere (Kotlin's `java.util.concurrent.Executor`): the TTS synthesis worker, the voice loop.
pub trait Executor: Send + Sync {
    fn execute(&self, task: Box<dyn FnOnce() + Send>);
}

/// An [`Executor`] that runs each task on a thread of its own, one at a time and in order (a single worker).
pub struct ThreadExecutor {
    sender: std::sync::Mutex<std::sync::mpsc::Sender<Box<dyn FnOnce() + Send>>>,
}

impl ThreadExecutor {
    /// Starts the worker thread, named `name`; it ends when the executor is dropped.
    pub fn new(name: &str) -> std::io::Result<Self> {
        let (sender, receiver) = std::sync::mpsc::channel::<Box<dyn FnOnce() + Send>>();
        std::thread::Builder::new()
            .name(name.to_string())
            .spawn(move || {
                for task in receiver {
                    task();
                }
            })?;
        Ok(Self {
            sender: std::sync::Mutex::new(sender),
        })
    }
}

impl Executor for ThreadExecutor {
    fn execute(&self, task: Box<dyn FnOnce() + Send>) {
        // The worker only goes away with the executor, so a send never fails while `self` lives.
        let _ = self
            .sender
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .send(task);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_system_clock_never_goes_back() {
        let a = SystemClock.now_ms();
        let b = SystemClock.now_ms();
        assert!(a >= 0 && b >= a);
    }

    #[test]
    fn the_thread_executor_runs_in_order() {
        let executor = ThreadExecutor::new("koe-voice-test").unwrap();
        let (tx, rx) = std::sync::mpsc::channel();
        for i in 0..5 {
            let tx = tx.clone();
            executor.execute(Box::new(move || tx.send(i).unwrap()));
        }
        let got: Vec<i32> = (0..5)
            .map(|_| rx.recv_timeout(std::time::Duration::from_secs(5)).unwrap())
            .collect();
        assert_eq!(vec![0, 1, 2, 3, 4], got);
    }
}
