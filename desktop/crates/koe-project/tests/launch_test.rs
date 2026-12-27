//! The checks before a path is opened or shown, the programs each system uses, and the hand-over to the next one
//! (harmless programs in place of the system's, so no app or file manager opens).

use std::ffi::OsString;
use std::path::Path;

use koe_project::{checked_path, open_launch, reveal_launches, Launch, LaunchError};

#[test]
fn a_path_must_be_absolute_and_exist() {
    let dir = tempfile::tempdir().unwrap();
    let file = dir.path().join("nota.txt");
    std::fs::write(&file, "x").unwrap();
    assert_eq!(checked_path(file.to_str().unwrap()).unwrap(), file);
    assert_eq!(
        checked_path(dir.path().to_str().unwrap()).unwrap(),
        dir.path()
    );
    assert_eq!(
        checked_path("relative/nota.txt"),
        Err(LaunchError::NotAbsolute("relative/nota.txt".into()))
    );
    let missing = dir.path().join("missing.txt");
    let missing = missing.to_str().unwrap();
    assert_eq!(
        checked_path(missing),
        Err(LaunchError::NotFound(missing.into()))
    );
}

#[test]
fn each_system_opens_with_its_default_app() {
    let path = Path::new("/home/ana/p/nota.txt");
    for (os, program) in [
        ("linux", "xdg-open"),
        ("freebsd", "xdg-open"),
        ("macos", "open"),
        ("windows", "explorer"),
    ] {
        assert_eq!(open_launch(os, path), Launch::new(program, [path]));
    }
}

#[test]
fn linux_shows_the_item_over_dbus_and_falls_back_to_its_folder() {
    let path = Path::new("/home/ana/mi proyecto/a,b.txt");
    let launches = reveal_launches("linux", path);
    assert_eq!(launches.len(), 2);
    assert_eq!(launches[0].program, "dbus-send");
    assert!(launches[0].args.contains(&OsString::from(
        "array:string:file:///home/ana/mi%20proyecto/a%2Cb.txt"
    )));
    assert!(launches[0]
        .args
        .contains(&OsString::from("org.freedesktop.FileManager1.ShowItems")));
    assert_eq!(
        launches[1],
        Launch::new("xdg-open", [Path::new("/home/ana/mi proyecto")])
    );
}

#[test]
fn macos_and_windows_select_the_item() {
    let path = Path::new("/Users/ana/p/nota.txt");
    assert_eq!(
        reveal_launches("macos", path),
        vec![Launch::new(
            "open",
            [OsString::from("-R"), path.as_os_str().to_owned()]
        )]
    );
    assert_eq!(
        reveal_launches("windows", path),
        vec![Launch::new(
            "explorer",
            [OsString::from("/select,"), path.as_os_str().to_owned()]
        )]
    );
}

/// The URIs of Unix paths, and the hand-over with Unix's harmless programs (`true`, `false`, `touch`).
#[cfg(unix)]
mod unix {
    use std::path::Path;
    use std::time::{Duration, Instant};

    use koe_project::{file_uri, launch, Launch, LaunchError};

    #[test]
    fn file_uris_encode_what_is_not_plain() {
        assert_eq!(
            file_uri(Path::new("/tmp/ñ #%.txt")),
            "file:///tmp/%C3%B1%20%23%25.txt"
        );
        assert_eq!(file_uri(Path::new("/a-b_c.d~e/f")), "file:///a-b_c.d~e/f");
    }

    #[test]
    fn the_first_program_that_starts_runs_and_none_is_an_error() {
        assert_eq!(launch(vec![Launch::new("true", [""; 0])]), Ok(()));
        assert_eq!(
            launch(vec![
                Launch::new("/nonexistent/opener", [""; 0]),
                Launch::new("true", [""; 0]),
            ]),
            Ok(())
        );
        assert!(matches!(
            launch(vec![Launch::new("/nonexistent/opener", [""; 0])]),
            Err(LaunchError::Opener(_))
        ));
        assert!(matches!(launch(vec![]), Err(LaunchError::Opener(_))));
    }

    #[test]
    fn a_program_that_fails_hands_over_to_the_next() {
        let dir = tempfile::tempdir().unwrap();
        let marker = dir.path().join("fallback-ran");
        launch(vec![
            Launch::new("false", [""; 0]),
            Launch::new("touch", [marker.as_os_str()]),
        ])
        .unwrap();
        let deadline = Instant::now() + Duration::from_secs(10);
        while !marker.exists() {
            assert!(Instant::now() < deadline, "the fallback never ran");
            std::thread::sleep(Duration::from_millis(20));
        }
    }
}

#[test]
fn an_error_travels_as_kind_and_message() {
    let error = serde_json::to_value(LaunchError::NotFound("/x".into())).unwrap();
    assert_eq!(
        error,
        serde_json::json!({ "kind": "not_found", "message": "/x" })
    );
}
