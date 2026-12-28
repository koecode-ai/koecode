//! The engine as a service of the user's session, against a machine's double ([`support::FakeSystem`]): the
//! install command, adopting the same active unit without a restart, rewriting a unit that runs something else, the
//! separate process without systemd, the AppImage's stable copy of the engine, and Windows' task, which always runs
//! the stable copy and is told by `koecode service status` and the pipe's server.
//!
//! The double is a Unix machine (a Unix socket, the files' modes), also for Windows' decisions: the stable copy over
//! a running `koecode.exe` is tested on Windows in `engine_copy`, and the task itself with the engine's own tests.

#![cfg(unix)]

mod support;

use std::ffi::OsString;
use std::os::unix::fs::MetadataExt as _;
use std::path::PathBuf;
use std::sync::Arc;
use std::time::Duration;

use koe_distribution::{EngineMode, Host, Package, ProcessReason, ServiceLauncher, UnitChange};
use koe_engine_supervisor::{
    EngineLauncher, EngineState, LaunchError, Supervisor, SupervisorOptions,
};
use support::{fake_engine, FakeSystem, InstallOutcome, Machine};

fn deb(machine: &Machine) -> (Host, PathBuf) {
    let engine = machine.home().join("usr/bin/koecode");
    fake_engine(&engine, "1.2.0");
    (
        machine.host(
            Package::Installed,
            &machine.home().join("usr/bin/koecode-desktop"),
        ),
        engine,
    )
}

fn appimage(machine: &Machine, version: &str) -> (Host, PathBuf, PathBuf) {
    let mount = machine.home().join("mnt/.mount_koecodeXYZ");
    let engine = mount.join("usr/bin/koecode");
    fake_engine(&engine, version);
    let file = machine.home().join("Apps/KoeCode.AppImage");
    let host = machine.host(
        Package::AppImage {
            file,
            mount: Some(mount.clone()),
        },
        &mount.join("usr/bin/koecode-desktop"),
    );
    (host, engine, mount)
}

fn arg_after(words: &[String], flag: &str) -> String {
    words[words.iter().position(|w| w == flag).unwrap() + 1].clone()
}

#[test]
fn installs_the_unit_with_the_engines_own_command_at_the_fixed_path() {
    let machine = Machine::new();
    let (host, engine) = deb(&machine);
    let system = FakeSystem::new(&machine.home());
    let launcher = ServiceLauncher::new(host, system.clone());

    let engine_handle = launcher.launch(&machine.config(&engine)).unwrap();
    assert!(!engine_handle.adopted());
    assert_eq!(engine_handle.pid(), Some(system.pid()));

    let installs = system.installs();
    assert_eq!(installs.len(), 1);
    let words = installs[0].words();
    let exe = std::fs::canonicalize(&engine)
        .unwrap()
        .display()
        .to_string();
    assert_eq!(
        words,
        vec![
            exe.as_str(),
            "service",
            "install",
            "--embedded",
            "--exe",
            exe.as_str(),
        ]
    );
    let status = launcher.status();
    assert_eq!(status.mode, EngineMode::Service);
    assert_eq!(status.reason, None);
    assert_eq!(status.change, None);
    assert_eq!(status.exe.as_deref(), Some(exe.as_str()));
    assert_eq!(
        serde_json::to_value(&status).unwrap(),
        serde_json::json!({ "mode": "service", "manager": "systemd", "exe": exe })
    );
}

#[test]
fn the_same_active_unit_is_adopted_without_a_restart() {
    let machine = Machine::new();
    let (host, engine) = deb(&machine);
    let system = FakeSystem::new(&machine.home());
    system.install_unit(&std::fs::canonicalize(&engine).unwrap(), true, true);
    let pid = system.pid();
    let launcher = ServiceLauncher::new(host, system.clone());

    let _engine = machine.engine_answering();
    let handle = launcher
        .launch(&machine.config_with_socket(&engine))
        .unwrap();
    assert!(handle.adopted());
    assert_eq!(system.pid(), pid, "the engine was not restarted");
    assert_eq!(launcher.status().mode, EngineMode::Service);
    assert_eq!(launcher.status().change, None);
}

#[test]
fn the_supervisor_adopts_the_units_engine_and_keeps_its_pid() {
    let machine = Machine::new();
    let (host, engine) = deb(&machine);
    let system = FakeSystem::new(&machine.home());
    system.install_unit(&std::fs::canonicalize(&engine).unwrap(), true, true);
    let pid = system.pid();
    let _engine = machine.engine_answering();
    let launcher = Arc::new(ServiceLauncher::new(host, system.clone()));
    let config = machine.config_with_socket(&engine);
    let supervisor = Supervisor::new(Ok(config.clone()), launcher.clone());

    assert_eq!(supervisor.ensure().state, EngineState::Adopted);
    assert_eq!(system.pid(), pid, "the engine was not restarted");
    // Opened again: the same, and the unit was checked again.
    let again = Supervisor::new(Ok(config), launcher);
    assert_eq!(again.ensure().state, EngineState::Adopted);
    assert_eq!(system.pid(), pid);
    assert_eq!(system.installs().len(), 2);
}

#[test]
fn a_unit_that_runs_a_missing_binary_is_written_again() {
    let machine = Machine::new();
    let (host, engine) = deb(&machine);
    let system = FakeSystem::new(&machine.home());
    // The AppImage the unit ran was deleted: the unit fails.
    system.install_unit(&machine.home().join("gone/koecode"), true, false);
    system.unit.lock().unwrap().active_state = "failed".to_owned();
    let launcher = ServiceLauncher::new(host, system.clone());

    let handle = launcher.launch(&machine.config(&engine)).unwrap();
    assert!(!handle.adopted());
    let unit = std::fs::read_to_string(system.unit_path()).unwrap();
    assert!(unit.contains(
        &std::fs::canonicalize(&engine)
            .unwrap()
            .display()
            .to_string()
    ));
    assert_eq!(launcher.status().change, Some(UnitChange::Repaired));
}

#[test]
fn the_other_packages_unit_switches_to_this_apps_engine_and_says_so() {
    let machine = Machine::new();
    let (host, engine) = deb(&machine);
    let system = FakeSystem::new(&machine.home());
    let other = machine.home().join(".local/lib/koecode/koecode");
    fake_engine(&other, "1.1.0");
    system.install_unit(&other, true, true);
    let pid = system.pid();
    let launcher = ServiceLauncher::new(host, system.clone());

    let handle = launcher.launch(&machine.config(&engine)).unwrap();
    assert!(!handle.adopted());
    assert_ne!(system.pid(), pid);
    assert_eq!(launcher.status().change, Some(UnitChange::Switched));
    assert_eq!(
        serde_json::to_value(launcher.status()).unwrap()["change"],
        "switched"
    );
}

#[test]
fn the_headless_engines_unit_is_replaced_and_said() {
    let machine = Machine::new();
    let (host, engine) = deb(&machine);
    let system = FakeSystem::new(&machine.home());
    system.install_unit(&machine.home().join(".local/bin/koecode"), false, true);
    let launcher = ServiceLauncher::new(host, system.clone());

    launcher.launch(&machine.config(&engine)).unwrap();
    assert_eq!(launcher.status().change, Some(UnitChange::ReplacedHeadless));
}

#[test]
fn without_systemd_the_engine_is_a_separate_process_and_the_status_says_why() {
    let machine = Machine::new();
    let (host, _) = deb(&machine);
    let system = FakeSystem::with(&machine.home(), |s| s.systemd = false);
    // A binary that notes its arguments and stays: the separate process of the plain launcher.
    let engine = machine.home().join("usr/bin/koecode-script");
    let noted = machine.home().join("args.txt");
    std::fs::write(
        &engine,
        format!(
            "#!/bin/sh\necho \"$@\" > '{}'\nexec sleep 30\n",
            noted.display()
        ),
    )
    .unwrap();
    use std::os::unix::fs::PermissionsExt as _;
    std::fs::set_permissions(&engine, std::fs::Permissions::from_mode(0o755)).unwrap();
    let launcher = ServiceLauncher::new(host, system.clone());
    let changes = Arc::new(std::sync::Mutex::new(Vec::new()));
    let sink = Arc::clone(&changes);
    launcher.on_change(move |status| sink.lock().unwrap().push(status.clone()));

    let handle = launcher.launch(&machine.config(&engine)).unwrap();
    let pid = handle.pid().unwrap();
    handle.detach();
    let mut args = String::new();
    for _ in 0..200 {
        args = std::fs::read_to_string(&noted).unwrap_or_default();
        if !args.is_empty() {
            break;
        }
        std::thread::sleep(Duration::from_millis(10));
    }
    let _ = std::process::Command::new("kill")
        .arg(pid.to_string())
        .output();
    // No address of the app's: the engine's default, opened only with the user's setting on.
    assert!(
        args.starts_with("serve --embedded") && !args.contains("--listen"),
        "{args}"
    );
    assert!(system.installs().is_empty());
    let status = launcher.status();
    assert_eq!(status.mode, EngineMode::Process);
    assert_eq!(status.reason, Some(ProcessReason::NoSystemd));
    assert_eq!(
        serde_json::to_value(&status).unwrap()["reason"],
        "no_systemd"
    );
    assert_eq!(changes.lock().unwrap().len(), 1);
}

#[test]
fn without_systemd_an_engine_that_answers_is_kept_and_its_copy_updated() {
    let machine = Machine::new();
    let (host, engine, _) = appimage(&machine, "3.0.0 30005");
    let stable = machine.home().join(".local/lib/koecode/koecode");
    fake_engine(&stable, "3.0.0 30004");
    let system = FakeSystem::with(&machine.home(), |s| s.systemd = false);
    let _engine = machine.engine_answering();
    let launcher = ServiceLauncher::new(host, system);
    let handle = launcher
        .launch(&machine.config_with_socket(&engine))
        .unwrap();
    assert!(handle.adopted());
    assert_eq!(launcher.status().reason, Some(ProcessReason::NoSystemd));
    assert_eq!(
        std::fs::read(stable).unwrap(),
        std::fs::read(engine).unwrap()
    );
}

#[test]
fn a_developers_data_dir_never_touches_the_users_unit() {
    let machine = Machine::new();
    let (host, engine) = deb(&machine);
    let system = FakeSystem::new(&machine.home());
    let _engine = machine.engine_answering();
    let mut config = machine.config_with_socket(&engine);
    config.data_dir = Some(machine.home().join("dev-data"));
    let launcher = ServiceLauncher::new(host, system.clone());
    assert!(launcher.launch(&config).unwrap().adopted());
    assert!(system.calls.lock().unwrap().is_empty());
    assert_eq!(launcher.status().reason, Some(ProcessReason::OwnDataDir));
}

#[test]
fn a_failed_install_falls_back_to_the_process_unless_the_unit_is_restarting() {
    let machine = Machine::new();
    let (host, engine) = deb(&machine);
    let system = FakeSystem::new(&machine.home());
    *system.install.lock().unwrap() = InstallOutcome::Fails {
        message: "could not install".to_owned(),
        after: "activating",
    };
    let launcher = ServiceLauncher::new(host.clone(), system.clone());
    // systemd is restarting the unit: a process of the app would be a second engine.
    match launcher.launch(&machine.config(&engine)) {
        Err(LaunchError::Failed(message)) => assert!(message.contains("could not install")),
        Err(other) => panic!("{other}"),
        Ok(_) => panic!("started"),
    }
    assert_eq!(launcher.status().reason, Some(ProcessReason::ServiceFailed));

    // The unit is not running: the engine that answers is kept as a process, with the reason.
    *system.install.lock().unwrap() = InstallOutcome::Fails {
        message: "an engine is already running outside the service".to_owned(),
        after: "inactive",
    };
    let _engine = machine.engine_answering();
    let launcher = ServiceLauncher::new(host, system);
    assert!(launcher
        .launch(&machine.config_with_socket(&engine))
        .unwrap()
        .adopted());
    let status = launcher.status();
    assert_eq!(status.mode, EngineMode::Process);
    assert_eq!(status.reason, Some(ProcessReason::ServiceFailed));
    assert_eq!(
        status.detail.as_deref(),
        Some("error: an engine is already running outside the service")
    );
}

#[test]
fn the_appimage_unit_runs_the_stable_copy_never_the_mount() {
    let machine = Machine::new();
    let (host, engine, mount) = appimage(&machine, "1.2.0");
    let system = FakeSystem::new(&machine.home());
    let launcher = ServiceLauncher::new(host, system.clone());

    launcher.launch(&machine.config(&engine)).unwrap();
    let stable = machine.home().join(".local/lib/koecode/koecode");
    assert_eq!(
        std::fs::read_to_string(&stable).unwrap(),
        "fake-engine 1.2.0\n"
    );
    assert_eq!(std::fs::metadata(&stable).unwrap().mode() & 0o777, 0o755);
    let words = system.installs()[0].words();
    assert_eq!(arg_after(&words, "--exe"), stable.display().to_string());
    assert_eq!(words[0], stable.display().to_string());
    let unit = std::fs::read_to_string(system.unit_path()).unwrap();
    assert!(!unit.contains(&mount.display().to_string()), "{unit}");
    assert!(unit.contains(&stable.display().to_string()));
}

#[test]
fn a_new_build_replaces_the_stable_copy_at_the_same_version() {
    let machine = Machine::new();
    let system = FakeSystem::new(&machine.home());
    let (host, engine, _) = appimage(&machine, "3.0.0");
    let stable = machine.home().join(".local/lib/koecode/koecode");
    for build in ["3.0.0", "3.0.0 30005", "3.0.0 30006"] {
        fake_engine(&engine, build);
        ServiceLauncher::new(host.clone(), system.clone())
            .launch(&machine.config(&engine))
            .unwrap();
        assert_eq!(
            std::fs::read(&stable).unwrap(),
            std::fs::read(&engine).unwrap()
        );
    }
}

#[test]
fn the_stable_copy_is_renewed_only_when_the_version_changes_and_never_written_over() {
    let machine = Machine::new();
    let system = FakeSystem::new(&machine.home());
    let (host, engine, _) = appimage(&machine, "1.2.0");
    let stable = machine.home().join(".local/lib/koecode/koecode");
    ServiceLauncher::new(host.clone(), system.clone())
        .launch(&machine.config(&engine))
        .unwrap();
    let first = std::fs::metadata(&stable).unwrap();

    // Same version: untouched (same file).
    ServiceLauncher::new(host.clone(), system.clone())
        .launch(&machine.config(&engine))
        .unwrap();
    assert_eq!(std::fs::metadata(&stable).unwrap().ino(), first.ino());

    // A new AppImage: a new file renamed over the old one; the old one (a running engine's) keeps its content.
    let running = std::fs::File::open(&stable).unwrap();
    fake_engine(&engine, "1.3.0");
    ServiceLauncher::new(host, system.clone())
        .launch(&machine.config(&engine))
        .unwrap();
    let second = std::fs::metadata(&stable).unwrap();
    assert_ne!(second.ino(), first.ino());
    assert_eq!(
        std::fs::read_to_string(&stable).unwrap(),
        "fake-engine 1.3.0\n"
    );
    let mut old = String::new();
    use std::io::Read as _;
    (&running).read_to_string(&mut old).unwrap();
    assert_eq!(old, "fake-engine 1.2.0\n");
    // Nothing left beside it.
    let names: Vec<_> = std::fs::read_dir(stable.parent().unwrap())
        .unwrap()
        .map(|entry| entry.unwrap().file_name())
        .collect();
    assert_eq!(names, vec![OsString::from("koecode")]);
}

#[test]
fn the_unit_path_keeps_no_folder_of_the_appimages_mount() {
    let machine = Machine::new();
    let (host, _, mount) = appimage(&machine, "1.2.0");
    let launcher = ServiceLauncher::new(host, FakeSystem::new(&machine.home()));
    let path = std::env::join_paths([
        mount.join("usr/bin"),
        PathBuf::from("/usr/local/bin"),
        PathBuf::from("/usr/bin"),
    ])
    .unwrap();
    assert_eq!(
        launcher.service_path(Some(path)),
        Some(OsString::from("/usr/local/bin:/usr/bin"))
    );
}

#[test]
fn the_unit_path_keeps_no_folder_of_an_earlier_appimage() {
    // After an update the app restarts into the new AppImage with the old one's folders still in its PATH: kept,
    // they would change the unit on every version, and its install would restart the engine at once.
    let machine = Machine::new();
    let (host, _, mount) = appimage(&machine, "1.2.0");
    let launcher = ServiceLauncher::new(host, FakeSystem::new(&machine.home()));
    let path = std::env::join_paths([
        mount.join("usr/bin"),
        PathBuf::from("/tmp/appimage_extracted_767d0c3cc9a022822c65b9aea4a5a2a5/usr/bin"),
        PathBuf::from("/tmp/.mount_KoeCodeAb12Cd/usr/bin"),
        PathBuf::from("/usr/local/bin"),
        PathBuf::from("/usr/bin"),
    ])
    .unwrap();
    assert_eq!(
        launcher.service_path(Some(path)),
        Some(OsString::from("/usr/local/bin:/usr/bin"))
    );
}

#[test]
fn a_missing_engine_is_the_supervisors_binary_missing() {
    let machine = Machine::new();
    let (host, _) = deb(&machine);
    let launcher = ServiceLauncher::new(host, FakeSystem::new(&machine.home()));
    let missing = machine.home().join("nowhere/koecode");
    match launcher.launch(&machine.config(&missing)) {
        Err(error) => assert_eq!(error.kind(), "binary_missing"),
        Ok(_) => panic!("launched"),
    }
}

#[test]
fn the_supervisor_with_the_service_launcher_reports_the_units_pid() {
    let machine = Machine::new();
    let (host, engine) = deb(&machine);
    let system = FakeSystem::new(&machine.home());
    let launcher = Arc::new(ServiceLauncher::new(host, system.clone()));
    // The fake does not listen: the unit's engine answers once installed (a listener stands for it).
    let config = machine.config_with_socket(&engine);
    let socket = config.socket.clone();
    let listener = std::thread::spawn(move || {
        std::thread::sleep(Duration::from_millis(100));
        std::os::unix::net::UnixListener::bind(socket).unwrap()
    });
    let supervisor = Supervisor::with_options(
        Ok(config),
        launcher,
        SupervisorOptions {
            start_timeout: Duration::from_secs(5),
            poll_interval: Duration::from_millis(10),
        },
    );
    let status = supervisor.ensure();
    let _listener = listener.join().unwrap();
    assert_eq!(
        status.state,
        EngineState::Started {
            pid: Some(system.pid())
        }
    );
}

/// A Windows machine: the app installed in its folder, the user's local application data folder in the home.
fn windows(machine: &Machine, version: &str) -> (Host, PathBuf, PathBuf) {
    let app = machine.home().join("Programs/KoeCode");
    let engine = app.join("koecode.exe");
    fake_engine(&engine, version);
    let local = machine.home().join("AppData/Local");
    let host = Host {
        linux: false,
        windows: true,
        local_app_data: Some(local.clone()),
        ..machine.host(Package::Installed, &app.join("koecode-desktop.exe"))
    };
    (host, engine, local.join("KoeCode/engine/bin/koecode.exe"))
}

#[test]
fn on_windows_the_task_runs_the_stable_copy_never_the_apps_file() {
    let machine = Machine::new();
    let (host, engine, stable) = windows(&machine, "1.2.0");
    let system = FakeSystem::new(&machine.home());
    let launcher = ServiceLauncher::new(host, system.clone());

    let handle = launcher.launch(&machine.config(&engine)).unwrap();
    assert!(!handle.adopted());
    assert_eq!(handle.pid(), Some(system.pid()));
    assert_eq!(
        std::fs::read_to_string(&stable).unwrap(),
        "fake-engine 1.2.0\n"
    );
    let words = system.installs()[0].words();
    let exe = stable.display().to_string();
    assert_eq!(
        words,
        vec![
            exe.as_str(),
            "service",
            "install",
            "--embedded",
            "--exe",
            exe.as_str(),
        ]
    );
    // The engine's own task says what changed: the app reads no unit.
    assert!(!system
        .calls
        .lock()
        .unwrap()
        .iter()
        .any(|call| call.words()[0] == "systemctl"));
    let status = launcher.status();
    assert_eq!(status.mode, EngineMode::Service);
    assert_eq!(status.change, None);
    assert_eq!(
        serde_json::to_value(&status).unwrap(),
        serde_json::json!({ "mode": "service", "manager": "scheduled_task", "exe": exe })
    );
}

#[test]
fn on_windows_the_same_running_task_is_adopted_with_its_engine() {
    let machine = Machine::new();
    let (host, engine, stable) = windows(&machine, "3.0.0 30005");
    fake_engine(&stable, "3.0.0 30004");
    let system = FakeSystem::new(&machine.home());
    system.install_unit(&stable, true, true);
    let pid = system.pid();
    let launcher = ServiceLauncher::new(host, system.clone());

    let _engine = machine.engine_answering();
    let handle = launcher
        .launch(&machine.config_with_socket(&engine))
        .unwrap();
    assert!(handle.adopted(), "the pipe is served by the same engine");
    assert_eq!(
        std::fs::read(stable).unwrap(),
        std::fs::read(engine).unwrap()
    );
    assert_eq!(system.pid(), pid);
    assert_eq!(system.installs().len(), 1);
}

#[test]
fn reopening_while_the_service_exits_renews_demand_only_once() {
    for win in [false, true] {
        let machine = Machine::new();
        let (host, engine, stable) = if win {
            let paths = windows(&machine, "1.2.0");
            fake_engine(&paths.2, "1.2.0");
            paths
        } else {
            let (host, engine) = deb(&machine);
            let stable = std::fs::canonicalize(&engine).unwrap();
            (host, engine, stable)
        };
        let system = FakeSystem::new(&machine.home());
        system.install_unit(&stable, true, true);
        if win {
            // The scheduled task still runs but its pipe has already closed.
            system.unit.lock().unwrap().pid = 0;
        }
        let old = system.pid();
        let launcher = ServiceLauncher::new(host, system.clone());
        let mut handle = launcher.launch(&machine.config(&engine)).unwrap();
        assert!(!handle.adopted());
        assert_eq!(handle.exited(), None);
        assert_eq!(system.installs().len(), 1);
        system.unit.lock().unwrap().active_state = "inactive".to_owned();
        assert_eq!(handle.exited(), None);
        assert_ne!(system.pid(), old);
        assert_ne!(handle.pid(), Some(old));
        system.unit.lock().unwrap().active_state = "inactive".to_owned();
        assert!(handle.exited().is_some());
        assert_eq!(system.installs().len(), 2);
    }
}

#[test]
fn on_windows_a_stopped_task_is_started_and_its_engine_waited_for() {
    let machine = Machine::new();
    let (host, engine, stable) = windows(&machine, "1.2.0");
    fake_engine(&stable, "1.2.0");
    let system = FakeSystem::new(&machine.home());
    system.install_unit(&stable, true, false);
    let launcher = ServiceLauncher::new(host, system.clone());

    let mut handle = launcher.launch(&machine.config(&engine)).unwrap();
    assert!(!handle.adopted());
    assert_eq!(handle.pid(), Some(system.pid()));
    assert_eq!(handle.exited(), None);
    // The task stops before its engine listens: the supervisor hears it from `service status`.
    system.unit.lock().unwrap().active_state = "inactive".to_owned();
    let how = handle.exited().unwrap();
    assert!(how.contains("scheduled task is stopped"), "{how}");
}

#[test]
fn on_windows_a_failed_install_keeps_the_engine_that_answers_as_a_process() {
    let machine = Machine::new();
    let (host, engine, stable) = windows(&machine, "1.2.0");
    let system = FakeSystem::new(&machine.home());
    *system.install.lock().unwrap() = InstallOutcome::Fails {
        message: "an engine is already running outside the service".to_owned(),
        after: "inactive",
    };
    let _engine = machine.engine_answering();
    let launcher = ServiceLauncher::new(host, system);
    assert!(launcher
        .launch(&machine.config_with_socket(&engine))
        .unwrap()
        .adopted());
    let status = launcher.status();
    assert_eq!(status.mode, EngineMode::Process);
    assert_eq!(status.reason, Some(ProcessReason::ServiceFailed));
    // The copy was made all the same: a process the app starts runs it, never the app's own file.
    assert!(stable.is_file());
}

#[test]
fn on_windows_a_developers_data_dir_never_touches_the_users_task() {
    let machine = Machine::new();
    let (host, engine, stable) = windows(&machine, "1.2.0");
    let system = FakeSystem::new(&machine.home());
    let _engine = machine.engine_answering();
    let mut config = machine.config_with_socket(&engine);
    config.data_dir = Some(machine.home().join("dev-data"));
    let launcher = ServiceLauncher::new(host, system.clone());
    assert!(launcher.launch(&config).unwrap().adopted());
    assert!(system.calls.lock().unwrap().is_empty());
    assert!(!stable.exists());
    assert_eq!(launcher.status().reason, Some(ProcessReason::OwnDataDir));
}
