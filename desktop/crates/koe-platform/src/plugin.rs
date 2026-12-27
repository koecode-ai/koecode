//! The Tauri adapter: the plugin `koe-platform`, and the two plugins of the window it brings
//! ([`single_instance`], [`window_state`]). The app adds the three in `src-tauri/src/lib.rs`, the single
//! instance first: Tauri holds its plugin store while a plugin starts, so a plugin cannot add another from its
//! own setup.
//!
//! | Command (`plugin:koe-platform\|…`) | Arguments | Answer |
//! |---|---|---|
//! | `system` | — | `{ os: 'linux' \| 'macos' \| 'windows', language: 'es' \| 'en', locale: string \| null, hostname, windowEffect: 'vibrancy' \| 'mica' \| 'none', windowButtons: { left, right } \| null, windowResizeEdges: boolean }` (buttons: `'minimize' \| 'maximize' \| 'close'`; null on macOS; resize edges: whether the page draws them, only on Windows) |
//! | `window_corners` | — | the radius of the window's corners the page clips its content to, in CSS pixels (GTK's frame on Linux; 0 while they are square, and on macOS and Windows); each change is the event [`WINDOW_CORNERS_EVENT`](crate::frame::WINDOW_CORNERS_EVENT) with the radius |
//! | `read_file` | `{ root: 'data' \| 'cache', path }` | the raw bytes; error `not_found` when there is no file |
//! | `write_file` | raw binary body, headers `koe-root` and `koe-path` | nothing (replaced atomically) |
//! | `set_aside` | `{ root, path }` | whether there was a file (moved to `<path>.corrupt`) |
//! | `notify` | `{ id, title, body, sound?, actions? }` (`sound`: `'system' \| 'none' \| 'message' \| 'bell' \| 'complete'`, the system's when absent; `actions`: its buttons, `[{ id, label }]`, shown only where the notification server has them) | nothing, once the system took it (on Linux, when the notification server answers: pending while it does not, the window never waiting); error `system` when it was refused or there is no notification server or bus; a click is the event [`NOTIFICATION_CLICKED_EVENT`] `{ id }`, a button pressed the same event `{ id, action }` |
//! | `withdraw` | `{ id }` | nothing |
//! | `preview_notification_sound` | `{ sound }` | Plays the sound event without posting a notification. |
//! | `notification_permission` | — | `'allowed' \| 'denied'` (always `'allowed'` on Linux) |
//! | `open_notification_settings` | — | nothing; the system's notification settings open (nothing on Linux) |
//! | `focus` | — | brings the window to the front |
//! | `exit` | — | quits the app (the engine goes on: see `@koe/shell`'s `quit.ts`) |
//! | `pick_folder` | `{ title?, start? }` | the folder chosen in the system's picker, or null when cancelled |
//! | `copy_text` | `{ text }` | nothing; the text is in the system's clipboard (error `invalid` when empty) |
//! | `open_url` | `{ url }` | nothing; the page opens in the system's browser (`http`/`https` only: error `invalid`) |
//! | `open_folder` | `{ path }` | nothing; the folder opens in the system's file manager (an existing absolute folder only: error `invalid`) |
//! | `tray_available` | — | whether this desktop shows tray icons (on Linux, a StatusNotifierWatcher on the bus) |
//! | `keep_in_tray` | `{ enabled }` | nothing; while enabled, closing the window hides it and the app goes on |
//! | `ask_before_closing` | `{ enabled }` | nothing; while enabled, a close that would quit the app is told to the page (`koe-platform:close-requested`) instead |
//! | `sleep_modes` | — | the «Evitar el reposo» modes this system can hold (`'never' \| 'idle_only' \| 'always'`), `never` first |
//! | `set_sleep_prevention` | `{ mode }` | nothing; `mode` is held until another one, `never` or the app's end (error `system`) |
//!
//! Errors are `{ kind, message }`.

use std::sync::Arc;

use serde::{Deserialize, Serialize};
use tauri::ipc::{CommandArg, CommandItem, Invoke, InvokeBody, InvokeError, Request, Response};
use tauri::plugin::{Builder, TauriPlugin};
use tauri::{AppHandle, Emitter, Manager, RunEvent, Runtime, State, WindowEvent};

use crate::chrome::{
    current_window_buttons, current_window_effect, current_window_resize_edges, WindowButtons,
    WindowEffect,
};
use crate::device::{open_local_folder, open_web_url, DeviceError, SystemClipboard};
use crate::files::{AppFiles, FilesError};
use crate::frame::WindowCorners;
use crate::locale::{current_os, system_language, Language};
use crate::notifications::{
    notification_permission as current_notification_permission,
    open_notification_settings as open_system_notification_settings, NotificationAction,
    NotificationPermission, NotificationSound, Notifier, Shown, SystemNotification,
    SystemNotifications,
};
use crate::sleep::{SleepKeeper, SleepPrevention, SystemSleep};
use crate::tray::{
    tray_available as desktop_has_tray, OnClose, WindowClose, CLOSE_REQUESTED_EVENT,
};

/// The plugin's name: its commands are `plugin:koe-platform|…` and its permission `koe-platform:default`.
pub const PLUGIN_NAME: &str = "koe-platform";

/// The event of a click on a notification, `{ id }`, or of one of its buttons, `{ id, action }`. After a click the
/// window is already in front when it comes; a button leaves it where it was (the app answers without opening).
pub const NOTIFICATION_CLICKED_EVENT: &str = "koe-platform:notification-clicked";

/// The headers of `write_file`.
const ROOT_HEADER: &str = "koe-root";
const PATH_HEADER: &str = "koe-path";

/// The label of the app's window (tauri.conf.json).
const MAIN_WINDOW: &str = "main";

#[derive(Debug, Serialize)]
struct ApiError {
    kind: String,
    message: String,
}

impl ApiError {
    fn new(kind: &str, message: impl std::fmt::Display) -> Self {
        Self {
            kind: kind.to_owned(),
            message: message.to_string(),
        }
    }
}

impl From<DeviceError> for ApiError {
    fn from(e: DeviceError) -> Self {
        ApiError::new(e.kind(), e)
    }
}

impl From<FilesError> for ApiError {
    fn from(e: FilesError) -> Self {
        ApiError::new(e.kind(), e)
    }
}

/// The two directories of the app's files.
struct Roots {
    data: AppFiles,
    cache: AppFiles,
}

#[derive(Debug, Clone, Copy, Deserialize)]
#[serde(rename_all = "lowercase")]
enum Root {
    Data,
    Cache,
}

impl Roots {
    fn get(&self, root: Root) -> &AppFiles {
        match root {
            Root::Data => &self.data,
            Root::Cache => &self.cache,
        }
    }
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct SystemInfo {
    os: &'static str,
    language: Language,
    locale: Option<String>,
    /// This computer's name: the device name the engines show.
    hostname: String,
    /// The effect behind the window's sidebar (tauri.<os>.conf.json).
    window_effect: WindowEffect,
    /// The window buttons the page draws; None on macOS, where the system draws them.
    window_buttons: Option<WindowButtons>,
    /// Whether the page draws the edges that resize the window (only on Windows).
    window_resize_edges: bool,
}

#[derive(Debug, Clone, Serialize)]
struct Clicked {
    id: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    action: Option<String>,
}

/// A second run of the app brings the window that is already open to the front, and ends. The first of
/// the app's plugins.
pub fn single_instance<R: Runtime>() -> TauriPlugin<R> {
    tauri_plugin_single_instance::init(|app, _args, _cwd| bring_to_front(app))
}

/// The window's size and position between launches, kept by `tauri-plugin-window-state`. Whether it is
/// visible is not kept: the window always opens shown. Nor are its decorations: they are tauri.<os>.conf.json's
/// (none on Windows and Linux, where the page draws its own bar), and a state saved before would bring the
/// system's title bar back. On Linux its size is kept by GTK's frame instead (frame.rs: tao would have it grow by
/// the frame's shadow at each launch).
pub fn window_state<R: Runtime>() -> TauriPlugin<R> {
    tauri_plugin_window_state::Builder::default()
        .with_state_flags(window_state_flags())
        .build()
}

/// What `window_state` saves and restores: everything but whether the window is visible and its decorations, and
/// on Linux its size.
fn window_state_flags() -> tauri_plugin_window_state::StateFlags {
    use tauri_plugin_window_state::StateFlags;
    let flags = StateFlags::all() - StateFlags::VISIBLE - StateFlags::DECORATIONS;
    if cfg!(any(target_os = "macos", windows)) {
        flags
    } else {
        flags - StateFlags::SIZE
    }
}

/// GTK's frame for the window on Linux (frame.rs), added by the app after [`init`], whose radius of the corners it
/// keeps: the window opens hidden, gets the frame and its size, and shows framed. Only for the app's real runtime:
/// the mock runtime of the plugins' tests has no GTK window. Nothing on macOS and Windows.
pub fn frame() -> TauriPlugin<tauri::Wry> {
    let builder = Builder::new("koe-platform-frame");
    #[cfg(not(any(target_os = "macos", windows)))]
    let builder = builder
        .setup(|app, _| {
            app.manage(crate::frame::NormalSize::default());
            Ok(())
        })
        .on_window_ready(|window| {
            if window.label() != MAIN_WINDOW {
                return;
            }
            let size = window
                .path()
                .app_config_dir()
                .ok()
                .and_then(|dir| crate::frame::FrameSize::read(&dir));
            let app = window.app_handle().clone();
            let sized = app.clone();
            let _ = crate::frame::frame_window(
                &window,
                size,
                move |radius| {
                    if app
                        .try_state::<WindowCorners>()
                        .is_some_and(|corners| corners.set(radius))
                    {
                        let _ = app.emit(crate::frame::WINDOW_CORNERS_EVENT, radius);
                    }
                },
                move |size| sized.state::<crate::frame::NormalSize>().set(size),
            );
            let _ = window.show();
        })
        // The window's size, kept when the app quits.
        .on_event(|app, event| {
            if let RunEvent::Exit = event {
                if let (Some(size), Ok(dir)) = (
                    app.state::<crate::frame::NormalSize>().get(),
                    app.path().app_config_dir(),
                ) {
                    let _ = size.write(&dir);
                }
            }
        });
    builder.build()
}

/// The system's dialogs (`tauri-plugin-dialog`), which [`pick_folder`] opens. Added by the app beside the others:
/// a plugin cannot add another from its own setup.
pub fn dialog<R: Runtime>() -> TauriPlugin<R> {
    tauri_plugin_dialog::init()
}

/// The commands of `generate_handler!`: all but [`COMMANDS_BY_HAND`].
fn commands<R: Runtime>() -> impl Fn(Invoke<R>) -> bool + Send + Sync + 'static {
    tauri::generate_handler![
        system,
        window_corners,
        read_file,
        write_file,
        set_aside,
        withdraw,
        preview_notification_sound,
        notification_permission,
        open_notification_settings,
        focus,
        exit,
        pick_folder,
        copy_text,
        clipboard_images,
        open_url,
        open_folder,
        tray_available,
        keep_in_tray,
        ask_before_closing,
        sleep_modes,
        set_sleep_prevention
    ]
}

#[cfg(any(windows, target_os = "linux"))]
type Network = std::sync::Mutex<Option<crate::network::Monitor>>;

#[cfg(any(windows, target_os = "linux"))]
fn stop_network<R: Runtime>(app: &AppHandle<R>) {
    if let Some(network) = app.try_state::<Network>() {
        network.lock().unwrap_or_else(|e| e.into_inner()).take();
    }
}

/// Forward a native drop to the main webview without exposing filesystem paths.
pub fn handle_file_drop<R: Runtime>(app: &AppHandle<R>, label: &str, drop: &tauri::DragDropEvent) {
    if label == MAIN_WINDOW {
        #[cfg(windows)]
        let scale = app
            .get_window(label)
            .and_then(|w| w.scale_factor().ok())
            .unwrap_or(1.);
        #[cfg(not(windows))]
        let scale = 1.;
        if let Some(payload) = app
            .state::<crate::clipboard_images::Drops>()
            .receive(drop, scale)
        {
            let _ = app.emit_to(
                tauri::EventTarget::webview(MAIN_WINDOW),
                "koe-platform:drop",
                payload,
            );
        }
    }
}

/// The plugin: the system's language and OS, the app's files, notifications and the window to the front.
pub fn init<R: Runtime>() -> TauriPlugin<R> {
    let commands = commands::<R>();
    Builder::new(PLUGIN_NAME)
        .invoke_handler(move |invoke| {
            if invoke.message.command() == COMMANDS_BY_HAND[0] {
                notify(invoke);
                return true;
            }
            commands(invoke)
        })
        .setup(|app, _api| {
            let paths = app.path();
            app.manage(Roots {
                data: AppFiles::new(paths.app_data_dir()?),
                cache: AppFiles::new(paths.app_cache_dir()?),
            });
            #[cfg(any(windows, target_os = "linux"))]
            {
                let handle = app.clone();
                let monitor = crate::network::Monitor::start(Box::new(move |event, change| {
                    let _ = handle.emit(event, change);
                }));
                if monitor.is_err() {
                    eprintln!("network_monitor_unavailable");
                }
                app.manage(Network::new(monitor.ok()));
            }
            app.manage(SystemClipboard::default());
            app.manage(crate::clipboard_images::Drops::default());
            app.manage(WindowCorners::default());
            app.manage(WindowClose::default());
            app.manage(SleepKeeper::new(Box::new(SystemSleep)));
            let handle = app.clone();
            app.manage(Notifier::new(
                Arc::new(SystemNotifications::default()),
                move |id, action| {
                    if action.is_none() {
                        bring_to_front(&handle);
                    }
                    let _ = handle.emit(
                        NOTIFICATION_CLICKED_EVENT,
                        Clicked {
                            id: id.to_owned(),
                            action: action.map(str::to_owned),
                        },
                    );
                },
            ));
            Ok(())
        })
        .on_drop(|_app| {
            #[cfg(any(windows, target_os = "linux"))]
            stop_network(&_app);
        })
        // Windows 11 rounds the corners of the window that draws its own title bar only when asked (chrome.rs).
        .on_window_ready(|window| {
            #[cfg(windows)]
            if let Ok(hwnd) = window.hwnd() {
                // SAFETY: the handle of the window that is ready.
                let _ = unsafe { crate::chrome::round_corners(hwnd.0) };
            }
            #[cfg(not(windows))]
            let _ = window;
        })
        // With the tray icon up, closing the window hides it: the app goes on in the tray.
        .on_event(|app, event| {
            match event {
                RunEvent::WindowEvent {
                    label,
                    event: WindowEvent::DragDrop(drop),
                    ..
                }
                | RunEvent::WebviewEvent {
                    label,
                    event: tauri::WebviewEvent::DragDrop(drop),
                    ..
                } => handle_file_drop(app, label, drop),
                _ => {}
            }
            // Quitting lets go of «Evitar el reposo» (the process's end would too), and takes away the notifications
            // still on screen: the system would keep them, and the next run does not know them (it shows again
            // the alerts still in force).
            if let RunEvent::Exit = event {
                #[cfg(any(windows, target_os = "linux"))]
                stop_network(app);
                let _ = app.state::<SleepKeeper>().set(SleepPrevention::Never);
                app.state::<Notifier>().withdraw_all();
            }
            if let RunEvent::WindowEvent {
                label,
                event: WindowEvent::CloseRequested { api, .. },
                ..
            } = event
            {
                if label == MAIN_WINDOW {
                    match app.state::<WindowClose>().requested() {
                        OnClose::Hide => {
                            api.prevent_close();
                            if let Some(window) = app.get_window(MAIN_WINDOW) {
                                let _ = window.hide();
                            }
                        }
                        OnClose::Ask => {
                            api.prevent_close();
                            bring_to_front(app);
                            let _ = app.emit(CLOSE_REQUESTED_EVENT, ());
                        }
                        OnClose::Quit => {}
                    }
                }
            }
        })
        .build()
}

fn bring_to_front<R: Runtime>(app: &AppHandle<R>) {
    if let Some(window) = app.get_window(MAIN_WINDOW) {
        let _ = window.unminimize();
        let _ = window.show();
        let _ = window.set_focus();
    }
}

/// On a blocking thread: on Linux the window buttons may ask `gsettings`.
#[tauri::command]
async fn system() -> SystemInfo {
    match tauri::async_runtime::spawn_blocking(system_info).await {
        Ok(info) => info,
        Err(_) => system_info(),
    }
}

fn system_info() -> SystemInfo {
    let (locale, language) = system_language();
    SystemInfo {
        os: current_os(),
        language,
        locale,
        hostname: gethostname::gethostname().to_string_lossy().into_owned(),
        window_effect: current_window_effect(),
        window_buttons: current_window_buttons(),
        window_resize_edges: current_window_resize_edges(),
    }
}

/// The radius of the window's corners the page clips its content to now (frame.rs).
#[tauri::command]
fn window_corners(corners: State<'_, WindowCorners>) -> u32 {
    corners.radius()
}

#[tauri::command]
async fn read_file(
    roots: State<'_, Roots>,
    root: Root,
    path: String,
) -> Result<Response, ApiError> {
    match roots.get(root).read(&path)? {
        Some(bytes) => Ok(Response::new(bytes)),
        None => Err(ApiError::new("not_found", format!("no file {path}"))),
    }
}

#[tauri::command]
async fn write_file(roots: State<'_, Roots>, request: Request<'_>) -> Result<(), ApiError> {
    let header = |name: &str| {
        request
            .headers()
            .get(name)
            .and_then(|v| v.to_str().ok())
            .map(str::to_owned)
            .ok_or_else(|| ApiError::new("bad_request", format!("no {name} header")))
    };
    let root = match header(ROOT_HEADER)?.as_str() {
        "data" => Root::Data,
        "cache" => Root::Cache,
        other => return Err(ApiError::new("bad_request", format!("no root {other}"))),
    };
    // The path travels percent-encoded: a header carries no other bytes.
    let path = percent_decode(&header(PATH_HEADER)?)
        .ok_or_else(|| ApiError::new("bad_request", "the path is not percent-encoded UTF-8"))?;
    let InvokeBody::Raw(bytes) = request.body() else {
        return Err(ApiError::new(
            "bad_request",
            "the file must be a raw binary body",
        ));
    };
    roots.get(root).write(&path, bytes)?;
    Ok(())
}

#[tauri::command]
async fn set_aside(roots: State<'_, Roots>, root: Root, path: String) -> Result<bool, ApiError> {
    Ok(roots.get(root).set_aside(&path)?)
}

/// The commands answered by hand, outside `generate_handler!` (`scripts/check-plugins.ts` reads this list too).
const COMMANDS_BY_HAND: &[&str] = &["notify"];

/// `notify`, answered by hand: the notification is handed to the system right away, on the thread that takes the
/// window's calls (the main one) and in their order, as a command of `generate_handler!` that does not wait: a
/// `withdraw` that comes after never overtakes it. The answer, how it went, comes when the system tells: at once on
/// macOS and Windows, and on Linux when the notification server answers the notifier's thread. Nothing waits for
/// that: a server that never answers leaves this call pending, never the window.
fn notify<R: Runtime>(invoke: Invoke<R>) {
    fn arg<'a, R: Runtime, T: CommandArg<'a, R>>(
        invoke: &'a Invoke<R>,
        key: &'static str,
    ) -> Result<T, InvokeError> {
        T::from_command(CommandItem {
            plugin: Some(PLUGIN_NAME),
            name: "notify",
            key,
            message: &invoke.message,
            acl: &invoke.acl,
        })
    }
    let notification = (|| {
        Ok::<_, InvokeError>(SystemNotification {
            id: arg(&invoke, "id")?,
            title: arg(&invoke, "title")?,
            body: arg(&invoke, "body")?,
            sound: NotificationSound::from_id(
                arg::<R, Option<String>>(&invoke, "sound")?.as_deref(),
            ),
            actions: arg::<R, Option<Vec<NotificationAction>>>(&invoke, "actions")?
                .unwrap_or_default(),
        })
    })();
    let notification = match notification {
        Ok(notification) => notification,
        Err(e) => return invoke.resolver.invoke_error(e),
    };
    let shown = invoke
        .message
        .webview()
        .state::<Notifier>()
        .show(notification);
    invoke.resolver.respond_async(async move {
        let system = |e: &dyn std::fmt::Display| InvokeError::from(ApiError::new("system", e));
        match shown {
            Ok(Shown::Now) => Ok(()),
            Ok(Shown::Later(result)) => match result.await {
                Ok(Ok(())) => Ok(()),
                Ok(Err(e)) => Err(system(&e)),
                Err(_) => Err(system(&"the app is ending")),
            },
            Err(e) => Err(system(&e)),
        }
    });
}

#[tauri::command]
async fn preview_notification_sound(sound: String) -> Result<(), ApiError> {
    NotificationSound::from_id(Some(&sound))
        .preview()
        .map_err(|e| ApiError::new("system", e))
}

#[tauri::command]
fn notification_permission() -> NotificationPermission {
    current_notification_permission()
}

#[tauri::command]
fn open_notification_settings() -> Result<(), ApiError> {
    open_system_notification_settings().map_err(|e| ApiError::new("system", e))
}

#[tauri::command]
fn withdraw(notifier: State<'_, Notifier>, id: String) {
    notifier.withdraw(&id);
}

#[tauri::command]
fn focus<R: Runtime>(app: AppHandle<R>) {
    bring_to_front(&app);
}

#[tauri::command]
fn exit<R: Runtime>(app: AppHandle<R>) {
    app.exit(0);
}

/// The system's folder picker over the window, titled `title` and opened at `start` when given. The folder chosen,
/// or `None` when cancelled. It waits on a blocking thread: the picker runs on the main one.
#[tauri::command]
async fn pick_folder<R: Runtime>(
    app: AppHandle<R>,
    title: Option<String>,
    start: Option<String>,
) -> Result<Option<String>, ApiError> {
    use tauri_plugin_dialog::DialogExt;
    let mut picker = app.dialog().file();
    if let Some(title) = title {
        picker = picker.set_title(title);
    }
    if let Some(start) = start.filter(|start| !start.is_empty()) {
        picker = picker.set_directory(start);
    }
    if let Some(window) = app.get_window(MAIN_WINDOW) {
        picker = picker.set_parent(&window);
    }
    let chosen = tauri::async_runtime::spawn_blocking(move || picker.blocking_pick_folder())
        .await
        .map_err(|e| ApiError::new("system", e))?;
    match chosen {
        None => Ok(None),
        Some(path) => path
            .into_path()
            .map(|path| Some(path.to_string_lossy().into_owned()))
            .map_err(|e| ApiError::new("system", e)),
    }
}

#[tauri::command]
async fn clipboard_images<R: Runtime>(
    _app: AppHandle<R>,
    drop_id: Option<u64>,
) -> Result<Response, String> {
    let contents = if let Some(id) = drop_id {
        _app.state::<crate::clipboard_images::Drops>()
            .take(id)
            .ok_or("expired drop")?
    } else {
        #[cfg(target_os = "linux")]
        let contents = {
            let (tx, rx) = tokio::sync::oneshot::channel();
            _app.run_on_main_thread(move || crate::clipboard_images::request(tx))
                .map_err(|e| e.to_string())?;
            rx.await.map_err(|e| e.to_string())?
        };
        #[cfg(windows)]
        let contents = crate::clipboard_images::files();
        #[cfg(not(any(windows, target_os = "linux")))]
        let contents = crate::clipboard_images::Contents::Files(Vec::new());
        contents
    };
    tauri::async_runtime::spawn_blocking(move || contents.read())
        .await
        .map_err(|e| e.to_string())?
        .map(Response::new)
}

/// Puts `text` in the system's clipboard (the engine's `clipboard.copy`), with the window in front or not. On a
/// blocking thread: the clipboard may wait on the display server.
#[tauri::command]
async fn copy_text<R: Runtime>(app: AppHandle<R>, text: String) -> Result<(), ApiError> {
    tauri::async_runtime::spawn_blocking(move || app.state::<SystemClipboard>().copy(&text))
        .await
        .map_err(|e| ApiError::new("unavailable", e))?
        .map_err(ApiError::from)
}

/// Opens `url` in the system's browser (the engine's `browser.open_url`): `http` and `https` only.
#[tauri::command]
fn open_url(url: String) -> Result<(), ApiError> {
    Ok(open_web_url(&url)?)
}

/// Opens a folder of this computer in the system's file manager (the project menu's «Abrir en Finder»).
#[tauri::command]
fn open_folder(path: String) -> Result<(), ApiError> {
    Ok(open_local_folder(&path)?)
}

/// Whether this desktop shows tray icons. On a blocking thread: on Linux it asks the session bus.
#[tauri::command]
async fn tray_available() -> bool {
    tauri::async_runtime::spawn_blocking(desktop_has_tray)
        .await
        .unwrap_or(false)
}

/// The tray icon is up (`enabled`) or gone: closing the window hides it, or quits the app.
#[tauri::command]
fn keep_in_tray(close: State<'_, WindowClose>, enabled: bool) {
    close.keep_in_tray(enabled);
}

/// The page asks before the window closes (`enabled`: something would be lost) or lets it close. The page also says it
/// when it hears [`CLOSE_REQUESTED_EVENT`], which tells the core it is there to ask.
#[tauri::command]
fn ask_before_closing(close: State<'_, WindowClose>, enabled: bool) {
    close.ask_before_closing(enabled);
}

/// The «Evitar el reposo» modes this system can hold. Off the main thread: logind is asked over the system bus.
#[tauri::command(async)]
fn sleep_modes(keeper: State<'_, SleepKeeper>) -> Vec<SleepPrevention> {
    keeper.supported()
}

/// Holds «Evitar el reposo» `mode` from now on (`never`: nothing).
#[tauri::command(async)]
fn set_sleep_prevention(
    keeper: State<'_, SleepKeeper>,
    mode: SleepPrevention,
) -> Result<(), ApiError> {
    keeper.set(mode).map_err(|e| ApiError::new("system", e))
}

/// `encodeURIComponent`'s inverse.
fn percent_decode(text: &str) -> Option<String> {
    let bytes = text.as_bytes();
    let mut out = Vec::with_capacity(bytes.len());
    let mut i = 0;
    while i < bytes.len() {
        if bytes[i] == b'%' {
            let hex = std::str::from_utf8(bytes.get(i + 1..i + 3)?).ok()?;
            out.push(u8::from_str_radix(hex, 16).ok()?);
            i += 3;
        } else {
            out.push(bytes[i]);
            i += 1;
        }
    }
    String::from_utf8(out).ok()
}

#[cfg(test)]
mod tests {
    use super::*;
    use tauri_plugin_window_state::StateFlags;

    #[test]
    fn window_state_keeps_neither_visibility_nor_decorations() {
        let flags = window_state_flags();
        assert!(!flags.contains(StateFlags::DECORATIONS));
        // On Linux the size is GTK's frame's (frame.rs); the rest is the plugin's everywhere.
        assert_eq!(
            flags.contains(StateFlags::SIZE),
            cfg!(any(target_os = "macos", windows))
        );
        assert!(flags.contains(StateFlags::POSITION | StateFlags::MAXIMIZED));
        assert!(!flags.contains(StateFlags::VISIBLE));
    }

    #[test]
    fn system_answer_names_the_chrome_in_camel_case() {
        let answer = serde_json::to_value(system_info()).unwrap();
        assert!(answer.get("windowEffect").is_some());
        assert!(answer.get("windowButtons").is_some());
    }
}
