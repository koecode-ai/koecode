//! Linger («Mantener el motor con la sesión cerrada») and the autostart entry («Iniciar con el sistema»), against a
//! machine's double: the state is always the system's, read back; a refused change stays as it was with its reason.
//!
//! The double is a Unix machine (a Unix socket, the files' modes): Windows' autostart is tested in
//! `autostart::run_key`, and its engine service comes with the engine's own.

#![cfg(unix)]

mod support;

use std::path::PathBuf;

use koe_distribution::autostart::entry;
use koe_distribution::{AutostartControl, Host, LingerControl, LingerUnavailable, Package};
use support::{FakeSystem, Machine};

fn host(machine: &Machine) -> Host {
    machine.host(
        Package::Installed,
        &PathBuf::from("/usr/bin/koecode-desktop"),
    )
}

#[test]
fn linger_follows_the_switch_and_is_read_back() {
    let machine = Machine::new();
    let host = host(&machine);
    let system = FakeSystem::new(&machine.home());
    let linger = LingerControl {
        host: &host,
        runner: system.as_ref(),
        systemd: true,
    };
    assert!(!linger.read().enabled);
    assert_eq!(linger.read().unavailable, None);

    let change = linger.set(true);
    assert_eq!(change.error, None);
    assert!(change.linger.enabled);
    assert!(*system.linger.lock().unwrap());
    assert_eq!(
        system.commands(),
        vec![vec!["loginctl", "enable-linger", "ana"]]
    );
    // Opening Settings again reads the system.
    assert!(linger.read().enabled);

    let change = linger.set(false);
    assert_eq!(change.error, None);
    assert!(!change.linger.enabled);
    assert_eq!(
        serde_json::to_value(&change).unwrap(),
        serde_json::json!({ "linger": { "enabled": false } })
    );
}

#[test]
fn a_refused_linger_change_goes_back_with_its_reason() {
    let machine = Machine::new();
    let host = host(&machine);
    let system = FakeSystem::with(&machine.home(), |s| {
        s.linger_refused = Some("Could not enable linger: Access denied".to_owned());
    });
    let linger = LingerControl {
        host: &host,
        runner: system.as_ref(),
        systemd: true,
    };
    let change = linger.set(true);
    assert!(!change.linger.enabled);
    assert_eq!(
        change.error.as_deref(),
        Some("Could not enable linger: Access denied")
    );
}

#[test]
fn without_systemd_linger_is_unavailable_with_its_reason() {
    let machine = Machine::new();
    let host = host(&machine);
    let system = FakeSystem::with(&machine.home(), |s| s.systemd = false);
    let linger = LingerControl {
        host: &host,
        runner: system.as_ref(),
        systemd: false,
    };
    let state = linger.read();
    assert!(!state.enabled);
    assert_eq!(state.unavailable, Some(LingerUnavailable::NoSystemd));
    assert_eq!(
        serde_json::to_value(&state).unwrap(),
        serde_json::json!({ "enabled": false, "unavailable": "no_systemd" })
    );
    assert!(linger.set(true).error.is_some());
    assert!(system.commands().is_empty());

    let mac = Host {
        linux: false,
        ..host.clone()
    };
    let linger = LingerControl {
        host: &mac,
        runner: system.as_ref(),
        systemd: false,
    };
    assert_eq!(
        linger.read().unavailable,
        Some(LingerUnavailable::UnsupportedSystem)
    );
}

#[test]
fn autostart_writes_and_removes_the_entry_of_the_installed_app() {
    let machine = Machine::new();
    let host = host(&machine);
    let autostart = AutostartControl { host: &host };
    assert!(!autostart.read().enabled);
    assert!(autostart.read().available);

    let change = autostart.set(true);
    assert_eq!(change.error, None);
    assert!(change.autostart.enabled);
    let path = machine.home().join(".config/autostart/koecode.desktop");
    let text = std::fs::read_to_string(&path).unwrap();
    assert!(text.starts_with("[Desktop Entry]\nType=Application\n"));
    assert!(
        text.contains("\nExec=\"/usr/bin/koecode-desktop\"\n"),
        "{text}"
    );

    let change = autostart.set(false);
    assert!(!change.autostart.enabled);
    assert!(!path.exists());
    // Turning off what is already off is no error.
    assert_eq!(autostart.set(false).error, None);
}

#[test]
fn the_appimages_entry_opens_the_appimage_file_and_follows_it_when_it_moves() {
    let machine = Machine::new();
    let mount = PathBuf::from("/tmp/.mount_koecodABC");
    let at = |file: &str| {
        machine.host(
            Package::AppImage {
                file: machine.home().join(file),
                mount: Some(mount.clone()),
            },
            &mount.join("usr/bin/koecode-desktop"),
        )
    };
    let first = at("Downloads/KoeCode.AppImage");
    AutostartControl { host: &first }.set(true);
    let path = machine.home().join(".config/autostart/koecode.desktop");
    let text = std::fs::read_to_string(&path).unwrap();
    assert!(text.contains(&format!(
        "Exec=\"{}/Downloads/KoeCode.AppImage\"",
        machine.home().display()
    )));
    assert!(!text.contains(".mount_"));

    // Same place: nothing to do.
    assert!(!AutostartControl { host: &first }.refresh().unwrap());
    // Moved: the entry is written again for the new path.
    let moved = at("Apps/KoeCode.AppImage");
    assert!(AutostartControl { host: &moved }.refresh().unwrap());
    assert_eq!(
        std::fs::read_to_string(&path).unwrap(),
        entry(&machine.home().join("Apps/KoeCode.AppImage"))
    );
}

#[test]
fn refresh_does_not_turn_on_what_the_user_turned_off() {
    let machine = Machine::new();
    let host = host(&machine);
    let autostart = AutostartControl { host: &host };
    // No entry: refresh writes nothing.
    assert!(!autostart.refresh().unwrap());
    assert!(!machine
        .home()
        .join(".config/autostart/koecode.desktop")
        .exists());
    // An entry the desktop's settings hid stays as it is, and reads as off.
    let path = machine.home().join(".config/autostart/koecode.desktop");
    std::fs::create_dir_all(path.parent().unwrap()).unwrap();
    std::fs::write(&path, "[Desktop Entry]\nExec=/old/path\nHidden=true\n").unwrap();
    assert!(!autostart.refresh().unwrap());
    assert!(!autostart.read().enabled);
}

#[test]
fn xdg_config_home_moves_the_entry_and_another_system_has_none() {
    let machine = Machine::new();
    let config = machine.home().join("cfg");
    let host = Host {
        config_home: Some(config.clone()),
        ..host(&machine)
    };
    AutostartControl { host: &host }.set(true);
    assert!(config.join("autostart/koecode.desktop").is_file());
    assert_eq!(
        host.unit_path(),
        Some(config.join("systemd/user/koecode.service"))
    );

    let mac = Host {
        linux: false,
        ..host
    };
    let autostart = AutostartControl { host: &mac };
    assert!(!autostart.read().available);
    assert!(autostart.set(true).error.is_some());
}
