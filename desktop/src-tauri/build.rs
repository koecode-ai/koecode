fn main() {
    // `bundle.externalBin` (the app's own engine): tauri-build copies it next to the executable and fails without
    // it, with a message that does not say how to get it.
    let triple = std::env::var("TARGET").unwrap_or_default();
    let exe = if triple.contains("-windows-") {
        ".exe"
    } else {
        ""
    };
    let sidecar = std::path::Path::new("binaries").join(format!("koecode-{triple}{exe}"));
    if !sidecar.is_file() {
        panic!(
            "the engine sidecar src-tauri/{} is not built: run scripts/build-engine.sh (it builds ../engine)",
            sidecar.display()
        );
    }
    let mut attributes = tauri_build::Attributes::new();
    // The application manifest on Windows (Common Controls v6), linked into every executable of the crate. The one
    // tauri-build embeds goes only into the app's own binary, and a test binary without it does not load: the
    // dialogs' TaskDialogIndirect exists only in v6 (STATUS_ENTRYPOINT_NOT_FOUND before any test runs).
    let target = |key: &str| std::env::var(key).unwrap_or_default();
    if target("CARGO_CFG_TARGET_OS") == "windows" && target("CARGO_CFG_TARGET_ENV") == "msvc" {
        let manifest =
            std::path::Path::new(&target("CARGO_MANIFEST_DIR")).join("windows-app-manifest.xml");
        println!("cargo:rerun-if-changed={}", manifest.display());
        println!("cargo:rustc-link-arg=/MANIFEST:EMBED");
        println!("cargo:rustc-link-arg=/MANIFESTINPUT:{}", manifest.display());
        attributes = attributes
            .windows_attributes(tauri_build::WindowsAttributes::new_without_app_manifest());
    }
    if let Err(error) = tauri_build::try_build(attributes) {
        panic!("{error:#}");
    }
}
