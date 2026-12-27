#[test]
fn the_core_logs_nothing() {
    let src = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("src");
    let mut files = vec![src.clone()];
    let mut found = Vec::new();
    while let Some(path) = files.pop() {
        if path.is_dir() {
            for entry in std::fs::read_dir(&path).unwrap() {
                files.push(entry.unwrap().path());
            }
            continue;
        }
        let text = std::fs::read_to_string(&path).unwrap();
        for (n, line) in text.lines().enumerate() {
            let bin = path.ends_with("bin/koe-conn-bridge.rs");
            let printing = [
                "println!",
                "eprintln!",
                "print!(",
                "eprint!(",
                "dbg!",
                "log::",
                "tracing::",
            ]
            .iter()
            .any(|m| line.contains(m));
            // The bridge prints its usage and its own argument errors, nothing of a connection.
            if printing
                && !(bin && (line.contains("USAGE") || line.contains("koe-conn-bridge: {message}")))
            {
                found.push(format!("{}:{}: {}", path.display(), n + 1, line.trim()));
            }
        }
    }
    assert!(found.is_empty(), "{found:#?}");
}
