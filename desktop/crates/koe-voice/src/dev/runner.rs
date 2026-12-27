//! Android's `VoiceDebugCommands`: the development commands over the app's own services (the same
//! [`real_services`] as the Tauri plugin), each with its events in the voice log.

use std::collections::HashSet;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Condvar, Mutex, MutexGuard, PoisonError};
use std::thread::JoinHandle;
use std::time::{Duration, Instant};

use serde_json::Value;

use super::command::{DevCommand, ListenOptions};
use super::listen::{run_listen, ListenServices, ListenSummary};
use crate::catalog::PARAKEET_V3_INT8;
use crate::engine::services::{real_services, real_threads, MicRoutes, ModelPaths, Outputs};
use crate::engine::{Command, Event, VoiceEngine};
use crate::facts;
use crate::locale::Locale;
use crate::log::VoiceLog;
use crate::models::{CatalogOptions, ModelCatalog};
use crate::recognition::{
    availability_or_unsupported, select_recognizer, RecognizerChoice, SpeechToText,
};
use crate::routes::DeviceSnapshot;
use crate::time::MonotonicClock;

fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}

/// The longest a command waits for its end (a long `speak`, a model's download aside).
const COMMAND_DEADLINE: Duration = Duration::from_secs(300);

/// Where the commands find things.
pub struct DevSetup {
    /// The app's data folder: the models in `voice-models/` (as the app's).
    pub data: PathBuf,
    /// A folder of development copies of the models (`<dir_name>/` each), as `KOE_VOICE_LOCAL_MODELS` for the app.
    pub local_models: Option<PathBuf>,
    /// The outputs: the default device, or none (each clip consumed in real time, its end reported).
    pub outputs: Outputs,
    pub log: Arc<dyn VoiceLog>,
}

/// A command started: wait for its end with [`Running::wait`].
pub enum Running {
    /// It is done.
    Done,
    /// A `listen` on its thread.
    Listen(JoinHandle<Result<ListenSummary, String>>),
    /// A `speak` or a `tone`: done when this holds.
    Until(Box<dyn Fn() -> bool + Send>),
}

impl Running {
    /// Waits for the command to end (a `listen`'s summary when it was one).
    pub fn wait(self) -> Result<Option<ListenSummary>, String> {
        match self {
            Running::Done => Ok(None),
            Running::Listen(thread) => thread
                .join()
                .map_err(|_| "listen panicked".to_string())?
                .map(Some),
            Running::Until(done) => {
                let until = Instant::now() + COMMAND_DEADLINE;
                while !done() {
                    if Instant::now() >= until {
                        return Err("timed out".into());
                    }
                    std::thread::sleep(Duration::from_millis(20));
                }
                Ok(None)
            }
        }
    }
}

/// The development commands over one set of services. A `listen` runs on its own thread, one at a time.
pub struct DevCommands {
    log: Arc<dyn VoiceLog>,
    catalog: ModelCatalog,
    runtime: Option<RuntimeThread>,
    engine: VoiceEngine,
    listen: Arc<ListenServices>,
    /// The `listen` in progress: its flag, cleared by `stop`.
    listening: Arc<Mutex<Option<Arc<AtomicBool>>>>,
    messages: AtomicU64,
    tones: Arc<(Mutex<HashSet<u64>>, Condvar)>,
    next_token: AtomicU64,
}

impl DevCommands {
    pub fn new(setup: DevSetup) -> Result<Self, String> {
        let log = setup.log;
        let runtime = RuntimeThread::start().map_err(|e| e.to_string())?;
        let catalog = ModelCatalog::new(
            setup.data.join("voice-models"),
            runtime.handle.clone(),
            CatalogOptions {
                local_copies: setup.local_models,
                log: log.clone(),
                ..CatalogOptions::default()
            },
        );
        let silero = catalog.silero().map_err(|e| e.to_string())?;
        let models = ModelPaths {
            silero: silero.clone(),
            parakeet: catalog.parakeet_dir(),
            tts: catalog.model_dir(),
        };
        let services = real_services(
            Arc::new(MicRoutes::new(log.clone())),
            models,
            setup.outputs,
            log.clone(),
        )
        .map_err(|e| e.to_string())?;
        let recognizer: Arc<dyn SpeechToText> = services
            .recognizers
            .first()
            .cloned()
            .ok_or("no recognizer")?;
        let listen = Arc::new(ListenServices {
            silero,
            recognizer,
            gate: services.gate.clone(),
            clock: services.clock.clone() as Arc<dyn MonotonicClock>,
            log: log.clone(),
        });
        let tones: Arc<(Mutex<HashSet<u64>>, Condvar)> = Arc::default();
        let ended = tones.clone();
        let engine = VoiceEngine::new(
            services,
            real_threads().map_err(|e| e.to_string())?,
            // The engine logs its events itself; the commands only wait for the tones' ends.
            Arc::new(move |event: Event| {
                if let Event::ToneEnded { token } = event {
                    lock(&ended.0).remove(&token);
                    ended.1.notify_all();
                }
            }),
        );
        Ok(Self {
            log,
            catalog,
            runtime: Some(runtime),
            engine,
            listen,
            listening: Arc::default(),
            messages: AtomicU64::new(0),
            tones,
            next_token: AtomicU64::new(0),
        })
    }

    /// Runs `command`: logs `command` (or `command_error` when it cannot run) and starts it.
    pub fn run(&self, command: DevCommand) -> Result<Running, String> {
        let mut facts = facts![("name", command.name())];
        if let Value::Object(options) = command.to_json() {
            facts.extend(options);
        }
        self.log.log("command", facts);
        let started = self.start(command.clone());
        if let Err(error) = &started {
            self.log.log(
                "command_error",
                facts![("name", command.name()), ("error", error.as_str())],
            );
        }
        started
    }

    /// Parses `words` and runs them; a command that does not parse is a `command_error` too.
    pub fn run_words<S: AsRef<str>>(&self, words: &[S]) -> Result<Running, String> {
        match DevCommand::parse(words) {
            Ok(command) => self.run(command),
            Err(error) => {
                let name = words.first().map(|w| w.as_ref()).unwrap_or("");
                self.log.log(
                    "command_error",
                    facts![("name", name), ("error", error.as_str())],
                );
                Err(error)
            }
        }
    }

    fn start(&self, command: DevCommand) -> Result<Running, String> {
        match command {
            DevCommand::Listen(options) => self.listen(options),
            DevCommand::Speak {
                text,
                locale,
                voice,
                speed,
            } => {
                let message = self.messages.fetch_add(1, Ordering::SeqCst) + 1;
                self.engine.handle(Command::Speak {
                    message,
                    text,
                    locale,
                    voice,
                    speed,
                });
                let engine = self.engine.clone();
                Ok(Running::Until(Box::new(move || !engine.tts_busy())))
            }
            DevCommand::Tone(tone) => {
                let token = self.next_token.fetch_add(1, Ordering::SeqCst) + 1;
                lock(&self.tones.0).insert(token);
                let name = tone.kind().trim_start_matches("tone.").to_string();
                self.engine.handle(Command::Tone {
                    token,
                    tone: name,
                    settings: crate::engine::protocol::ToneSettingsJson {
                        enabled: true,
                        feedback_volume: crate::tone::ToneSettings::DEFAULT_FEEDBACK_VOLUME,
                        tool_volume: crate::tone::ToneSettings::DEFAULT_TOOL_VOLUME,
                        processing_volume: crate::tone::ToneSettings::DEFAULT_PROCESSING_VOLUME,
                    },
                    speaker_muted: false,
                });
                let tones = self.tones.clone();
                Ok(Running::Until(Box::new(move || {
                    !lock(&tones.0).contains(&token)
                })))
            }
            DevCommand::Stop => {
                self.engine.handle(Command::StopTts);
                let listen = lock(&self.listening).clone();
                if let Some(active) = &listen {
                    active.store(false, Ordering::SeqCst);
                }
                self.log
                    .log("stopped", facts![("listen", listen.is_some())]);
                Ok(Running::Done)
            }
            DevCommand::Routes => {
                self.routes();
                Ok(Running::Done)
            }
            DevCommand::Voices { locale } => {
                let language = locale.as_deref().map(Locale::for_language_tag);
                let voices = self.catalog.voices(language.as_ref());
                self.log.log(
                    "voices",
                    facts![("locale", locale.clone()), ("count", voices.len())],
                );
                for voice in voices {
                    if let Value::Object(facts) = voice.to_json() {
                        self.log.log("voice", facts);
                    }
                }
                Ok(Running::Done)
            }
            DevCommand::Recognizer { locale, install } => self.recognizer(&locale, install),
        }
    }

    fn listen(&self, options: ListenOptions) -> Result<Running, String> {
        let mut slot = lock(&self.listening);
        if slot.is_some() {
            return Err("listen_running: only one listen runs at a time".into());
        }
        let active = Arc::new(AtomicBool::new(true));
        *slot = Some(active.clone());
        drop(slot);
        let services = self.listen.clone();
        let listening = self.listening.clone();
        let log = self.log.clone();
        let thread = std::thread::Builder::new()
            .name("koe-voice-listen".into())
            .spawn(move || {
                let outcome = run_listen(&options, &services, active);
                if let Err(error) = &outcome {
                    log.log(
                        "command_error",
                        facts![("name", "listen"), ("error", error.as_str())],
                    );
                }
                *lock(&listening) = None;
                outcome
            })
            .map_err(|e| {
                *lock(&self.listening) = None;
                e.to_string()
            })?;
        Ok(Running::Listen(thread))
    }

    /// `routes`: the devices, the default input, the Bluetooth inputs, the microphone's permission and the gate's
    /// Bluetooth flag (`routes`), and the facts the route machine reads (`routes`, from the engine).
    fn routes(&self) {
        match DeviceSnapshot::read() {
            Ok(devices) => {
                let mut facts = facts![
                    (
                        "bluetoothInputIds",
                        devices.bluetooth_ids().into_iter().collect::<Vec<_>>()
                    ),
                    ("micPermission", crate::platform::has_mic_permission()),
                    ("gateOnBluetooth", self.listen.gate.on_bluetooth())
                ];
                if let Value::Object(more) = devices.to_json() {
                    facts.extend(more);
                }
                self.log.log("routes", facts);
            }
            Err(error) => self
                .log
                .log("route_error", facts![("error", error.as_str())]),
        }
        self.engine.handle(Command::Routes);
    }

    /// `recognizer`: each recognizer's availability (`recognizer`), Parakeet's model (`parakeet_model`) and the
    /// effective one (`recognizer_selection`); with `install`, Parakeet's download, to its end.
    fn recognizer(&self, locale: &str, install: bool) -> Result<Running, String> {
        let locale = Locale::for_language_tag(locale);
        let recognizers = [self.listen.recognizer.clone()];
        for recognizer in &recognizers {
            let availability = availability_or_unsupported(recognizer.as_ref(), &locale);
            self.log.log(
                "recognizer",
                facts![
                    ("id", recognizer.kind().id()),
                    ("locale", locale.to_language_tag()),
                    ("availability", format!("{availability:?}"))
                ],
            );
        }
        let state = self.catalog.state(PARAKEET_V3_INT8.id).map_err(|e| e.0)?;
        self.log
            .log("parakeet_model", state_facts(&state.to_json()));
        let selection = select_recognizer(RecognizerChoice::DEFAULT, &locale, &recognizers);
        if let Value::Object(facts) = crate::engine::protocol::selection_json(&selection) {
            self.log.log("recognizer_selection", facts);
        }
        if !install {
            return Ok(Running::Done);
        }
        let job = self
            .catalog
            .download(PARAKEET_V3_INT8.id)
            .map_err(|e| e.0)?;
        self.log
            .log("recognizer_install", facts![("id", PARAKEET_V3_INT8.id)]);
        let handle = self.runtime.as_ref().map(|r| r.handle.clone());
        let log = self.log.clone();
        let thread = std::thread::spawn(move || {
            let Some(handle) = handle else {
                return Ok(ListenSummary::default());
            };
            let state = handle.block_on(job.join());
            log.log("parakeet_model", state_facts(&state.to_json()));
            Ok(ListenSummary::default())
        });
        Ok(Running::Listen(thread))
    }

    /// Stops what runs and frees the services.
    pub fn shutdown(mut self) {
        if let Some(active) = lock(&self.listening).as_ref() {
            active.store(false, Ordering::SeqCst);
        }
        self.engine.shutdown();
        if let Some(runtime) = self.runtime.take() {
            runtime.stop();
        }
    }

    /// Where the models are.
    pub fn models_root(&self) -> &Path {
        self.catalog.root()
    }
}

fn state_facts(state: &Value) -> crate::audio::Facts {
    match state {
        Value::Object(map) => map.clone(),
        other => facts![("state", other.clone())],
    }
}

/// A tokio runtime on a thread of its own, for the model catalog's downloads.
struct RuntimeThread {
    handle: tokio::runtime::Handle,
    stop: tokio::sync::oneshot::Sender<()>,
    thread: JoinHandle<()>,
}

impl RuntimeThread {
    fn start() -> std::io::Result<Self> {
        let runtime = tokio::runtime::Builder::new_current_thread()
            .enable_all()
            .build()?;
        let handle = runtime.handle().clone();
        let (stop, stopped) = tokio::sync::oneshot::channel::<()>();
        let thread = std::thread::Builder::new()
            .name("koe-voice-models".into())
            .spawn(move || {
                let _ = runtime.block_on(stopped);
            })?;
        Ok(Self {
            handle,
            stop,
            thread,
        })
    }

    fn stop(self) {
        let _ = self.stop.send(());
        let _ = self.thread.join();
    }
}
