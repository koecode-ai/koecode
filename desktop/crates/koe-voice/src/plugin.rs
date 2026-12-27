//! The Tauri plugin `koe-voice`: the [`VoiceEngine`] with the real services for `@koe/voice`'s adapter, and
//! the models' catalog for the voice settings. The app adds it with one line in `src-tauri/src/lib.rs` and
//! one permission in `capabilities/default.json`; nothing else of the app knows the voice.
//!
//! | Command (`plugin:koe-voice\|…`) | Arguments | Answer |
//! |---|---|---|
//! | `subscribe` | `{ onEvent: Channel }` | nothing; the engine's events ([`crate::engine::Event::to_json`]), the platform's route events (`{event:'route', route}`) and each change of a model's state (`{event:'model', id, state}`, [`crate::models::ModelState::to_json`]) go to `onEvent`, the last subscriber's |
//! | `command` | `{ command }`: one [`crate::engine::Command`] as JSON | nothing, or `{ kind:'bad_command', message }` |
//! | `models` | — | each model of the catalog ([`crate::models::ModelEntry::to_json`]) |
//! | `voices` | `{ language? }` | the voices, ordered ([`crate::models::VoiceEntry::to_json`]) |
//! | `model_download`, `model_cancel`, `model_delete` | `{ id }` | nothing, or `{ kind:'unknown_model', message }` |
//! | `log` | `{ event, facts? }` | nothing; one line of the voice log written by `@koe/voice`'s voice mode |
//! | `open_microphone_privacy` | — | nothing; opens the system's privacy settings of the microphone (macOS, Windows), or `{ kind:'unsupported' }` elsewhere, `{ kind:'failed' }` when the system could not open them |
//!
//! The engine, its threads and the device monitor start with the first `subscribe`: until voice is used, the plugin
//! holds only the catalog. The models live in the app's data folder, `voice-models/`, the voice log in its
//! `logs/voice.jsonl` ([`crate::log`]) and the utterances the user keeps in its `voice-recordings/` ([`Recordings`]), and the user's voice print in its `voice-print.json` ([`VoicePrints`]).

use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use serde::Serialize;
use serde_json::{Map, Value};
use tauri::ipc::Channel;
use tauri::plugin::{Builder, TauriPlugin};
use tauri::{Manager, Runtime, State};

use crate::catalog::{CAMPPLUS_DIM, CAMPPLUS_SV_EN_VOXCELEB};
use crate::engine::services::{real_services, real_threads, MicRoutes, ModelPaths, Outputs};
use crate::engine::{
    Command, Event, Recordings, SpeakerEmbedder, SpeakerFailure, SpeakerServices, VoiceEngine,
    VoicePrints,
};
use crate::locale::Locale;
use crate::log::{app_voice_log, VoiceLog};
use crate::models::Unverified;
use crate::models::{CatalogOptions, ModelCatalog, ModelState};
use crate::routes::{DeviceMonitor, RouteEvent};

/// The plugin's name: its commands are `plugin:koe-voice|…` and its permission `koe-voice:default`.
pub const PLUGIN_NAME: &str = "koe-voice";

fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}

/// An error of a command: a code and a detail for the logs (never shown as is).
#[derive(Debug, Serialize)]
pub struct VoiceError {
    pub kind: &'static str,
    pub message: String,
}

impl VoiceError {
    fn new(kind: &'static str, message: impl Into<String>) -> Self {
        Self {
            kind,
            message: message.into(),
        }
    }
}

type Subscriber = Arc<Mutex<Option<Channel<Value>>>>;

struct Voice {
    catalog: ModelCatalog,
    /// The utterances the user keeps, in the app's data folder.
    recordings: Arc<Recordings>,
    /// The user's voice print, in the app's data folder (biometric: never elsewhere).
    prints: Arc<VoicePrints>,
    log: Arc<dyn VoiceLog>,
    subscriber: Subscriber,
    engine: Mutex<Option<VoiceEngine>>,
    monitor: Mutex<Option<DeviceMonitor>>,
}

impl Voice {
    fn emit(subscriber: &Subscriber, event: Value) {
        if let Some(channel) = lock(subscriber).as_ref() {
            let _ = channel.send(event);
        }
    }

    /// The engine, started on first use with the microphone, the default outputs and the catalog's models.
    fn engine(&self) -> Result<VoiceEngine, VoiceError> {
        let mut engine = lock(&self.engine);
        if let Some(engine) = engine.as_ref() {
            return Ok(engine.clone());
        }
        let io = |e: std::io::Error| VoiceError::new("voice_unavailable", e.to_string());
        let models = ModelPaths {
            silero: self.catalog.silero().map_err(io)?,
            parakeet: self.catalog.parakeet_dir(),
            tts: self.catalog.model_dir(),
        };
        let routes = Arc::new(MicRoutes::new(self.log.clone()));
        let mut services =
            real_services(routes, models, Outputs::Device, self.log.clone()).map_err(io)?;
        services.recordings = Some(self.recordings.clone());
        let speaker_model = self.catalog.speaker_model();
        services.speaker = Some(SpeakerServices {
            // The model is hashed before each load: one that is not the pinned one is deleted, never loaded.
            load: Arc::new(move || {
                let path = speaker_model().map_err(|e| match e {
                    Unverified::NotInstalled => {
                        SpeakerFailure::new(SpeakerFailure::NO_MODEL, "not installed")
                    }
                    Unverified::Corrupt => SpeakerFailure::new(
                        SpeakerFailure::MODEL_CORRUPT,
                        "not the pinned file: deleted",
                    ),
                })?;
                let embedder = crate::sherpa::CamPlusEmbedder::load(&path)
                    .map_err(|e| SpeakerFailure::new(SpeakerFailure::MODEL_FAILED, e))?;
                if embedder.dim() != CAMPPLUS_DIM {
                    return Err(SpeakerFailure::new(
                        SpeakerFailure::MODEL_FAILED,
                        format!("embeddings of {} values", embedder.dim()),
                    ));
                }
                Ok(Arc::new(embedder) as Arc<dyn SpeakerEmbedder>)
            }),
            prints: self.prints.clone(),
        });
        let subscriber = self.subscriber.clone();
        let started = VoiceEngine::new(
            services,
            real_threads().map_err(io)?,
            Arc::new(move |event: Event| Self::emit(&subscriber, event.to_json())),
        );
        // The platform's route events, for the adapter's `postRouteEvent`.
        let subscriber = self.subscriber.clone();
        let routes_sink = Arc::new(move |event: RouteEvent| {
            Self::emit(&subscriber, Event::Route(event.to_json()).to_json())
        });
        *lock(&self.monitor) = DeviceMonitor::start(routes_sink.clone(), self.log.clone()).ok();
        if let Err(e) = crate::platform::watch_sleep(routes_sink) {
            self.log.log(
                "route_sleep_unavailable",
                crate::facts![("error", e.to_string())],
            );
        }
        *engine = Some(started.clone());
        Ok(started)
    }

    fn shutdown(&self) {
        if let Some(engine) = lock(&self.engine).take() {
            engine.shutdown();
        }
        if let Some(monitor) = lock(&self.monitor).take() {
            monitor.stop();
        }
    }
}

/// The plugin, with the models in the app's data folder.
pub fn init<R: Runtime>() -> TauriPlugin<R> {
    Builder::new(PLUGIN_NAME)
        .invoke_handler(tauri::generate_handler![
            subscribe,
            command,
            models,
            voices,
            model_download,
            model_cancel,
            model_delete,
            log,
            open_microphone_privacy
        ])
        .setup(|app, _api| {
            let data = app.path().app_data_dir()?;
            let root = data.join("voice-models");
            let tauri::async_runtime::RuntimeHandle::Tokio(runtime) =
                tauri::async_runtime::handle();
            // The voice log, in every build.
            let log = app_voice_log(&data);
            let subscriber: Subscriber = Arc::new(Mutex::new(None));
            // Each change of a model's state goes to the subscriber too (the settings follow it).
            let models_subscriber = subscriber.clone();
            let options = CatalogOptions {
                local_copies: std::env::var_os("KOE_VOICE_LOCAL_MODELS").map(Into::into),
                log: log.clone(),
                on_change: Some(Arc::new(move |id: &'static str, state: &ModelState| {
                    Voice::emit(
                        &models_subscriber,
                        serde_json::json!({"event": "model", "id": id, "state": state.to_json()}),
                    )
                })),
                ..CatalogOptions::default()
            };
            let catalog = ModelCatalog::new(root, runtime, options);
            app.manage(Voice {
                catalog,
                recordings: Arc::new(Recordings::new(data.join(Recordings::FOLDER))),
                prints: Arc::new(VoicePrints::new(
                    data.join(VoicePrints::FILE),
                    CAMPPLUS_SV_EN_VOXCELEB.id,
                    CAMPPLUS_DIM,
                )),
                log,
                subscriber,
                engine: Mutex::new(None),
                monitor: Mutex::new(None),
            });
            Ok(())
        })
        .on_drop(|app| {
            if let Some(voice) = app.try_state::<Voice>() {
                voice.shutdown();
            }
        })
        .build()
}

#[tauri::command]
async fn subscribe(voice: State<'_, Voice>, on_event: Channel<Value>) -> Result<(), VoiceError> {
    *lock(&voice.subscriber) = Some(on_event);
    voice.engine().map(|_| ())
}

#[tauri::command]
async fn command(voice: State<'_, Voice>, command: Value) -> Result<(), VoiceError> {
    let command = Command::from_json(command).map_err(|e| VoiceError::new("bad_command", e))?;
    voice.engine()?.handle(command);
    Ok(())
}

/// One line of the voice log from voice mode (a report that could not be sent, a handoff skipped…): the same file as
/// the services' lines, never shown to the user.
#[tauri::command]
async fn log(
    voice: State<'_, Voice>,
    event: String,
    facts: Option<Map<String, Value>>,
) -> Result<(), VoiceError> {
    voice.log.log(&event, facts.unwrap_or_default());
    Ok(())
}

#[tauri::command]
async fn models(voice: State<'_, Voice>) -> Result<Vec<Value>, VoiceError> {
    Ok(voice
        .catalog
        .entries()
        .iter()
        .map(|e| e.to_json())
        .collect())
}

#[tauri::command]
async fn voices(
    voice: State<'_, Voice>,
    language: Option<String>,
) -> Result<Vec<Value>, VoiceError> {
    let language = language.map(|tag| Locale::for_language_tag(&tag));
    Ok(voice
        .catalog
        .voices(language.as_ref())
        .iter()
        .map(|v| v.to_json())
        .collect())
}

fn unknown(e: crate::models::UnknownModel) -> VoiceError {
    VoiceError::new("unknown_model", e.0)
}

#[tauri::command]
async fn model_download(voice: State<'_, Voice>, id: String) -> Result<(), VoiceError> {
    voice.catalog.download(&id).map(|_| ()).map_err(unknown)
}

#[tauri::command]
async fn model_cancel(voice: State<'_, Voice>, id: String) -> Result<(), VoiceError> {
    voice.catalog.cancel(&id).map_err(unknown)
}

#[tauri::command]
async fn model_delete(voice: State<'_, Voice>, id: String) -> Result<(), VoiceError> {
    voice.catalog.delete(&id).await.map_err(unknown)
}

/// The privacy settings of the microphone in macOS's System Settings (the Mac app's onboarding opens the same).
#[cfg(target_os = "macos")]
const MICROPHONE_PRIVACY_URL: &str =
    "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone";

/// Opens the system's privacy settings of the microphone, offered by the voice bar and the voice test when the system
/// denies the app the microphone. macOS and Windows have them.
#[tauri::command]
async fn open_microphone_privacy() -> Result<(), VoiceError> {
    open_privacy().await
}

#[cfg(target_os = "macos")]
async fn open_privacy() -> Result<(), VoiceError> {
    let status = tauri::async_runtime::spawn_blocking(|| {
        std::process::Command::new("/usr/bin/open")
            .arg(MICROPHONE_PRIVACY_URL)
            .status()
    })
    .await
    .map_err(|e| VoiceError::new("failed", e.to_string()))?
    .map_err(|e| VoiceError::new("failed", e.to_string()))?;
    if status.success() {
        Ok(())
    } else {
        Err(VoiceError::new(
            "failed",
            format!("open exited with {status}"),
        ))
    }
}

#[cfg(windows)]
async fn open_privacy() -> Result<(), VoiceError> {
    use windows_sys::Win32::UI::Shell::ShellExecuteW;
    use windows_sys::Win32::UI::WindowsAndMessaging::SW_SHOWNORMAL;

    let wide = |text: &str| -> Vec<u16> { text.encode_utf16().chain([0]).collect() };
    let (open, url) = (
        wide("open"),
        wide(crate::platform::windows::MICROPHONE_PRIVACY_URL),
    );
    // SAFETY: both strings are NUL-terminated and outlive the call; no window, parameters nor folder.
    let result = unsafe {
        ShellExecuteW(
            std::ptr::null_mut(),
            open.as_ptr(),
            url.as_ptr(),
            std::ptr::null(),
            std::ptr::null(),
            SW_SHOWNORMAL,
        )
    };
    // ShellExecute answers a value above 32 when it opened.
    if result as isize > 32 {
        Ok(())
    } else {
        Err(VoiceError::new(
            "failed",
            format!("ShellExecute answered {}", result as isize),
        ))
    }
}

#[cfg(not(any(target_os = "macos", windows)))]
async fn open_privacy() -> Result<(), VoiceError> {
    Err(VoiceError::new(
        "unsupported",
        "this system has no privacy settings of the microphone",
    ))
}
