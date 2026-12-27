//! What a proxy knows of its one page: the last refusal of each loopback port, which gives the cause when the main
//! frame does not load. Recorded by the proxy itself; it depends on no time and on nothing the page sends.

use std::collections::HashMap;

/// Why a loopback target of the page was refused, for the page's error when its main frame does not load. Taken
/// from the refusal itself (the engine's status or the proxy's own limit), never from a text.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum RefusalCause {
    /// The engine does not serve that port: nothing of the user listens there, below 1024, the engine's own or
    /// another user's (the engine's `403` or `502`).
    PortNotServed,
    /// Too many connections: the engine's `429` or `503`, or the proxy's own [`MAX_CONNECTIONS`](crate::MAX_CONNECTIONS).
    TooManyConnections,
    /// Any other failure: the engine's connection is not open, its tunnels have no way there, it closed without an
    /// answer (a device it does not let in now) or answered another status.
    EngineOffline,
}

/// The last outcome of each loopback port, and the last time the proxy had no place, each with its order.
#[derive(Debug, Default)]
pub(crate) struct Refusals {
    order: u64,
    /// For each port, when its last tunnel opened (`None`) or was refused (and why).
    ports: HashMap<u16, (u64, Option<RefusalCause>)>,
    /// When a connection last got the proxy's `503` (its port unknown: its head was never read).
    full: Option<u64>,
}

impl Refusals {
    fn next(&mut self) -> u64 {
        self.order += 1;
        self.order
    }

    /// A tunnel to `port` opened: the port's earlier refusals no longer say anything.
    pub fn opened(&mut self, port: u16) {
        let order = self.next();
        self.ports.insert(port, (order, None));
    }

    pub fn refused(&mut self, port: u16, cause: RefusalCause) {
        let order = self.next();
        self.ports.insert(port, (order, Some(cause)));
    }

    /// A connection got no place.
    pub fn full(&mut self) {
        self.full = Some(self.next());
    }

    /// The cause of the last refusal that concerns `port`: its own last refusal, or the proxy's `503` if one came
    /// after anything else about the port. `None` when the port's last tunnel opened after both.
    pub fn cause(&self, port: u16) -> Option<RefusalCause> {
        let (order, own) = self.ports.get(&port).copied().unwrap_or((0, None));
        match self.full {
            Some(full) if full > order => Some(RefusalCause::TooManyConnections),
            _ => own,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_cause_is_the_last_word_about_the_port() {
        let mut r = Refusals::default();
        assert_eq!(None, r.cause(5173));
        r.refused(5173, RefusalCause::PortNotServed);
        r.refused(4000, RefusalCause::EngineOffline);
        assert_eq!(Some(RefusalCause::PortNotServed), r.cause(5173));
        assert_eq!(Some(RefusalCause::EngineOffline), r.cause(4000));
        r.opened(5173);
        assert_eq!(None, r.cause(5173));
        r.full();
        assert_eq!(Some(RefusalCause::TooManyConnections), r.cause(5173));
        assert_eq!(Some(RefusalCause::TooManyConnections), r.cause(4000));
        assert_eq!(Some(RefusalCause::TooManyConnections), r.cause(1));
        r.opened(5173);
        r.refused(4000, RefusalCause::PortNotServed);
        assert_eq!(None, r.cause(5173));
        assert_eq!(Some(RefusalCause::PortNotServed), r.cause(4000));
        assert_eq!(Some(RefusalCause::TooManyConnections), r.cause(1));
    }
}
