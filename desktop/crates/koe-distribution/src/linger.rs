//! «Mantener el motor con la sesión cerrada»: the user's linger (`loginctl enable-linger` / `disable-linger`).
//!
//! The switch always shows the system's real state: it is read back after every change, and a change the system
//! refuses (polkit's policy, no `loginctl`) leaves it as it was, with the reason.

use serde::Serialize;

use crate::host::Host;
use crate::runner::{Invocation, Runner};

/// Why linger cannot be changed here.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum LingerUnavailable {
    /// No systemd user manager: there is no unit to keep running.
    NoSystemd,
    /// Not Linux.
    UnsupportedSystem,
}

/// The user's linger as the system tells it.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Linger {
    pub enabled: bool,
    /// Present when it cannot be changed here.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub unavailable: Option<LingerUnavailable>,
}

/// The state after a change, and why it failed when it did (in English, for the log and as the detail).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct LingerChange {
    pub linger: Linger,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub error: Option<String>,
}

/// Reads and changes the user's linger.
pub struct LingerControl<'a> {
    pub host: &'a Host,
    pub runner: &'a dyn Runner,
    /// Whether there is a systemd user manager ([`crate::ServiceLauncher::systemd_available`]).
    pub systemd: bool,
}

impl LingerControl<'_> {
    fn user(&self) -> Option<String> {
        if let Some(user) = &self.host.user {
            return Some(user.clone());
        }
        let output = self.runner.run(&Invocation::new("id").arg("-un")).ok()?;
        let user = output.stdout.trim().to_owned();
        (output.success && !user.is_empty()).then_some(user)
    }

    fn unavailable(&self) -> Option<LingerUnavailable> {
        if !self.host.linux {
            Some(LingerUnavailable::UnsupportedSystem)
        } else if !self.systemd || !self.runner.exists("loginctl") {
            Some(LingerUnavailable::NoSystemd)
        } else {
            None
        }
    }

    /// The state now. `loginctl show-user` fails for a user without a session and without linger: that is off.
    pub fn read(&self) -> Linger {
        let unavailable = self.unavailable();
        let enabled = unavailable.is_none()
            && self.user().is_some_and(|user| {
                self.runner
                    .run(&Invocation::new("loginctl").args([
                        "show-user",
                        user.as_str(),
                        "-p",
                        "Linger",
                        "--value",
                    ]))
                    .is_ok_and(|output| {
                        output.success
                            && output.stdout.trim().trim_start_matches("Linger=") == "yes"
                    })
            });
        Linger {
            enabled,
            unavailable,
        }
    }

    /// Turns linger on or off, and answers the state the system has afterwards.
    pub fn set(&self, enabled: bool) -> LingerChange {
        if let Some(reason) = self.unavailable() {
            return LingerChange {
                linger: Linger {
                    enabled: false,
                    unavailable: Some(reason),
                },
                error: Some("linger is not available on this system".to_owned()),
            };
        }
        let Some(user) = self.user() else {
            return LingerChange {
                linger: self.read(),
                error: Some("the user's name is not known".to_owned()),
            };
        };
        let verb = if enabled {
            "enable-linger"
        } else {
            "disable-linger"
        };
        let result = self
            .runner
            .run(&Invocation::new("loginctl").args([verb, user.as_str()]));
        let linger = self.read();
        let error = match result {
            Err(error) => Some(format!("loginctl {verb}: {error}")),
            Ok(output) if !output.success => {
                let detail = output.detail();
                Some(if detail.is_empty() {
                    format!("loginctl {verb} failed")
                } else {
                    detail
                })
            }
            Ok(_) if linger.enabled != enabled => {
                Some(format!("loginctl {verb} did not change the user's linger"))
            }
            Ok(_) => None,
        };
        LingerChange { linger, error }
    }
}
