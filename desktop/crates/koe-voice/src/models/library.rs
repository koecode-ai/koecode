//! The models the app offers: one [`ModelStore`] per archive of [`crate::catalog::ARCHIVES`] (Parakeet and
//! the TTS voice models), with its size, its license and its state, the actions download, cancel and delete, the
//! ordered list of voices, Silero inside the app, and the folder functions the real services take
//! ([`crate::sherpa::parakeet::InstalledDir`], [`crate::sherpa::ModelDir`]).
//!
//! The pins live in [`crate::catalog`]; this is their state on disk. Everything goes into one folder of the app's
//! data (`root`): `<dir_name>/` per installed model, the `.part` and `.staging` of a download, and Silero's file.

use std::io;
use std::path::{Path, PathBuf};
use std::sync::Arc;

use serde_json::{json, Value};
use tokio::runtime::Handle;
use tokio::sync::watch;

use crate::catalog::{
    self, License, ModelArchive, CAMPPLUS_SV_EN_VOXCELEB, PARAKEET_V3_INT8, TTS_VOICES,
};
use crate::locale::Locale;
use crate::log::{NoLog, VoiceLog};
use crate::sherpa::parakeet::InstalledDir;
use crate::sherpa::{tts_voice, ModelDir};
use crate::speech::TtsVoice;

use super::http::SharedClient;
use super::silero::install_silero;
use super::store::{
    free_space, DownloadJob, FreeSpace, ModelState, ModelStore, StoreOptions, Unverified,
};

/// What a model is for.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum ModelKind {
    /// Parakeet, the only recognizer.
    Recognizer,
    /// A TTS model, with one voice or more.
    Voice,
    /// The speaker filter's model (CAM++).
    Speaker,
}

impl ModelKind {
    pub fn of(archive: &ModelArchive) -> ModelKind {
        if archive.id == PARAKEET_V3_INT8.id {
            ModelKind::Recognizer
        } else if archive.id == CAMPPLUS_SV_EN_VOXCELEB.id {
            ModelKind::Speaker
        } else {
            ModelKind::Voice
        }
    }

    pub fn code(self) -> &'static str {
        match self {
            ModelKind::Recognizer => "recognizer",
            ModelKind::Voice => "voice",
            ModelKind::Speaker => "speaker",
        }
    }
}

/// One model as the settings show it.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct ModelEntry {
    pub archive: &'static ModelArchive,
    pub kind: ModelKind,
    pub state: ModelState,
}

impl ModelEntry {
    pub fn id(&self) -> &'static str {
        self.archive.id
    }

    /// The download's size.
    pub fn download_bytes(&self) -> u64 {
        self.archive.size
    }

    /// The space it takes once installed.
    pub fn installed_bytes(&self) -> u64 {
        self.archive.installed_size()
    }

    pub fn license(&self) -> License {
        self.archive.license
    }

    /// The ids of the voices that need it.
    pub fn voice_ids(&self) -> Vec<&'static str> {
        TTS_VOICES
            .iter()
            .filter(|v| v.model.id == self.archive.id)
            .map(|v| v.id)
            .collect()
    }

    /// The shape the interface receives: `{"id", "kind", "downloadBytes", "installedBytes", "license": {"spdx",
    /// "attribution", "source"}, "voices": [ids], "state": `[`ModelState::to_json`]`}`.
    pub fn to_json(&self) -> Value {
        let license = self.license();
        json!({
            "id": self.id(),
            "kind": self.kind.code(),
            "downloadBytes": self.download_bytes(),
            "installedBytes": self.installed_bytes(),
            "license": {
                "spdx": license.spdx,
                "attribution": license.attribution,
                "source": license.source,
            },
            "voices": self.voice_ids(),
            "state": self.state.to_json(),
        })
    }
}

/// One voice of the TTS with whether its model is installed.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct VoiceEntry {
    pub voice: TtsVoice,
    pub installed: bool,
}

impl VoiceEntry {
    /// `{"id", "name", "locale", "quality", "model", "installed"}`.
    pub fn to_json(&self) -> Value {
        json!({
            "id": self.voice.id,
            "name": self.voice.name,
            "locale": self.voice.locale.to_string(),
            "quality": self.voice.quality,
            "model": self.voice.model,
            "installed": self.installed,
        })
    }
}

/// Told of every change of a model's state (its id and the new state), from the thread that changed it.
pub type CatalogListener = Arc<dyn Fn(&'static str, &ModelState) + Send + Sync>;

/// How the catalog is set up beyond its folder.
pub struct CatalogOptions {
    /// A folder with development copies, `<dir_name>/` each (the feasibility check's cache, for one): a complete
    /// one takes the download's place and is never deleted.
    pub local_copies: Option<PathBuf>,
    pub log: Arc<dyn VoiceLog>,
    pub on_change: Option<CatalogListener>,
    /// The client of the downloads.
    pub http: SharedClient,
    pub free_space: FreeSpace,
    pub progress_step_bytes: u64,
}

impl Default for CatalogOptions {
    fn default() -> Self {
        Self {
            local_copies: None,
            log: Arc::new(NoLog),
            on_change: None,
            http: SharedClient::default(),
            free_space: Arc::new(free_space),
            progress_step_bytes: 1 << 20,
        }
    }
}

/// See the module. Cheap to clone.
#[derive(Clone)]
pub struct ModelCatalog {
    root: PathBuf,
    stores: Arc<Vec<(&'static ModelArchive, ModelStore)>>,
}

/// An id that is not in the catalog.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct UnknownModel(pub String);

impl ModelCatalog {
    /// The catalog of [`crate::catalog::ARCHIVES`] in `root`, downloading on `runtime`.
    pub fn new(root: impl Into<PathBuf>, runtime: Handle, options: CatalogOptions) -> Self {
        Self::of(root, catalog::ARCHIVES, runtime, options)
    }

    /// The catalog of `archives` (the tests give their own).
    pub fn of(
        root: impl Into<PathBuf>,
        archives: &[&'static ModelArchive],
        runtime: Handle,
        options: CatalogOptions,
    ) -> Self {
        let root = root.into();
        let stores = archives
            .iter()
            .map(|&archive| {
                let on_change = options.on_change.clone().map(|listener| {
                    let id = archive.id;
                    Arc::new(move |state: &ModelState| listener(id, state))
                        as super::store::StateListener
                });
                let store = ModelStore::new(
                    root.clone(),
                    *archive,
                    options.http.clone(),
                    runtime.clone(),
                    StoreOptions {
                        local_override: options
                            .local_copies
                            .as_ref()
                            .map(|d| d.join(archive.dir_name)),
                        log: options.log.clone(),
                        progress_step_bytes: options.progress_step_bytes,
                        free_space: options.free_space.clone(),
                        on_change,
                    },
                );
                (archive, store)
            })
            .collect();
        Self {
            root,
            stores: Arc::new(stores),
        }
    }

    /// The folder of the models.
    pub fn root(&self) -> &Path {
        &self.root
    }

    /// Every model, in the catalog's order (Parakeet first).
    pub fn entries(&self) -> Vec<ModelEntry> {
        self.stores
            .iter()
            .map(|&(archive, ref store)| ModelEntry {
                archive,
                kind: ModelKind::of(archive),
                state: store.state(),
            })
            .collect()
    }

    pub fn store(&self, id: &str) -> Result<&ModelStore, UnknownModel> {
        self.stores
            .iter()
            .find(|(archive, _)| archive.id == id)
            .map(|(_, store)| store)
            .ok_or_else(|| UnknownModel(id.to_string()))
    }

    pub fn state(&self, id: &str) -> Result<ModelState, UnknownModel> {
        self.store(id).map(ModelStore::state)
    }

    /// Follows the state of one model.
    pub fn subscribe(&self, id: &str) -> Result<watch::Receiver<ModelState>, UnknownModel> {
        self.store(id).map(ModelStore::subscribe)
    }

    /// Starts downloading a model (or joins the download in progress).
    pub fn download(&self, id: &str) -> Result<DownloadJob, UnknownModel> {
        self.store(id).map(ModelStore::start)
    }

    /// Stops a model's download, keeping what was downloaded.
    pub fn cancel(&self, id: &str) -> Result<(), UnknownModel> {
        self.store(id).map(ModelStore::cancel)
    }

    /// Deletes a model's download and partial archive (never a development copy).
    pub async fn delete(&self, id: &str) -> Result<(), UnknownModel> {
        self.store(id)?.delete().await;
        Ok(())
    }

    /// Parakeet's installed folder, for [`crate::sherpa::ParakeetSpeechToText::new`]. `None` without it, and the
    /// recognizer says `NeedsModel`.
    pub fn parakeet_dir(&self) -> InstalledDir {
        let store = self.store(PARAKEET_V3_INT8.id).ok().cloned();
        Arc::new(move || store.as_ref().and_then(ModelStore::installed_dir))
    }

    /// CAM++'s model file for the speaker filter ([`crate::sherpa::CamPlusEmbedder::load`]), its SHA-256 checked
    /// each time before it is loaded ([`ModelStore::verified_dir`]).
    pub fn speaker_model(&self) -> Arc<dyn Fn() -> Result<PathBuf, Unverified> + Send + Sync> {
        let store = self.store(CAMPPLUS_SV_EN_VOXCELEB.id).ok().cloned();
        Arc::new(move || {
            let dir = store
                .as_ref()
                .ok_or(Unverified::NotInstalled)?
                .verified_dir()?;
            Ok(dir.join(CAMPPLUS_SV_EN_VOXCELEB.files[0].name))
        })
    }

    /// Each model's installed folder, for [`crate::sherpa::SherpaTts::new`].
    pub fn model_dir(&self) -> ModelDir {
        let stores = self.stores.clone();
        Arc::new(move |archive: &'static ModelArchive| {
            stores
                .iter()
                .find(|(a, _)| a.id == archive.id)
                .and_then(|(_, store)| store.installed_dir())
        })
    }

    /// The voices of `language` (all when `None`), ordered as the settings list them ([`TtsVoice::ordered`]), each
    /// with whether its model is installed.
    pub fn voices(&self, language: Option<&Locale>) -> Vec<VoiceEntry> {
        let voices: Vec<TtsVoice> = TTS_VOICES.iter().map(tts_voice).collect();
        TtsVoice::ordered(&voices, language)
            .into_iter()
            .map(|voice| {
                let installed = voice
                    .model
                    .as_deref()
                    .and_then(|id| self.store(id).ok())
                    .is_some_and(|s| s.installed_dir().is_some());
                VoiceEntry { voice, installed }
            })
            .collect()
    }

    /// Silero's file, written into the models folder from the binary when needed ([`install_silero`]).
    pub fn silero(&self) -> io::Result<PathBuf> {
        install_silero(&self.root)
    }
}
