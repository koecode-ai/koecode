//! What the page webview needs of the system's own webview, through Tauri's `with_webview` (on the main thread):
//! the screenshot, the history (whether there is a page to go back or forward to) and the load failures,
//! which Tauri does not tell.
//!
//! - Linux and the BSDs, WebKitGTK: `webkit_web_view_get_snapshot` of the visible region → cairo → PNG;
//!   `can_go_back`/`go_back`; the `load-failed` signal.
//! - macOS, WKWebView: `takeSnapshotWithConfiguration:completionHandler:` → `NSImage` → `NSBitmapImageRep` → PNG;
//!   `canGoBack`/`goBack`; the navigation delegate's `didFail…Navigation`, through a proxy in front of wry's
//!   delegate.
//! - Windows, WebView2: `CapturePreview` of the controller's webview as PNG into a memory stream. The history through
//!   the page's `history`, and no load failures yet.
//! - Elsewhere: no screenshot ([`SCREENSHOT`] is false, so the interface does not announce it), the history through
//!   the page's `history`, no load failures.
//!
//! And, on WebKitGTK only, the answer to a tunneled page's proxy challenge ([`answer_proxy_challenges`]).

use std::net::SocketAddr;

use koe_tunnel_proxy::Credentials;

use tauri::{Runtime, Webview};

use crate::web::WebError;

/// Whether this system's page webview can be captured: the interface announces `screenshot` only then, as the
/// core's `web_capabilities` says it.
pub const SCREENSHOT: bool = cfg!(any(webkitgtk, target_os = "macos", windows));

/// How long the system's webview may take to answer.
#[cfg(any(webkitgtk, target_os = "macos", windows))]
const ANSWER_TIME: std::time::Duration = std::time::Duration::from_secs(8);

/// A load that failed, as the system tells it.
#[derive(Debug, Clone)]
pub struct LoadFailure {
    pub url: String,
    pub message: String,
    pub domain: String,
    pub code: i64,
}

/// What hears the load failures, on the main thread.
#[cfg(any(webkitgtk, target_os = "macos"))]
type OnFailure = Box<dyn Fn(LoadFailure)>;

fn system(e: impl std::fmt::Display) -> WebError {
    WebError::System(e.to_string())
}

/// Runs `run` with the system's webview on the main thread and waits, off it, for what it sends.
#[cfg(any(webkitgtk, target_os = "macos", windows))]
async fn with_platform_view<R: Runtime, T: Send + 'static>(
    webview: &Webview<R>,
    run: impl FnOnce(tauri::webview::PlatformWebview, Answer<T>) + Send + 'static,
) -> Result<T, WebError> {
    let (tx, rx) = std::sync::mpsc::channel();
    webview
        .with_webview(move |view| run(view, Answer(tx)))
        .map_err(system)?;
    tauri::async_runtime::spawn_blocking(move || rx.recv_timeout(ANSWER_TIME))
        .await
        .map_err(system)?
        .map_err(|_| WebError::System("the web view did not answer".into()))?
}

/// Where the main thread sends its answer (once).
#[cfg(any(webkitgtk, target_os = "macos", windows))]
struct Answer<T>(std::sync::mpsc::Sender<Result<T, WebError>>);

#[cfg(any(webkitgtk, target_os = "macos", windows))]
impl<T> Answer<T> {
    fn send(self, value: Result<T, WebError>) {
        let _ = self.0.send(value);
    }
}

/// Goes one page back (or forward) in the history: false when there is none to go to.
#[cfg(any(webkitgtk, target_os = "macos"))]
pub async fn go<R: Runtime>(webview: &Webview<R>, back: bool) -> Result<bool, WebError> {
    with_platform_view(webview, move |view, answer| {
        answer.send(Ok(platform::go(view, back)))
    })
    .await
}

/// Goes one page back (or forward) through the page's `history`: whether there was one is not known here.
#[cfg(not(any(webkitgtk, target_os = "macos")))]
pub async fn go<R: Runtime>(webview: &Webview<R>, back: bool) -> Result<bool, WebError> {
    webview
        .eval(if back {
            "history.back()"
        } else {
            "history.forward()"
        })
        .map_err(system)?;
    Ok(true)
}

/// A PNG of what the page webview shows.
#[cfg(any(webkitgtk, target_os = "macos", windows))]
pub async fn snapshot<R: Runtime>(webview: &Webview<R>) -> Result<Vec<u8>, WebError> {
    with_platform_view(webview, move |view, answer| {
        platform::snapshot(view, move |png| answer.send(png.map_err(WebError::System)))
    })
    .await
}

/// No screenshot on this system ([`SCREENSHOT`] is false).
#[cfg(not(any(webkitgtk, target_os = "macos", windows)))]
pub async fn snapshot<R: Runtime>(_webview: &Webview<R>) -> Result<Vec<u8>, WebError> {
    Err(WebError::Unsupported("screenshot".into()))
}

/// Calls `on_failure` on the main thread each time a load of the page webview fails (not when it is cancelled).
#[cfg(any(webkitgtk, target_os = "macos"))]
pub fn watch_load_failures<R: Runtime>(
    webview: &Webview<R>,
    on_failure: impl Fn(LoadFailure) + Send + 'static,
) -> Result<(), WebError> {
    let on_failure = move |failure: LoadFailure| {
        if !crate::web::is_cancelled_load(&failure.domain, failure.code) {
            on_failure(failure)
        }
    };
    webview
        .with_webview(move |view| platform::watch_load_failures(view, Box::new(on_failure)))
        .map_err(system)
}

/// Load failures are not heard on this system.
#[cfg(not(any(webkitgtk, target_os = "macos")))]
pub fn watch_load_failures<R: Runtime>(
    _webview: &Webview<R>,
    _on_failure: impl Fn(LoadFailure) + Send + 'static,
) -> Result<(), WebError> {
    Ok(())
}

/// Answers the challenge of the page's own proxy at `proxy` with its `credentials`, with no dialog, from WebKitGTK's
/// `authenticate` signal ([`crate::web::answers_proxy_challenge`]); cancels every other request (a site's `401`,
/// a retry). Connected before the page's first load.
#[cfg(webkitgtk)]
pub fn answer_proxy_challenges<R: Runtime>(
    webview: &Webview<R>,
    proxy: SocketAddr,
    credentials: Credentials,
) -> Result<(), WebError> {
    webview
        .with_webview(move |view| platform::answer_proxy_challenges(view, proxy, credentials))
        .map_err(system)
}

/// No tunneled pages on this system ([`crate::web::TUNNEL`] is false).
#[cfg(not(webkitgtk))]
pub fn answer_proxy_challenges<R: Runtime>(
    _webview: &Webview<R>,
    _proxy: SocketAddr,
    _credentials: Credentials,
) -> Result<(), WebError> {
    Ok(())
}

#[cfg(webkitgtk)]
mod platform {
    use std::ffi::CString;
    use std::net::SocketAddr;

    use koe_tunnel_proxy::Credentials;
    use webkit2gtk::glib::translate::ToGlibPtr;
    use webkit2gtk::{
        AuthenticationRequest, AuthenticationRequestExt, SnapshotOptions, SnapshotRegion, WebView,
        WebViewExt,
    };

    use tauri::webview::PlatformWebview;

    use super::{LoadFailure, OnFailure};

    pub fn answer_proxy_challenges(
        view: PlatformWebview,
        proxy: SocketAddr,
        credentials: Credentials,
    ) {
        view.inner().connect_authenticate(move |_, request| {
            let host = request.host().map(|h| h.to_string()).unwrap_or_default();
            let ours = crate::web::answers_proxy_challenge(
                request.is_for_proxy(),
                request.is_retry(),
                &host,
                request.port(),
                proxy,
            );
            if ours {
                authenticate(request, &credentials);
            } else {
                request.cancel();
            }
            // Handled: WebKitGTK shows no dialog.
            true
        });
    }

    /// `webkit_authentication_request_authenticate`, which the webkit2gtk crate does not wrap, with credentials kept
    /// for this request only.
    fn authenticate(request: &AuthenticationRequest, credentials: &Credentials) {
        let (Ok(username), Ok(password)) = (
            CString::new(credentials.username()),
            CString::new(credentials.password()),
        ) else {
            request.cancel();
            return;
        };
        // SAFETY: a request the signal hands over, alive during the call; the credential is copied by WebKit and
        // freed here.
        unsafe {
            let credential = webkit2gtk::ffi::webkit_credential_new(
                username.as_ptr(),
                password.as_ptr(),
                webkit2gtk::ffi::WEBKIT_CREDENTIAL_PERSISTENCE_NONE,
            );
            webkit2gtk::ffi::webkit_authentication_request_authenticate(
                request.to_glib_none().0,
                credential,
            );
            webkit2gtk::ffi::webkit_credential_free(credential);
        }
    }

    pub fn go(view: PlatformWebview, back: bool) -> bool {
        go_in(&view.inner(), back)
    }

    pub fn snapshot(view: PlatformWebview, done: impl FnOnce(Result<Vec<u8>, String>) + 'static) {
        snapshot_of(&view.inner(), done)
    }

    pub fn watch_load_failures(view: PlatformWebview, on_failure: OnFailure) {
        watch(&view.inner(), on_failure)
    }

    fn go_in(view: &WebView, back: bool) -> bool {
        let can = if back {
            view.can_go_back()
        } else {
            view.can_go_forward()
        };
        if can {
            if back {
                view.go_back()
            } else {
                view.go_forward()
            }
        }
        can
    }

    fn snapshot_of(view: &WebView, done: impl FnOnce(Result<Vec<u8>, String>) + 'static) {
        view.snapshot(
            SnapshotRegion::Visible,
            SnapshotOptions::NONE,
            None::<&webkit2gtk::gio::Cancellable>,
            move |surface| {
                done(
                    surface
                        .map_err(|e| e.message().to_owned())
                        .and_then(|surface| png_of(surface).map_err(|e| e.to_string())),
                )
            },
        );
    }

    fn png_of(surface: cairo::Surface) -> Result<Vec<u8>, Box<dyn std::error::Error>> {
        let image = cairo::ImageSurface::try_from(surface)
            .map_err(|_| "the snapshot is not an image surface")?;
        let mut png = Vec::new();
        image.write_to_png(&mut png)?;
        Ok(png)
    }

    fn watch(view: &WebView, on_failure: OnFailure) {
        view.connect_load_failed(move |_, _event, uri, error| {
            let raw: *const webkit2gtk::glib::ffi::GError = error.to_glib_none().0;
            on_failure(LoadFailure {
                url: uri.to_owned(),
                message: error.message().to_owned(),
                domain: error.domain().as_str().to_string(),
                // SAFETY: a GError the signal hands over, alive during the call.
                code: i64::from(unsafe { (*raw).code }),
            });
            // Not handled: WebKitGTK shows its own error page, which the Web tab covers with its own.
            false
        });
    }
}

#[cfg(target_os = "macos")]
mod platform {
    use std::cell::Cell;
    use std::ffi::{c_void, CStr, CString};

    use block2::RcBlock;
    use objc2::rc::Retained;
    use objc2::runtime::{AnyObject, NSObject, Sel};
    use objc2::{class, define_class, msg_send, sel, AllocAnyThread, DefinedClass};

    use tauri::webview::PlatformWebview;

    use super::{LoadFailure, OnFailure};

    pub fn go(view: PlatformWebview, back: bool) -> bool {
        // SAFETY: Tauri's WKWebView, on the main thread (with_webview).
        unsafe { go_in(view.inner(), back) }
    }

    pub fn snapshot(view: PlatformWebview, done: impl FnOnce(Result<Vec<u8>, String>) + 'static) {
        // SAFETY: as above.
        unsafe { snapshot_of(view.inner(), done) }
    }

    pub fn watch_load_failures(view: PlatformWebview, on_failure: OnFailure) {
        // SAFETY: as above.
        unsafe { watch(view.inner(), on_failure) }
    }

    /// `NSBitmapImageFileTypePNG`.
    const PNG_FILE_TYPE: usize = 4;

    /// Goes back or forward in the WKWebView `view`'s history; false when there is no page there.
    ///
    /// # Safety
    /// `view` is a live WKWebView, on the main thread.
    unsafe fn go_in(view: *mut c_void, back: bool) -> bool {
        let view = view.cast::<AnyObject>();
        let can: bool = if back {
            msg_send![view, canGoBack]
        } else {
            msg_send![view, canGoForward]
        };
        if can {
            let _: *mut AnyObject = if back {
                msg_send![view, goBack]
            } else {
                msg_send![view, goForward]
            };
        }
        can
    }

    /// Takes a snapshot of what the WKWebView `view` shows, and hands its PNG to `done`.
    ///
    /// # Safety
    /// `view` is a live WKWebView, on the main thread.
    unsafe fn snapshot_of(view: *mut c_void, done: impl FnOnce(Result<Vec<u8>, String>) + 'static) {
        let done = Cell::new(Some(done));
        let handler = RcBlock::new(move |image: *mut AnyObject, error: *mut AnyObject| {
            if let Some(done) = done.take() {
                done(objc2::rc::autoreleasepool(|_| unsafe {
                    png_of(image, error)
                }))
            }
        });
        let configuration: *mut AnyObject = std::ptr::null_mut();
        let _: () = msg_send![
            view.cast::<AnyObject>(),
            takeSnapshotWithConfiguration: configuration,
            completionHandler: &*handler
        ];
    }

    unsafe fn png_of(image: *mut AnyObject, error: *mut AnyObject) -> Result<Vec<u8>, String> {
        if image.is_null() {
            return Err(error_text(error));
        }
        let tiff: *mut AnyObject = msg_send![image, TIFFRepresentation];
        if tiff.is_null() {
            return Err("the snapshot has no bitmap".into());
        }
        let rep: *mut AnyObject = msg_send![class!(NSBitmapImageRep), imageRepWithData: tiff];
        if rep.is_null() {
            return Err("the snapshot has no bitmap".into());
        }
        let properties: *mut AnyObject = msg_send![class!(NSDictionary), dictionary];
        let png: *mut AnyObject =
            msg_send![rep, representationUsingType: PNG_FILE_TYPE, properties: properties];
        if png.is_null() {
            return Err("the snapshot could not be encoded as PNG".into());
        }
        let length: usize = msg_send![png, length];
        let bytes: *const c_void = msg_send![png, bytes];
        if bytes.is_null() || length == 0 {
            return Err("the snapshot is empty".into());
        }
        Ok(std::slice::from_raw_parts(bytes.cast::<u8>(), length).to_vec())
    }

    unsafe fn string_of(text: *mut AnyObject) -> String {
        if text.is_null() {
            return String::new();
        }
        let utf8: *const std::ffi::c_char = msg_send![text, UTF8String];
        if utf8.is_null() {
            String::new()
        } else {
            CStr::from_ptr(utf8).to_string_lossy().into_owned()
        }
    }

    unsafe fn error_text(error: *mut AnyObject) -> String {
        if error.is_null() {
            return "the snapshot failed".into();
        }
        string_of(msg_send![error, localizedDescription])
    }

    /// The value of `key` in the error's `userInfo`, or null.
    unsafe fn user_info_value(error: *mut AnyObject, key: &str) -> *mut AnyObject {
        let user_info: *mut AnyObject = msg_send![error, userInfo];
        if user_info.is_null() {
            return std::ptr::null_mut();
        }
        let key = CString::new(key).unwrap();
        let key: *mut AnyObject = msg_send![class!(NSString), stringWithUTF8String: key.as_ptr()];
        msg_send![user_info, objectForKey: key]
    }

    /// The failure of a load. The address is the error's failing one (`NSErrorFailingURLKey`, an `NSURL`, or its
    /// string form); only a committed navigation (not `provisional`) falls back to the view's address, which during a
    /// provisional one is still the previous page's.
    unsafe fn failure_of(
        view: *mut AnyObject,
        error: *mut AnyObject,
        provisional: bool,
    ) -> LoadFailure {
        let code: isize = msg_send![error, code];
        let failing_url = user_info_value(error, "NSErrorFailingURLKey");
        let mut url = if failing_url.is_null() {
            String::new()
        } else {
            string_of(msg_send![failing_url, absoluteString])
        };
        if url.is_empty() {
            url = string_of(user_info_value(error, "NSErrorFailingURLStringKey"));
        }
        if url.is_empty() && !provisional {
            let current: *mut AnyObject = msg_send![view, URL];
            if !current.is_null() {
                url = string_of(msg_send![current, absoluteString]);
            }
        }
        LoadFailure {
            url,
            message: string_of(msg_send![error, localizedDescription]),
            domain: string_of(msg_send![error, domain]),
            code: code as i64,
        }
    }

    struct ProxyIvars {
        /// wry's navigation delegate, which gets every other message.
        original: Retained<AnyObject>,
        on_failure: OnFailure,
    }

    define_class!(
        /// In front of wry's navigation delegate: it hears the two failures wry does not implement, and hands every
        /// other message to wry's.
        #[unsafe(super(NSObject))]
        #[name = "KoeWebNavigationProxy"]
        #[ivars = ProxyIvars]
        struct NavigationProxy;

        impl NavigationProxy {
            #[unsafe(method(respondsToSelector:))]
            fn responds_to_selector(&self, selector: Sel) -> bool {
                let own: bool = unsafe { msg_send![super(self), respondsToSelector: selector] };
                own || unsafe { msg_send![&*self.ivars().original, respondsToSelector: selector] }
            }

            #[unsafe(method(forwardingTargetForSelector:))]
            fn forwarding_target(&self, _selector: Sel) -> *mut AnyObject {
                Retained::as_ptr(&self.ivars().original).cast_mut()
            }

            #[unsafe(method(webView:didFailProvisionalNavigation:withError:))]
            fn did_fail_provisional(
                &self,
                view: *mut AnyObject,
                _navigation: *mut AnyObject,
                error: *mut AnyObject,
            ) {
                (self.ivars().on_failure)(unsafe { failure_of(view, error, true) });
            }

            #[unsafe(method(webView:didFailNavigation:withError:))]
            fn did_fail(&self, view: *mut AnyObject, _navigation: *mut AnyObject, error: *mut AnyObject) {
                (self.ivars().on_failure)(unsafe { failure_of(view, error, false) });
            }
        }
    );

    impl NavigationProxy {
        fn new(original: Retained<AnyObject>, on_failure: OnFailure) -> Retained<Self> {
            let this = Self::alloc().set_ivars(ProxyIvars {
                original,
                on_failure,
            });
            unsafe { msg_send![super(this), init] }
        }
    }

    /// The key of the proxy, held by the view for as long as the view lives.
    static PROXY_KEY: u8 = 0;

    /// Puts the proxy in front of the WKWebView `view`'s navigation delegate. Nothing changes when the delegate
    /// already hears the failures itself (a wry that implements them).
    ///
    /// # Safety
    /// `view` is a live WKWebView, on the main thread.
    unsafe fn watch(view: *mut c_void, on_failure: OnFailure) {
        let view = view.cast::<AnyObject>();
        let original: *mut AnyObject = msg_send![view, navigationDelegate];
        let Some(original) = Retained::retain(original) else {
            return;
        };
        let hears: bool = msg_send![&*original, respondsToSelector: sel!(webView:didFailProvisionalNavigation:withError:)];
        if hears {
            return;
        }
        let proxy = NavigationProxy::new(original, on_failure);
        let _: () = msg_send![view, setNavigationDelegate: &*proxy];
        // The delegate property is weak: the view keeps the proxy (and so wry's delegate stays reachable too).
        objc2::ffi::objc_setAssociatedObject(
            view,
            std::ptr::addr_of!(PROXY_KEY).cast(),
            Retained::as_ptr(&proxy).cast_mut().cast(),
            objc2::ffi::OBJC_ASSOCIATION_RETAIN_NONATOMIC,
        );
    }
}

#[cfg(windows)]
mod platform {
    use std::cell::RefCell;
    use std::rc::Rc;

    use tauri::webview::PlatformWebview;
    use webview2_com::CapturePreviewCompletedHandler;
    use webview2_com::Microsoft::Web::WebView2::Win32::COREWEBVIEW2_CAPTURE_PREVIEW_IMAGE_FORMAT_PNG;
    use windows::Win32::System::Com::{IStream, STREAM_SEEK_SET};
    use windows::Win32::UI::Shell::SHCreateMemStream;

    /// A PNG of the webview's visible region, written by WebView2 into a memory stream; `done` once, on the main
    /// thread (WebView2 calls back on the thread that asked).
    pub fn snapshot(view: PlatformWebview, done: impl FnOnce(Result<Vec<u8>, String>) + 'static) {
        // Taken by whichever ends first: the capture's handler, or a failure to start it.
        let done = Rc::new(RefCell::new(Some(done)));
        let on_capture = Rc::clone(&done);
        // SAFETY: the controller and its webview are wry's, alive on this (the main) thread; the handler holds the
        // stream until the capture ends.
        let started = unsafe {
            (|| -> windows::core::Result<()> {
                let webview = view.controller().CoreWebView2()?;
                let stream =
                    SHCreateMemStream(None).ok_or_else(windows::core::Error::from_thread)?;
                let written = stream.clone();
                let handler = CapturePreviewCompletedHandler::create(Box::new(move |result| {
                    finish(&on_capture, result.and_then(|()| read_all(&written)));
                    Ok(())
                }));
                webview.CapturePreview(
                    COREWEBVIEW2_CAPTURE_PREVIEW_IMAGE_FORMAT_PNG,
                    &stream,
                    &handler,
                )
            })()
        };
        if let Err(e) = started {
            finish(&done, Err(e));
        }
    }

    /// Gives `png` to `done`, unless it was already given.
    fn finish<F: FnOnce(Result<Vec<u8>, String>)>(
        done: &RefCell<Option<F>>,
        png: windows::core::Result<Vec<u8>>,
    ) {
        if let Some(done) = done.borrow_mut().take() {
            done(png.map_err(|e| format!("WebView2 could not capture the page: {e}")));
        }
    }

    /// Everything written to `stream`, from its start.
    fn read_all(stream: &IStream) -> windows::core::Result<Vec<u8>> {
        // SAFETY: a memory stream of this thread; each read writes at most `chunk.len()` bytes into `chunk`.
        unsafe {
            stream.Seek(0, STREAM_SEEK_SET, None)?;
            let mut png = Vec::new();
            let mut chunk = vec![0u8; 64 * 1024];
            loop {
                let mut read = 0u32;
                stream
                    .Read(
                        chunk.as_mut_ptr().cast(),
                        chunk.len() as u32,
                        Some(&mut read),
                    )
                    .ok()?;
                if read == 0 {
                    return Ok(png);
                }
                png.extend_from_slice(&chunk[..read as usize]);
            }
        }
    }
}
