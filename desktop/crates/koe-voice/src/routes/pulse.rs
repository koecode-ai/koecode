//! PulseAudio and pipewire-pulse expose the owning sink even when ALSA only sees "default".

use std::future::Future;
use std::net::Shutdown;
use std::os::unix::net::UnixStream;
use std::time::Duration;

use async_io::{block_on, Async, Timer};
use futures_lite::future;
use pulseaudio::{
    protocol::{SourceInfo, DEFAULT_SOURCE},
    Client,
};

// Keep a stalled local server from holding up capture or the one-second device poll.
const TIMEOUT: Duration = Duration::from_millis(200);

pub(super) fn default_is_monitor() -> bool {
    default_source().is_some_and(|source| is_monitor(&source))
}

fn is_monitor(source: &SourceInfo) -> bool {
    source.monitor_of_sink_index.is_some()
}

fn default_source() -> Option<SourceInfo> {
    let path = pulseaudio::socket_path_from_env()?;
    let socket = bounded(Async::<UnixStream>::connect(path))?
        .ok()?
        .into_inner()
        .ok()?;
    // Client::new_unix authenticates synchronously before starting its reactor.
    socket.set_nonblocking(false).ok()?;
    socket.set_read_timeout(Some(TIMEOUT)).ok()?;
    socket.set_write_timeout(Some(TIMEOUT)).ok()?;
    let cookie = pulseaudio::cookie_path_from_env().and_then(|path| std::fs::read(path).ok());
    let client = Client::new_unix(c"KoeCode", socket.try_clone().ok()?, cookie).ok()?;
    let result = bounded(client.source_info_by_name(DEFAULT_SOURCE.to_owned()));
    // Wake the client's reactor even when a reply never arrived.
    let _ = socket.shutdown(Shutdown::Both);
    result?.ok()
}

fn bounded<T>(request: impl Future<Output = T>) -> Option<T> {
    block_on(future::or(async { Some(request.await) }, async {
        Timer::after(TIMEOUT).await;
        None
    }))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_a_source_with_an_owning_sink_is_a_monitor() {
        let mut source = SourceInfo {
            name: c"monitor".to_owned(),
            ..Default::default()
        };
        assert!(!is_monitor(&source));
        source.name = c"speakers".to_owned();
        source.monitor_of_sink_index = Some(0);
        assert!(is_monitor(&source));
    }
}
