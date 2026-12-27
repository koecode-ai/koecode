//! The catalog the settings show and Silero inside the app. Not a Kotlin class: Android
//! had one model and no catalog.

use std::fs;
use std::path::Path;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};

use tokio::runtime::Handle;

use crate::catalog::{
    self, KOKORO_MULTI_LANG_V1_0, PARAKEET_V3_INT8, PIPER_ES_ES_CARLFM_X_LOW, SILERO_VAD,
};
use crate::locale::Locale;
use crate::models::http::SharedClient;
use crate::models::silero::{is_silero, sha256_hex};
use crate::models::{
    install_silero, CatalogOptions, ModelCatalog, ModelError, ModelKind, ModelState, UnknownModel,
    SILERO_VAD_ONNX,
};

fn catalog(root: &Path, local_copies: Option<&Path>) -> ModelCatalog {
    ModelCatalog::new(
        root,
        Handle::current(),
        CatalogOptions {
            local_copies: local_copies.map(Path::to_path_buf),
            ..CatalogOptions::default()
        },
    )
}

/// Writes every pinned file of `archive` at its size (the content does not matter: installed means sizes).
fn write_sized_copy(dir: &Path, archive: &catalog::ModelArchive) {
    for file in archive.all_files() {
        let path = dir.join(archive.dir_name).join(file.name);
        fs::create_dir_all(path.parent().unwrap()).unwrap();
        let out = fs::File::create(path).unwrap();
        out.set_len(file.size).unwrap();
    }
}

#[tokio::test]
async fn the_catalog_lists_every_model_with_its_size_license_and_state() {
    let temp = tempfile::tempdir().unwrap();
    let models = catalog(temp.path(), None);

    let entries = models.entries();

    let ids: Vec<&str> = entries.iter().map(|e| e.id()).collect();
    let expected: Vec<&str> = catalog::ARCHIVES.iter().map(|a| a.id).collect();
    assert_eq!(expected, ids);
    assert_eq!(PARAKEET_V3_INT8.id, ids[0]);
    assert_eq!(ModelKind::Recognizer, entries[0].kind);
    assert_eq!(ModelKind::Speaker, entries[1].kind);
    assert_eq!("speaker", entries[1].to_json()["kind"]);
    assert!(entries[2..].iter().all(|e| e.kind == ModelKind::Voice));
    for entry in &entries {
        assert_eq!(ModelState::Absent { partial_bytes: 0 }, entry.state);
        assert_eq!(entry.archive.size, entry.download_bytes());
        assert!(entry.installed_bytes() > 0);
        assert!(!entry.license().attribution.is_empty());
        let json = entry.to_json();
        assert_eq!(entry.id(), json["id"]);
        assert_eq!("absent", json["state"]["kind"]);
        assert_eq!(entry.license().spdx, json["license"]["spdx"]);
    }
    assert_eq!("CC-BY-4.0", entries[0].to_json()["license"]["spdx"]);
    let kokoro = entries
        .iter()
        .find(|e| e.id() == KOKORO_MULTI_LANG_V1_0.id)
        .unwrap();
    // One download, every Kokoro voice of the catalog: deleting one deletes them all.
    assert_eq!(
        vec![
            "kokoro-ef_dora",
            "kokoro-em_alex",
            "kokoro-af_heart",
            "kokoro-am_michael",
            "kokoro-bf_emma",
            "kokoro-bm_george",
            "kokoro-ff_siwis",
            "kokoro-if_sara",
            "kokoro-im_nicola",
            "kokoro-pf_dora",
            "kokoro-pm_alex"
        ],
        kokoro.voice_ids()
    );
    assert!(entries[0].voice_ids().is_empty());
}

#[tokio::test]
async fn an_unknown_model_is_an_error_not_a_panic() {
    let temp = tempfile::tempdir().unwrap();
    let models = catalog(temp.path(), None);

    assert_eq!(Err(UnknownModel("nope".into())), models.state("nope"));
    assert!(models.download("nope").is_err());
    assert!(models.cancel("nope").is_err());
    assert!(models.delete("nope").await.is_err());
}

#[tokio::test]
async fn the_voices_are_ordered_and_say_whether_their_model_is_installed() {
    let temp = tempfile::tempdir().unwrap();
    let local = temp.path().join("local");
    write_sized_copy(&local, &PIPER_ES_ES_CARLFM_X_LOW);
    let models = catalog(&temp.path().join("models"), Some(&local));

    let all: Vec<(String, bool)> = models
        .voices(None)
        .into_iter()
        .map(|v| (v.voice.id, v.installed))
        .collect();
    // The best quality first, then by name (TtsVoice.ordered).
    assert_eq!(
        vec![
            ("kokoro-af_heart".to_string(), false),
            ("kokoro-am_michael".to_string(), false),
            ("kokoro-bf_emma".to_string(), false),
            ("kokoro-bm_george".to_string(), false),
            ("kokoro-ef_dora".to_string(), false),
            ("kokoro-em_alex".to_string(), false),
            ("kokoro-ff_siwis".to_string(), false),
            ("kokoro-if_sara".to_string(), false),
            ("kokoro-im_nicola".to_string(), false),
            ("kokoro-pf_dora".to_string(), false),
            ("kokoro-pm_alex".to_string(), false),
            ("piper-en_GB-cori-medium".to_string(), false),
            ("piper-en_US-ljspeech-medium".to_string(), false),
            ("piper-nl_BE-rdh-medium".to_string(), false),
            ("piper-sv_SE-nst-medium".to_string(), false),
            ("piper-es_ES-carlfm-x_low".to_string(), true),
        ],
        all
    );

    let spanish: Vec<String> = models
        .voices(Some(&Locale::for_language_tag("es")))
        .into_iter()
        .map(|v| v.voice.id)
        .collect();
    assert_eq!(
        vec![
            "kokoro-ef_dora",
            "kokoro-em_alex",
            "piper-es_ES-carlfm-x_low"
        ],
        spanish
    );
    let json = models.voices(None)[15].to_json();
    assert_eq!("es-ES", json["locale"]);
    assert_eq!(PIPER_ES_ES_CARLFM_X_LOW.id, json["model"]);
    assert_eq!(true, json["installed"]);
}

#[tokio::test]
async fn the_services_find_the_installed_models_through_the_catalog() {
    let temp = tempfile::tempdir().unwrap();
    let local = temp.path().join("local");
    let models = catalog(&temp.path().join("models"), Some(&local));
    let parakeet_dir = models.parakeet_dir();
    let model_dir = models.model_dir();
    assert_eq!(None, parakeet_dir());
    assert_eq!(None, model_dir(&KOKORO_MULTI_LANG_V1_0));

    // A development copy appears: the functions see it without rebuilding anything.
    write_sized_copy(&local, &PARAKEET_V3_INT8);
    write_sized_copy(&local, &KOKORO_MULTI_LANG_V1_0);

    assert_eq!(Some(local.join(PARAKEET_V3_INT8.dir_name)), parakeet_dir());
    assert_eq!(
        Some(local.join(KOKORO_MULTI_LANG_V1_0.dir_name)),
        model_dir(&KOKORO_MULTI_LANG_V1_0)
    );
    assert_eq!(None, model_dir(&PIPER_ES_ES_CARLFM_X_LOW));

    // Deleting a development copy through the catalog leaves it in place.
    models.delete(PARAKEET_V3_INT8.id).await.unwrap();
    assert_eq!(Some(local.join(PARAKEET_V3_INT8.dir_name)), parakeet_dir());
    assert!(matches!(
        models.state(PARAKEET_V3_INT8.id).unwrap(),
        ModelState::Installed {
            is_local_override: true,
            ..
        }
    ));
}

#[tokio::test]
async fn the_catalog_tells_its_listener_of_every_change() {
    let temp = tempfile::tempdir().unwrap();
    let models_dir = temp.path().join("models");
    let changes = Arc::new(Mutex::new(Vec::new()));
    let sink = changes.clone();
    let models = ModelCatalog::new(
        &models_dir,
        Handle::current(),
        CatalogOptions {
            on_change: Some(Arc::new(move |id, state: &ModelState| {
                sink.lock().unwrap().push((id, state.kind()))
            })),
            ..CatalogOptions::default()
        },
    );
    // A partial download to delete.
    fs::create_dir_all(&models_dir).unwrap();
    fs::write(
        models_dir.join(format!(
            "{}.tar.bz2.part",
            PIPER_ES_ES_CARLFM_X_LOW.dir_name
        )),
        [1u8, 2, 3],
    )
    .unwrap();

    models.delete(PIPER_ES_ES_CARLFM_X_LOW.id).await.unwrap();

    assert_eq!(
        vec![(PIPER_ES_ES_CARLFM_X_LOW.id, "absent")],
        *changes.lock().unwrap()
    );
    assert!(fs::read_dir(&models_dir).unwrap().next().is_none());
}

#[test]
fn the_silero_inside_the_app_is_the_pinned_one() {
    assert_eq!(SILERO_VAD.size, SILERO_VAD_ONNX.len() as u64);
    assert_eq!(SILERO_VAD.sha256, sha256_hex(SILERO_VAD_ONNX));
}

#[test]
fn silero_is_written_once_and_rewritten_when_it_is_not_the_pinned_one() {
    let temp = tempfile::tempdir().unwrap();
    let dir = temp.path().join("models");

    let path = install_silero(&dir).unwrap();

    assert_eq!(dir.join("silero_vad.onnx"), path);
    assert!(is_silero(&path));
    assert_eq!(SILERO_VAD_ONNX, fs::read(&path).unwrap().as_slice());
    // Only the model: no temporary file left.
    assert_eq!(1, fs::read_dir(&dir).unwrap().count());

    // A file of the right size but another content is replaced.
    let mut altered = SILERO_VAD_ONNX.to_vec();
    altered[100] ^= 0xff;
    fs::write(&path, &altered).unwrap();
    assert!(!is_silero(&path));
    assert_eq!(path, install_silero(&dir).unwrap());
    assert!(is_silero(&path));
}

#[tokio::test]
async fn the_catalog_gives_silero_from_its_folder_and_it_loads() {
    let temp = tempfile::tempdir().unwrap();
    let models = catalog(temp.path(), None);

    let path = models.silero().unwrap();

    assert_eq!(temp.path().join("silero_vad.onnx"), path);
    assert!(crate::sherpa::SileroVad::load(&path).is_ok());
}

/// The real thing, once by hand (it needs the network, so the check never runs it): the Spanish Piper voice (26 MB)
/// downloaded from sherpa-onnx's release through the catalog, checked against its pins, installed with only the
/// pinned files (its `espeak-ng-data` subset among them), and speaking from there.
#[tokio::test(flavor = "multi_thread")]
#[ignore = "downloads 26 MB from GitHub: cargo test -p koe-voice a_real_voice -- --ignored"]
async fn a_real_voice_downloads_installs_and_speaks() {
    use crate::log::NoLog;
    use crate::sherpa::SherpaTts;
    use crate::speech::{SpeechSettings, TextToSpeechEngine};

    let temp = tempfile::tempdir().unwrap();
    let models = catalog(temp.path(), None);
    let voice = PIPER_ES_ES_CARLFM_X_LOW;

    let job = models.download(voice.id).unwrap();
    let state = job.join().await;

    assert_eq!(
        ModelState::Installed {
            dir: temp.path().join(voice.dir_name),
            is_local_override: false
        },
        state
    );
    let installed: usize = walk_count(&temp.path().join(voice.dir_name));
    assert_eq!(voice.all_files().count(), installed);
    let tts = SherpaTts::new(models.model_dir(), Arc::new(NoLog));
    let settings = SpeechSettings::with(
        Locale::for_language_tag("es-ES"),
        Some("piper-es_ES-carlfm-x_low".into()),
        1.0,
    );
    let clip = tokio::task::spawn_blocking(move || {
        tts.synthesize("Hola, el proyecto compila sin errores.", &settings)
    })
    .await
    .unwrap()
    .unwrap();
    let samples = clip.samples().len();
    assert!(
        samples > clip.sample_rate() as usize / 2,
        "{samples} samples"
    );
}

fn walk_count(dir: &Path) -> usize {
    fs::read_dir(dir)
        .unwrap()
        .map(|e| e.unwrap().path())
        .map(|p| if p.is_dir() { walk_count(&p) } else { 1 })
        .sum()
}

/// Set by [`without_root_certificates_only_the_download_fails`] for the run of itself that has no certificates.
#[cfg(target_os = "linux")]
const NO_ROOTS: &str = "KOE_TEST_NO_ROOTS";

/// A Linux without `ca-certificates`: the plugin's setup makes the catalog, so failing there would close the app.
/// The variables that empty the trust store belong to the whole process, hence the second run of the test binary.
#[cfg(target_os = "linux")]
#[test]
fn without_root_certificates_only_the_download_fails() {
    if std::env::var_os(NO_ROOTS).is_none() {
        let empty = tempfile::tempdir().unwrap();
        let run = std::process::Command::new(std::env::current_exe().unwrap())
            .args(["--exact", "--nocapture"])
            .arg("tests::model_catalog_test::without_root_certificates_only_the_download_fails")
            .env(NO_ROOTS, "1")
            .env_remove("SSL_CERT_FILE")
            .env("SSL_CERT_DIR", empty.path())
            .output()
            .unwrap();
        let text = String::from_utf8_lossy(&run.stdout);
        assert!(
            run.status.success() && text.contains("1 passed"),
            "{text}{}",
            String::from_utf8_lossy(&run.stderr)
        );
        return;
    }
    let runtime = tokio::runtime::Runtime::new().unwrap();
    runtime.block_on(async {
        let temp = tempfile::tempdir().unwrap();
        let models = catalog(temp.path(), None);
        assert!(models.silero().is_ok());

        let state = models
            .store(PIPER_ES_ES_CARLFM_X_LOW.id)
            .unwrap()
            .start()
            .join()
            .await;

        assert!(
            matches!(&state, ModelState::Failed { error: ModelError::Network, detail, .. }
                if detail.contains("No CA certificates")),
            "{state:?}"
        );
    });
}

/// The failure of the first download is not kept: once there are certificates, the retry builds the client.
#[test]
fn a_client_that_could_not_be_built_is_built_on_the_next_try() {
    static TRIES: AtomicUsize = AtomicUsize::new(0);
    let client = SharedClient::new(|| match TRIES.fetch_add(1, Ordering::SeqCst) {
        0 => Err("No CA certificates".into()),
        _ => Ok(reqwest::Client::builder()
            .tls_backend_preconfigured(
                rustls::ClientConfig::builder_with_provider(Arc::new(
                    rustls::crypto::ring::default_provider(),
                ))
                .with_safe_default_protocol_versions()
                .unwrap()
                .with_root_certificates(rustls::RootCertStore::empty())
                .with_no_client_auth(),
            )
            .build()
            .unwrap()),
    });

    assert!(client.get().is_err());
    assert!(client.clone().get().is_ok());
    assert!(client.get().is_ok());
    assert_eq!(2, TRIES.load(Ordering::SeqCst));
}
