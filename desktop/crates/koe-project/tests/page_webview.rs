//! A real page webview, a child of a real window: the console script runs
//! before the document's own scripts, the native screenshot is a PNG of what the page shows, the history goes back
//! through the system's webview, a load that fails is heard with its error domain and code, and a page's message
//! nested past the JSON parser's depth limit is refused, not a stack overflow of the app.
//!
//! It needs a display (a window opens for a few seconds), so it only runs with `KOE_WEBVIEW_TEST=1`:
//!
//! ```sh
//! KOE_WEBVIEW_TEST=1 cargo test -p koe-project --features tauri --test page_webview
//! ```
//!
//! On Linux without a desktop, under `xvfb-run`; on Windows in the user's desktop
//! session (the screenshot only: WebView2's history and load failures are not reached yet). Without the variable it
//! says it was skipped and passes.

use std::io::{BufRead, BufReader, Write};
use std::net::{TcpListener, TcpStream};
use std::sync::mpsc::{channel, Receiver};
use std::time::{Duration, Instant};

use koe_project::native::{self, LoadFailure};
use koe_project::web::CONSOLE_SCRIPT;
use tauri::webview::{PageLoadEvent, WebviewBuilder};
use tauri::{LogicalPosition, LogicalSize, WebviewUrl};

/// The page: red all over, and a title that says whether the console script was there before its own script.
const PAGE: &str = "<!doctype html><html><head><script>\
document.title = window.__koeConsoleInstalled ? 'console-first' : 'console-late';\
console.log('written before the app is reachable');\
</script></head><body style=\"margin:0;background:#ff0000;height:100vh\"></body></html>";

/// A page that sends the app the message of RUSTSEC-2026-0650: Tauri parses what any page sends before it checks its
/// permissions, and with serde_json's `raw_value` (Tauri turns it on) each of these layers started the parser's depth
/// limit again. The page's title says the answer came.
const NESTED_PAGE: &str = r#"<!doctype html><html><body><script>
let nested = "1";
for (let layer = 0; layer < 400; layer++) {
  const text = ("[".repeat(120) + nested + "]".repeat(120)).replaceAll("\\", "\\u005c").replaceAll('"', "\\u0022");
  nested = '{"$serde_json::private::RawValue":"' + text + '"}';
}
window.__TAURI_INTERNALS__.invoke("nested", JSON.parse(nested)).then(
  () => { document.title = "nested-accepted"; },
  (error) => { document.title = "nested-refused: " + error; },
);
</script></body></html>"#;

/// The path [serve] answers with [NESTED_PAGE].
const NESTED_PATH: &str = "nested";

const WIDTH: f64 = 400.0;
const HEIGHT: f64 = 300.0;
const WAIT: Duration = Duration::from_secs(30);

#[derive(Debug)]
enum Heard {
    Loaded(String),
    Title(String),
    Failed(LoadFailure),
}

fn main() {
    if std::env::var_os("KOE_WEBVIEW_TEST").is_none() {
        println!("page_webview: skipped (KOE_WEBVIEW_TEST=1 runs it, with a display)");
        return;
    }
    let base = serve();
    let (result_tx, result_rx) = channel::<Result<(), String>>();
    let app = tauri::Builder::default()
        .setup(move |app| {
            let window = tauri::window::WindowBuilder::new(app, "main")
                .inner_size(WIDTH, HEIGHT)
                .build()?;
            let handle = app.handle().clone();
            std::thread::spawn(move || {
                let result = run(&window, &base);
                let code = i32::from(result.is_err());
                let _ = result_tx.send(result);
                handle.exit(code);
            });
            Ok(())
        })
        .build(tauri::test::mock_context(tauri::test::noop_assets()))
        .expect("the app");
    let watchdog = app.handle().clone();
    std::thread::spawn(move || {
        std::thread::sleep(WAIT * 4);
        watchdog.exit(2);
    });
    app.run_return(|_, _| {});
    match result_rx.try_recv() {
        Ok(Ok(())) => println!("page_webview: ok"),
        Ok(Err(e)) => panic!("page_webview: {e}"),
        Err(_) => panic!("page_webview: timed out"),
    }
}

fn run(window: &tauri::Window, base: &str) -> Result<(), String> {
    println!("page_webview: page at {base}");
    let (tx, rx) = channel::<Heard>();
    let mut events = Events {
        rx,
        backlog: Vec::new(),
    };
    let (loads, titles) = (tx.clone(), tx.clone());
    let builder = WebviewBuilder::new(
        "koe-web-test",
        WebviewUrl::External(base.parse().map_err(|e| format!("{e}"))?),
    )
    .initialization_script(CONSOLE_SCRIPT)
    .on_page_load(move |_, payload| {
        if payload.event() == PageLoadEvent::Finished {
            let _ = loads.send(Heard::Loaded(payload.url().to_string()));
        }
    })
    .on_document_title_changed(move |_, title| {
        let _ = titles.send(Heard::Title(title));
    });
    let webview = window
        .add_child(
            builder,
            LogicalPosition::new(0.0, 0.0),
            LogicalSize::new(WIDTH, HEIGHT),
        )
        .map_err(|e| format!("add_child: {e}"))?;
    let failures = tx.clone();
    native::watch_load_failures(&webview, move |failure| {
        let _ = failures.send(Heard::Failed(failure));
    })
    .map_err(|e| format!("watch_load_failures: {e}"))?;

    // The console script ran before the page's own script.
    let title = events.wait("the page's title", |h| match h {
        Heard::Title(t) if t.starts_with("console-") => Some(t.clone()),
        _ => None,
    })?;
    if title != "console-first" {
        return Err(format!(
            "the console script ran after the page's script ({title})"
        ));
    }
    events.wait("the first page loaded", |h| loaded(h, base))?;
    // Let the page paint before capturing it.
    std::thread::sleep(Duration::from_millis(500));

    // The screenshot: a PNG of the red page.
    if native::SCREENSHOT {
        let png = tauri::async_runtime::block_on(native::snapshot(&webview))
            .map_err(|e| format!("snapshot: {e}"))?;
        let (width, height, center) = decode(&png)?;
        println!("page_webview: snapshot {width}×{height}, center {center:?}");
        if width < 100 || height < 100 {
            return Err(format!("the snapshot is {width}×{height}"));
        }
        let [r, g, b] = center;
        if !(r > 180 && g < 100 && b < 100) {
            return Err(format!(
                "the snapshot's center is not the page's red: {center:?}"
            ));
        }
    }

    // A message nested past the parser's limit is refused, and the app is still there to say so: any answer comes
    // after the message was parsed.
    let nested = format!("{base}{NESTED_PATH}");
    webview
        .navigate(nested.parse().map_err(|e| format!("{e}"))?)
        .map_err(|e| format!("navigate: {e}"))?;
    let answer = events.wait("the answer to the nested message", |h| match h {
        Heard::Title(t) if t.starts_with("nested-") => Some(t.clone()),
        _ => None,
    })?;
    println!("page_webview: {answer}");
    if !answer.starts_with("nested-refused") {
        return Err(format!("the nested message was not refused: {answer}"));
    }
    events.forget();
    webview
        .navigate(base.parse().map_err(|e| format!("{e}"))?)
        .map_err(|e| format!("navigate: {e}"))?;
    events.wait("the first page loaded again", |h| loaded(h, base))?;

    // The history and the load failures through the system's webview: WebKitGTK and WKWebView. WebView2 goes back
    // through the page's `history` and does not tell failures yet.
    if !cfg!(any(webkitgtk, target_os = "macos")) {
        let _ = webview.close();
        return Ok(());
    }

    // Back through the system's webview.
    events.forget();
    let second = format!("{base}two");
    webview
        .navigate(second.parse().map_err(|e| format!("{e}"))?)
        .map_err(|e| format!("navigate: {e}"))?;
    events.wait("the second page loaded", |h| loaded(h, &second))?;
    let went = tauri::async_runtime::block_on(native::go(&webview, true))
        .map_err(|e| format!("go back: {e}"))?;
    if !went {
        return Err("there was no page to go back to".into());
    }
    events.wait("back on the first page", |h| loaded(h, base))?;

    // A load that fails is heard (a port with nothing behind it).
    let refused = {
        let listener = TcpListener::bind("127.0.0.1:0").map_err(|e| e.to_string())?;
        format!(
            "http://127.0.0.1:{}/",
            listener.local_addr().unwrap().port()
        )
    };
    events.forget();
    webview
        .navigate(refused.parse().map_err(|e| format!("{e}"))?)
        .map_err(|e| format!("navigate: {e}"))?;
    let failure = events.wait("the failed load", |h| match h {
        Heard::Failed(f) => Some(f.clone()),
        _ => None,
    })?;
    println!("page_webview: load failure {failure:?}");
    if failure.domain.is_empty() || failure.message.is_empty() {
        return Err(format!("the failure says nothing: {failure:?}"));
    }
    if !failure.url.is_empty() && !failure.url.starts_with(&refused) {
        return Err(format!(
            "the failure is of another address than {refused:?}: {failure:?}"
        ));
    }
    let _ = webview.close();
    Ok(())
}

fn loaded(heard: &Heard, url: &str) -> Option<()> {
    match heard {
        Heard::Loaded(u) if u == url => Some(()),
        _ => None,
    }
}

/// What the webview told, kept until a step takes it: a page may tell its title before or after it ends loading.
struct Events {
    rx: Receiver<Heard>,
    backlog: Vec<Heard>,
}

impl Events {
    /// The first thing heard (kept or new) that `take` takes; the rest stays for later steps.
    fn wait<T>(
        &mut self,
        what: &str,
        mut take: impl FnMut(&Heard) -> Option<T>,
    ) -> Result<T, String> {
        if let Some((index, value)) = self
            .backlog
            .iter()
            .enumerate()
            .find_map(|(i, h)| take(h).map(|v| (i, v)))
        {
            self.backlog.remove(index);
            return Ok(value);
        }
        let until = Instant::now() + WAIT;
        loop {
            let left = until.saturating_duration_since(Instant::now());
            match self.rx.recv_timeout(left) {
                Ok(heard) => match take(&heard) {
                    Some(value) => return Ok(value),
                    None => self.backlog.push(heard),
                },
                Err(_) => {
                    return Err(format!(
                        "{what}: not heard in {WAIT:?} (heard {:?})",
                        self.backlog
                    ))
                }
            }
        }
    }

    /// Forgets what was heard: the next step only takes what happens after it.
    fn forget(&mut self) {
        self.backlog.clear();
        while self.rx.try_recv().is_ok() {}
    }
}

/// The PNG's size and the RGB of its center pixel.
fn decode(png: &[u8]) -> Result<(u32, u32, [u8; 3]), String> {
    let mut decoder = png::Decoder::new(std::io::Cursor::new(png));
    decoder.set_transformations(png::Transformations::EXPAND | png::Transformations::STRIP_16);
    let mut reader = decoder.read_info().map_err(|e| format!("not a PNG: {e}"))?;
    let size = reader.output_buffer_size().ok_or("a PNG too big")?;
    let mut buffer = vec![0; size];
    let frame = reader
        .next_frame(&mut buffer)
        .map_err(|e| format!("not a PNG: {e}"))?;
    let channels = frame.color_type.samples();
    if channels < 3 {
        return Err(format!("a PNG without colour: {:?}", frame.color_type));
    }
    let (x, y) = (frame.width as usize / 2, frame.height as usize / 2);
    let at = y * frame.line_size + x * channels;
    Ok((
        frame.width,
        frame.height,
        [buffer[at], buffer[at + 1], buffer[at + 2]],
    ))
}

/// A server of [PAGE] on a free port of 127.0.0.1, for any path but [NESTED_PATH]'s: its base address.
fn serve() -> String {
    let listener = TcpListener::bind("127.0.0.1:0").expect("a port");
    let base = format!(
        "http://127.0.0.1:{}/",
        listener.local_addr().unwrap().port()
    );
    std::thread::spawn(move || {
        for stream in listener.incoming().flatten() {
            std::thread::spawn(move || answer(stream));
        }
    });
    base
}

fn answer(stream: TcpStream) {
    let mut reader = BufReader::new(&stream);
    let mut line = String::new();
    let _ = reader.read_line(&mut line);
    let page = if line.starts_with(&format!("GET /{NESTED_PATH} ")) {
        NESTED_PAGE
    } else {
        PAGE
    };
    line.clear();
    while reader.read_line(&mut line).is_ok_and(|n| n > 0) {
        if line == "\r\n" {
            break;
        }
        line.clear();
    }
    let mut out = &stream;
    let _ = write!(
        out,
        "HTTP/1.1 200 OK\r\nContent-Type: text/html; charset=utf-8\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{page}",
        page.len()
    );
}
