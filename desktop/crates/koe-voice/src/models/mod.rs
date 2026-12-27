//! The models of the voice on disk: their download, check and atomic install
//! ([`store::ModelStore`], Android's `ParakeetModelStore` made generic), the catalog the settings show
//! ([`library::ModelCatalog`]), Silero inside the app ([`silero`]) and the HTTP client of the downloads ([`http`]).
//! The pins (URL, sizes, SHA-256, licenses) are in [`crate::catalog`].

pub mod http;
pub mod library;
pub mod silero;
pub mod store;

pub use library::{
    CatalogListener, CatalogOptions, ModelCatalog, ModelEntry, ModelKind, UnknownModel, VoiceEntry,
};
pub use silero::{install_silero, SILERO_VAD_ONNX};
pub use store::{
    free_space, DownloadJob, FreeSpace, ModelError, ModelState, ModelStore, StateListener,
    StoreOptions, Unverified,
};
