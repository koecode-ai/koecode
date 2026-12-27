//! The Tauri adapter: the plugin `koe-project`.
//!
//! | Command (`plugin:koe-project\|…`) | Answer |
//! |---|---|
//! | `open_path { path }` | nothing; an error `{ kind: 'not_absolute' \| 'not_found' \| 'opener', message }` |
//! | `reveal { path }` | the same |
//! | `web_capabilities` | `{ screenshot, tunnel }`: whether this system's page webview can be captured, and whether it can carry a remote engine's loopback through the tunnel (`tunnel`, [`TUNNEL`]) |
//! | `web_create { id, url, bounds, events, remoteEngine? }` | nothing; the page webview `id` over the window at `bounds`, loading `url` as it is, telling `events` (a channel) what happens in it. `remoteEngine`: the page is of that remote engine (absent: of the own engine). Again with the same `id` and engine: the same webview, with the new channel, bounds and address; with another engine, a new webview |
//! | `web_bounds { id, bounds }` | nothing; moves it |
//! | `web_show { id }`, `web_hide { id }` | nothing |
//! | `web_navigate { id, url }` | nothing; loads `url` |
//! | `web_history { id, action: 'back' \| 'forward' \| 'reload' }` | whether there was a page to go to |
//! | `web_close { id }` | nothing; closes it (nothing when it is not open) |
//! | `web_snapshot { id }` | the PNG's bytes (an `ArrayBuffer`); `unsupported` where `screenshot` is false |
//! | `web_console { entries, focus? }` | only from a page webview: its console entries, to its channel; with `focus` true, after them, that the user pressed inside the page or its window took the focus (`focus`) |
//! | `web_forget_engine { engine }` | nothing; closes the page webviews of the forgotten remote engine `engine` (and their tunnels) and removes its pages' stores |
//!
//! | `preview_create { name, mime }` | `{ id, path }`: a new empty copy of a remote engine's file named `name`, in the folder of the copies, served as `mime` |
//! | `preview_append` | the copy's length; the chunk as the raw body, with the headers `koe-preview-id` and `koe-preview-offset` (where the copy ends) |
//! | `preview_finish { id }` | `{ id, path }`; the copy is complete and read only |
//! | `preview_allow { path, mime }` | the id with which the viewer reads the own engine's file at `path`, where it is |
//! | `preview_read { id, offset, length }` | up to `length` bytes (an `ArrayBuffer`, at most 2 MiB) of the open file `id` from `offset` |
//! | `preview_remove { id }` | nothing; forgets the open file `id` and removes it if it is a copy |
//!
//! Errors of the `preview_*` commands: `{ kind: 'bad_name' \| 'not_file' \| 'unknown' \| 'out_of_place' \| 'disk', message }`.
//! The window loads an open file at `koe-preview://localhost/<id>` (`http://koe-preview.localhost/<id>` on
//! Windows), by ranges (`206`) when it asks them. The folder of the copies is emptied when the app starts and when it
//! exits ([`crate::preview`]).
//!
//! Errors of the `web_*` commands: `{ kind: 'bad_id' \| 'not_web' \| 'not_open' \| 'unsupported' \| 'unavailable' \| 'system', message }`.
//! `unavailable`: a remote engine's loopback page where `tunnel` is false.
//!
//! The page webviews (`koe-web-<id>`) are children of the main window. They load pages of anywhere, so they get
//! none of the app's permissions: the window's capability does not cover their origins (it has no `remote`), and the
//! plugin adds one capability of their own, for every `http(s)` origin, with `web_console` alone. `web_console`
//! only writes into the caller's own channel.
//!
//! How each page webview is made is [`Setup::of`]'s decision. The own engine's pages are made as always. A remote
//! engine's page, where [`TUNNEL`] holds, gets its own tunnel proxy ([`PageTunnel`], over the connections core's
//! `Connections`) and its own store ([`page_store`]); it is made blank, its proxy's challenge is answered
//! (`native::answer_proxy_challenges`), and then it loads the address. Its proxy sends every loopback target into the
//! engine's tunnel while the page is open, whatever its main frame shows; a refusal of the tunnel for its main frame
//! (at a commit or a load failure) is told as `main_frame_refused`.

use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::{Arc, Mutex};

use koe_connections::Connections;
use koe_tunnel_proxy::TunnelDialer;
use serde::Serialize;
use tauri::ipc::{CapabilityBuilder, Channel};
use tauri::plugin::{Builder, TauriPlugin};
use tauri::webview::{NewWindowResponse, PageLoadEvent, WebviewBuilder};
use tauri::{AppHandle, LogicalPosition, LogicalSize, Manager, Runtime, Webview, WebviewUrl};

use crate::native;
use crate::preview::{PreviewError, Previews, Served, COPIES_DIR};
use crate::tunnel::{PageTunnel, Refused};
use crate::web::{
    engine_store, is_page_label, label_of, loopback_port, page_may_navigate, page_store, web_url,
    Bounds, ConsoleEntry, HistoryAction, LoadPhase, Setup, WebError, WebEvent, CONSOLE_SCRIPT,
    LABEL_GLOB, STORES_DIR, TUNNEL,
};
use crate::LaunchError;

/// The plugin's name: its commands are `plugin:koe-project|…` and its permission `koe-project:default`.
pub const PLUGIN_NAME: &str = "koe-project";

/// The window the page webviews go in (tauri.conf.json).
const MAIN_WINDOW: &str = "main";

/// The capability of the page webviews.
const PAGES_CAPABILITY: &str = "koe-project-web-pages";

/// The most console entries taken from one post (the app keeps 1000).
const MAX_POSTED_ENTRIES: usize = 1000;

/// The plugin.
pub fn init<R: Runtime>() -> TauriPlugin<R> {
    Builder::new(PLUGIN_NAME)
        .invoke_handler(tauri::generate_handler![
            open_path,
            reveal,
            web_capabilities,
            web_create,
            web_bounds,
            web_show,
            web_hide,
            web_navigate,
            web_history,
            web_close,
            web_snapshot,
            web_console,
            web_forget_engine,
            preview_create,
            preview_append,
            preview_finish,
            preview_allow,
            preview_read,
            preview_remove,
        ])
        .register_asynchronous_uri_scheme_protocol(PREVIEW_SCHEME, |ctx, request, responder| {
            let app = ctx.app_handle().clone();
            tauri::async_runtime::spawn_blocking(move || {
                responder.respond(preview_response(&app, &request));
            });
        })
        .setup(|app, _| {
            app.manage(WebPages::default());
            app.add_capability(pages_capability())?;
            // What an earlier run left (it ended without its exit) goes now.
            let previews = Previews::new(app.path().app_cache_dir()?.join(COPIES_DIR));
            previews.clear();
            app.manage(previews);
            Ok(())
        })
        .on_event(|app, event| {
            if let tauri::RunEvent::Exit = event {
                if let Some(previews) = app.try_state::<Previews>() {
                    previews.clear();
                }
            }
        })
        .build()
}

/// The scheme the window loads the previews' files with.
const PREVIEW_SCHEME: &str = "koe-preview";

/// The page webviews' capability: their console channel, from any `http(s)` page, and nothing else.
fn pages_capability() -> CapabilityBuilder {
    CapabilityBuilder::new(PAGES_CAPABILITY)
        .webview(LABEL_GLOB)
        .local(false)
        .remote("http://*:*".into())
        .remote("https://*:*".into())
        .permission(format!("{PLUGIN_NAME}:allow-web-console"))
}

/// What the plugin keeps of a page webview.
struct Page {
    channel: Channel<WebEvent>,
    setup: Setup,
    /// A tunneled page's proxy.
    tunnel: Option<Arc<PageTunnel>>,
}

/// Every page webview, by label.
#[derive(Default)]
struct WebPages {
    pages: Mutex<HashMap<String, Page>>,
}

impl WebPages {
    fn insert(&self, label: &str, page: Page) {
        let old = self.lock().insert(label.to_owned(), page);
        if let Some(tunnel) = old.and_then(|old| old.tunnel) {
            tunnel.close();
        }
    }

    /// The new channel of the page, if it is open with this setup; false otherwise.
    fn renew(&self, label: &str, setup: &Setup, channel: Channel<WebEvent>) -> bool {
        match self.lock().get_mut(label) {
            Some(page) if page.setup == *setup => {
                page.channel = channel;
                true
            }
            _ => false,
        }
    }

    /// Forgets the page and closes its tunnel.
    fn forget(&self, label: &str) {
        let page = self.lock().remove(label);
        if let Some(tunnel) = page.and_then(|page| page.tunnel) {
            tunnel.close();
        }
    }

    fn tunnel(&self, label: &str) -> Option<Arc<PageTunnel>> {
        self.lock().get(label).and_then(|page| page.tunnel.clone())
    }

    /// The labels of the pages of the remote engine `engine`.
    fn of_engine(&self, engine: &str) -> Vec<String> {
        self.lock()
            .iter()
            .filter(|(_, page)| page.setup.engine() == Some(engine))
            .map(|(label, _)| label.clone())
            .collect()
    }

    fn send(&self, label: &str, event: WebEvent) {
        let channel = self.lock().get(label).map(|page| page.channel.clone());
        if let Some(channel) = channel {
            let _ = channel.send(event);
        }
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, HashMap<String, Page>> {
        self.pages.lock().unwrap_or_else(|e| e.into_inner())
    }
}

fn tell<R: Runtime>(app: &AppHandle<R>, label: &str, event: WebEvent) {
    if let Some(pages) = app.try_state::<WebPages>() {
        pages.send(label, event);
    }
}

fn system(e: impl std::fmt::Display) -> WebError {
    WebError::System(e.to_string())
}

/// The tunnel of the page `label`, if it is a tunneled one.
fn tunnel_of<R: Runtime>(app: &AppHandle<R>, label: &str) -> Option<Arc<PageTunnel>> {
    app.try_state::<WebPages>()?.tunnel(label)
}

/// Tells the page that the tunnel refused its main frame at `url`.
fn tell_refused<R: Runtime>(app: &AppHandle<R>, label: &str, url: &url::Url, refused: Refused) {
    let event = WebEvent::MainFrameRefused {
        url: url.to_string(),
        port: refused.port,
        cause: refused.cause,
    };
    tell(app, label, event);
}

/// The folder of the remote engines' page stores, in the app's data folder.
fn stores<R: Runtime>(app: &AppHandle<R>) -> Result<PathBuf, WebError> {
    Ok(app.path().app_data_dir().map_err(system)?.join(STORES_DIR))
}

/// The open page webview `id`.
fn page<R: Runtime>(app: &AppHandle<R>, id: &str) -> Result<Webview<R>, WebError> {
    let label = label_of(id)?;
    app.get_webview(&label)
        .ok_or_else(|| WebError::NotOpen(id.to_owned()))
}

fn place<R: Runtime>(webview: &Webview<R>, bounds: Bounds) -> Result<(), WebError> {
    let b = bounds.sane();
    webview
        .set_bounds(tauri::Rect {
            position: LogicalPosition::new(b.x, b.y).into(),
            size: LogicalSize::new(b.width, b.height).into(),
        })
        .map_err(system)
}

#[tauri::command]
fn open_path(path: String) -> Result<(), LaunchError> {
    crate::open_path(&path)
}

#[tauri::command]
fn reveal(path: String) -> Result<(), LaunchError> {
    crate::reveal(&path)
}

/// What this system's page webview can do.
#[derive(Debug, Serialize)]
struct WebCapabilities {
    screenshot: bool,
    /// Whether a remote engine's loopback page can be shown ([`TUNNEL`]).
    tunnel: bool,
}

#[tauri::command]
fn web_capabilities() -> WebCapabilities {
    WebCapabilities {
        screenshot: native::SCREENSHOT,
        tunnel: TUNNEL,
    }
}

/// A page webview: the page's console script first in every document, what it does told to its channel, and only
/// web addresses for its main frame. A tunneled page's commit of a loopback page its `tunnel` refused is told; a
/// guarded page's main frame never goes to a loopback page.
fn page_builder<R: Runtime>(
    app: &AppHandle<R>,
    label: &str,
    url: url::Url,
    setup: &Setup,
    tunnel: Option<Arc<PageTunnel>>,
) -> WebviewBuilder<R> {
    let (navigating_app, navigating) = (app.clone(), label.to_owned());
    let (opening_app, opening) = (app.clone(), label.to_owned());
    let guarded = *setup == Setup::Guarded;
    WebviewBuilder::new(label, WebviewUrl::External(url))
        .initialization_script(CONSOLE_SCRIPT)
        .on_page_load(move |webview, payload| {
            let phase = match payload.event() {
                PageLoadEvent::Started => LoadPhase::Started,
                PageLoadEvent::Finished => LoadPhase::Finished,
            };
            let url = payload.url().clone();
            let (app, label) = (webview.app_handle(), webview.label());
            tell(
                app,
                label,
                WebEvent::PageLoad {
                    phase,
                    url: url.to_string(),
                },
            );
            // `started` is the main frame's commit on WebKitGTK, the only system with tunneled pages: a loopback page
            // the tunnel refused commits the proxy's empty answer.
            if let (Some(tunnel), LoadPhase::Started) = (&tunnel, phase) {
                if let Some(refused) = tunnel.refusal(&url) {
                    tell_refused(app, label, &url, refused);
                }
            }
        })
        .on_document_title_changed(|webview, title| {
            tell(
                webview.app_handle(),
                webview.label(),
                WebEvent::Title { title },
            );
        })
        .on_navigation(move |url| {
            let may = page_may_navigate(url) && !(guarded && loopback_port(url).is_some());
            if !may {
                let url = url.to_string();
                tell(
                    &navigating_app,
                    &navigating,
                    WebEvent::NavigationBlocked { url },
                );
            }
            may
        })
        .on_new_window(move |url, _features| {
            let url = url.to_string();
            tell(&opening_app, &opening, WebEvent::NewWindow { url });
            NewWindowResponse::Deny
        })
}

/// The page's proxy goes to its webview: `proxy_url` on WebKitGTK (no hosts left out), the switches on WebView2.
fn proxied<R: Runtime>(builder: WebviewBuilder<R>, tunnel: &PageTunnel) -> WebviewBuilder<R> {
    #[cfg(windows)]
    {
        builder.additional_browser_args(&crate::web::webview2_browser_args(tunnel.address()))
    }
    #[cfg(not(windows))]
    {
        builder.proxy_url(crate::web::proxy_url(tunnel.address()))
    }
}

#[tauri::command]
async fn web_create<R: Runtime>(
    app: AppHandle<R>,
    id: String,
    url: String,
    bounds: Bounds,
    events: Channel<WebEvent>,
    remote_engine: Option<String>,
) -> Result<(), WebError> {
    let label = label_of(&id)?;
    let url = web_url(&url)?;
    let setup = Setup::of(remote_engine.as_deref(), TUNNEL);
    setup.check_load(&url)?;
    let url = setup.page_url(url);
    let pages = app.state::<WebPages>();
    if let Some(webview) = app.get_webview(&label) {
        if pages.renew(&label, &setup, events.clone()) {
            place(&webview, bounds)?;
            webview.navigate(url).map_err(system)?;
            return webview.show().map_err(system);
        }
        // The same page id for another engine: a webview of its own is made.
        pages.forget(&label);
        webview.close().map_err(system)?;
    }
    let window = app
        .get_window(MAIN_WINDOW)
        .ok_or_else(|| WebError::System("no main window".into()))?;
    let tunnel = match setup.engine() {
        Some(engine) => Some(Arc::new(start_tunnel(&app, engine).await?)),
        None => None,
    };
    // A tunneled page is made blank and loads its address once its proxy's challenge is answered.
    let first = match tunnel {
        Some(_) => url::Url::parse("about:blank").expect("a URL"),
        None => url.clone(),
    };
    let mut builder = page_builder(&app, &label, first, &setup, tunnel.clone());
    if let (Some(engine), Some(tunnel)) = (setup.engine(), &tunnel) {
        let store = page_store(&stores(&app)?, engine, &id)?;
        std::fs::create_dir_all(&store).map_err(system)?;
        builder = proxied(builder.data_directory(store), tunnel);
    }
    pages.insert(
        &label,
        Page {
            channel: events,
            setup,
            tunnel: tunnel.clone(),
        },
    );
    let b = bounds.sane();
    // `add_child` waits for the main thread: this command is async, so it does not run there.
    let webview = match window.add_child(
        builder,
        LogicalPosition::new(b.x, b.y),
        LogicalSize::new(b.width, b.height),
    ) {
        Ok(webview) => webview,
        Err(e) => {
            pages.forget(&label);
            return Err(system(e));
        }
    };
    let (failing_app, failing_label) = (app.clone(), label.clone());
    native::watch_load_failures(&webview, move |failure| {
        let refused = tunnel_of(&failing_app, &failing_label)
            .zip(url::Url::parse(&failure.url).ok())
            .and_then(|(tunnel, url)| Some((tunnel.refusal(&url)?, url)));
        tell(
            &failing_app,
            &failing_label,
            WebEvent::LoadFailed {
                url: failure.url,
                message: failure.message,
                domain: failure.domain,
                code: failure.code,
            },
        );
        if let Some((refused, url)) = refused {
            tell_refused(&failing_app, &failing_label, &url, refused);
        }
    })?;
    if let Some(tunnel) = tunnel {
        native::answer_proxy_challenges(&webview, tunnel.address(), tunnel.credentials().clone())?;
        webview.navigate(url).map_err(system)?;
    }
    Ok(())
}

/// The proxy of a page of the remote engine `engine`, over the connections core.
async fn start_tunnel<R: Runtime>(
    app: &AppHandle<R>,
    engine: &str,
) -> Result<PageTunnel, WebError> {
    let connections = app
        .try_state::<Connections>()
        .ok_or_else(|| WebError::System("no engine connections".into()))?;
    let tunnels: Arc<dyn TunnelDialer> = Arc::new(connections.inner().clone());
    PageTunnel::start(engine, tunnels).await
}

#[tauri::command]
fn web_bounds<R: Runtime>(app: AppHandle<R>, id: String, bounds: Bounds) -> Result<(), WebError> {
    place(&page(&app, &id)?, bounds)
}

#[tauri::command]
fn web_show<R: Runtime>(app: AppHandle<R>, id: String) -> Result<(), WebError> {
    page(&app, &id)?.show().map_err(system)
}

#[tauri::command]
fn web_hide<R: Runtime>(app: AppHandle<R>, id: String) -> Result<(), WebError> {
    page(&app, &id)?.hide().map_err(system)
}

#[tauri::command]
fn web_navigate<R: Runtime>(app: AppHandle<R>, id: String, url: String) -> Result<(), WebError> {
    let url = web_url(&url)?;
    let webview = page(&app, &id)?;
    let setup = app
        .state::<WebPages>()
        .lock()
        .get(webview.label())
        .map(|page| page.setup.clone());
    let Some(setup) = setup else {
        return webview.navigate(url).map_err(system);
    };
    setup.check_load(&url)?;
    let url = setup.page_url(url);
    webview.navigate(url).map_err(system)
}

#[tauri::command]
async fn web_history<R: Runtime>(
    app: AppHandle<R>,
    id: String,
    action: HistoryAction,
) -> Result<bool, WebError> {
    let webview = page(&app, &id)?;
    match action {
        HistoryAction::Reload => webview.reload().map(|_| true).map_err(system),
        HistoryAction::Back => native::go(&webview, true).await,
        HistoryAction::Forward => native::go(&webview, false).await,
    }
}

#[tauri::command]
fn web_close<R: Runtime>(app: AppHandle<R>, id: String) -> Result<(), WebError> {
    let label = label_of(&id)?;
    // The page's tunnel closes with it.
    app.state::<WebPages>().forget(&label);
    match app.get_webview(&label) {
        Some(webview) => webview.close().map_err(system),
        None => Ok(()),
    }
}

/// Closes the page webviews of the forgotten remote engine `engine`, with their tunnels, and removes the stores of its
/// pages.
#[tauri::command]
async fn web_forget_engine<R: Runtime>(app: AppHandle<R>, engine: String) -> Result<(), WebError> {
    let store = engine_store(&stores(&app)?, &engine)?;
    let pages = app.state::<WebPages>();
    for label in pages.of_engine(&engine) {
        pages.forget(&label);
        if let Some(webview) = app.get_webview(&label) {
            webview.close().map_err(system)?;
        }
    }
    tauri::async_runtime::spawn_blocking(move || match std::fs::remove_dir_all(&store) {
        Err(e) if e.kind() != std::io::ErrorKind::NotFound => Err(system(e)),
        _ => Ok(()),
    })
    .await
    .map_err(system)?
}

#[tauri::command]
async fn web_snapshot<R: Runtime>(
    app: AppHandle<R>,
    id: String,
) -> Result<tauri::ipc::Response, WebError> {
    let webview = page(&app, &id)?;
    native::snapshot(&webview)
        .await
        .map(tauri::ipc::Response::new)
}

fn previews<R: Runtime>(app: &AppHandle<R>) -> tauri::State<'_, Previews> {
    app.state::<Previews>()
}

#[tauri::command]
async fn preview_create<R: Runtime>(
    app: AppHandle<R>,
    name: String,
    mime: String,
) -> Result<crate::preview::Created, PreviewError> {
    previews(&app).create(&name, &mime)
}

/// The chunk comes as the raw body (no JSON array of numbers), its copy and place in the headers.
#[tauri::command]
async fn preview_append<R: Runtime>(
    app: AppHandle<R>,
    request: tauri::ipc::Request<'_>,
) -> Result<u64, PreviewError> {
    let header = |name: &str| {
        request
            .headers()
            .get(name)
            .and_then(|value| value.to_str().ok())
            .map(str::to_owned)
    };
    let id = header("koe-preview-id").unwrap_or_default();
    let offset = header("koe-preview-offset")
        .and_then(|offset| offset.parse::<u64>().ok())
        .ok_or_else(|| PreviewError::OutOfPlace(format!("{id}: no offset")))?;
    let tauri::ipc::InvokeBody::Raw(bytes) = request.body() else {
        return Err(PreviewError::OutOfPlace(format!("{id}: not a raw chunk")));
    };
    previews(&app).append(&id, offset, bytes)
}

#[tauri::command]
async fn preview_finish<R: Runtime>(
    app: AppHandle<R>,
    id: String,
) -> Result<crate::preview::Created, PreviewError> {
    previews(&app).finish(&id)
}

#[tauri::command]
async fn preview_allow<R: Runtime>(
    app: AppHandle<R>,
    path: String,
    mime: String,
) -> Result<String, PreviewError> {
    previews(&app).allow(&path, &mime)
}

#[tauri::command]
async fn preview_read<R: Runtime>(
    app: AppHandle<R>,
    id: String,
    offset: u64,
    length: u64,
) -> Result<tauri::ipc::Response, PreviewError> {
    let range = previews(&app).read(&id, offset, length)?;
    Ok(tauri::ipc::Response::new(range.bytes))
}

#[tauri::command]
async fn preview_remove<R: Runtime>(app: AppHandle<R>, id: String) -> Result<(), PreviewError> {
    previews(&app).remove(&id);
    Ok(())
}

/// The id of a `koe-preview` address: its path's first segment (`/<id>` or `/<id>/<name>`).
fn preview_id(path: &str) -> &str {
    path.trim_start_matches('/').split('/').next().unwrap_or("")
}

/// The scheme's answer: the part of the open file its `Range` asks (the first part without one), or a whole image;
/// `404` for anything else.
fn preview_response<R: Runtime>(
    app: &AppHandle<R>,
    request: &tauri::http::Request<Vec<u8>>,
) -> tauri::http::Response<Vec<u8>> {
    use tauri::http::{header, Response, StatusCode};
    let range = request
        .headers()
        .get(header::RANGE)
        .and_then(|value| value.to_str().ok());
    let served = match app.try_state::<Previews>() {
        Some(previews) => previews.serve(preview_id(request.uri().path()), range),
        None => Served::NotFound,
    };
    let builder = Response::builder().header(header::ACCEPT_RANGES, "bytes");
    let response = match served {
        Served::Whole { bytes, mime } => builder
            .status(StatusCode::OK)
            .header(header::CONTENT_TYPE, mime)
            .header(header::CONTENT_LENGTH, bytes.len())
            .body(bytes),
        Served::Part {
            start,
            bytes,
            size,
            mime,
        } => {
            let end = start + (bytes.len() as u64).max(1) - 1;
            builder
                .status(StatusCode::PARTIAL_CONTENT)
                .header(header::CONTENT_TYPE, mime)
                .header(header::CONTENT_RANGE, format!("bytes {start}-{end}/{size}"))
                .header(header::CONTENT_LENGTH, bytes.len())
                .body(bytes)
        }
        Served::Unsatisfiable { size } => builder
            .status(StatusCode::RANGE_NOT_SATISFIABLE)
            .header(header::CONTENT_RANGE, format!("bytes */{size}"))
            .body(Vec::new()),
        Served::NotFound => builder.status(StatusCode::NOT_FOUND).body(Vec::new()),
    };
    response.unwrap_or_else(|_| {
        let mut failed = tauri::http::Response::new(Vec::new());
        *failed.status_mut() = StatusCode::INTERNAL_SERVER_ERROR;
        failed
    })
}

/// From the page's console script: only a page webview may post, and only into its own channel. `focus`: the user
/// pressed inside the page, or its window took the focus; told after the entries, with nothing of the page's.
#[tauri::command]
fn web_console<R: Runtime>(
    webview: Webview<R>,
    entries: Vec<ConsoleEntry>,
    focus: Option<bool>,
) -> Result<(), WebError> {
    let label = webview.label();
    if !is_page_label(label) {
        return Err(WebError::NotOpen(label.to_owned()));
    }
    for event in posted_events(entries, focus) {
        tell(webview.app_handle(), label, event);
    }
    Ok(())
}

/// What one post of the page's script tells: its console entries (the last [`MAX_POSTED_ENTRIES`], none when it
/// brings none), then the focus notice when `focus` is true.
fn posted_events(mut entries: Vec<ConsoleEntry>, focus: Option<bool>) -> Vec<WebEvent> {
    if entries.len() > MAX_POSTED_ENTRIES {
        entries.drain(..entries.len() - MAX_POSTED_ENTRIES);
    }
    let mut events = Vec::new();
    if !entries.is_empty() {
        events.push(WebEvent::Console { entries });
    }
    if focus == Some(true) {
        events.push(WebEvent::Focus);
    }
    events
}

#[cfg(test)]
mod tests {
    use std::str::FromStr;

    use tauri::ipc::RuntimeCapability;
    use tauri::utils::acl::capability::{CapabilityFile, PermissionEntry};
    use tauri::utils::acl::RemoteUrlPattern;

    use super::*;

    #[test]
    fn a_preview_address_names_its_id_first() {
        assert_eq!(preview_id("/abc123"), "abc123");
        assert_eq!(preview_id("/abc123/doc.pdf"), "abc123");
        assert_eq!(preview_id("/"), "");
        assert_eq!(preview_id(""), "");
    }

    #[test]
    fn a_post_tells_its_entries_then_the_focus() {
        let entry = |n: i64| ConsoleEntry {
            level: "log".into(),
            message: format!("m{n}"),
            timestamp: n,
        };
        assert_eq!(
            posted_events(vec![entry(1)], None),
            vec![WebEvent::Console {
                entries: vec![entry(1)]
            }]
        );
        assert_eq!(posted_events(vec![], Some(true)), vec![WebEvent::Focus]);
        assert_eq!(
            posted_events(vec![entry(1)], Some(true)),
            vec![
                WebEvent::Console {
                    entries: vec![entry(1)]
                },
                WebEvent::Focus
            ]
        );
        assert_eq!(posted_events(vec![], Some(false)), vec![]);
        assert_eq!(posted_events(vec![], None), vec![]);
        let many: Vec<ConsoleEntry> = (0..(MAX_POSTED_ENTRIES as i64 + 5)).map(entry).collect();
        let events = posted_events(many, None);
        let [WebEvent::Console { entries }] = events.as_slice() else {
            panic!("one console event")
        };
        assert_eq!(entries.len(), MAX_POSTED_ENTRIES);
        assert_eq!(entries[0].timestamp, 5);
    }

    #[test]
    fn the_pages_may_only_post_their_console_from_any_web_origin() {
        let CapabilityFile::Capability(capability) = pages_capability().build() else {
            panic!("one capability")
        };
        assert_eq!(capability.webviews, vec![LABEL_GLOB.to_owned()]);
        assert!(capability.windows.is_empty());
        let permissions: Vec<String> = capability
            .permissions
            .iter()
            .map(|p| match p {
                PermissionEntry::PermissionRef(id) => id.get().to_owned(),
                PermissionEntry::ExtendedPermission { identifier, .. } => {
                    identifier.get().to_owned()
                }
            })
            .collect();
        assert_eq!(permissions, vec!["koe-project:allow-web-console"]);
        assert!(!capability.local, "not for the app's own origin");
        let urls = capability.remote.expect("remote origins").urls;
        let patterns: Vec<RemoteUrlPattern> = urls
            .iter()
            .map(|u| RemoteUrlPattern::from_str(u).unwrap())
            .collect();
        let matches = |address: &str| {
            let url = url::Url::parse(address).unwrap();
            patterns.iter().any(|p| p.test(&url))
        };
        assert!(matches("http://localhost:5173/app?x=1#y"));
        assert!(matches("https://example.com/"));
        assert!(matches("http://192.168.1.20:8080/a/b"));
        assert!(!matches("tauri://localhost/index.html"));
        assert!(!matches("file:///etc/passwd"));
    }
}
