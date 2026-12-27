//! The Tauri app: it only composes. Each feature's crate is a Tauri plugin and adds one `.plugin(…)` line here
//! (and one permission line in capabilities/default.json); nothing else of the app is edited by a feature.

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        // The platform (koe-platform). The single instance goes first: a second run only brings this window to
        // the front. Then the window's size and position, the system's dialogs, the platform's own commands, and
        // GTK's frame around the window on Linux.
        .plugin(koe_platform::single_instance())
        .plugin(koe_platform::window_state())
        .plugin(koe_platform::dialog())
        .plugin(koe_platform::init())
        .plugin(koe_platform::frame())
        // Features' plugins, one line each.
        .plugin(koe_connections::init_with(koe_engines::identity_store))
        // The own engine, started by the distribution's launcher: a systemd user unit on Linux when there is one.
        .plugin(koe_engine_supervisor::init_with(
            koe_distribution::engine_launcher(),
        ))
        .plugin(koe_organization::init())
        .plugin(koe_project::init())
        .plugin(koe_voice::init())
        .plugin(koe_engines::init())
        .plugin(koe_distribution::init())
        .plugin(koe_account::init())
        .run(tauri::generate_context!())
        .expect("error while running the KoeCode desktop app");
}

#[cfg(test)]
mod tests {
    use std::sync::{mpsc, Arc, Mutex};

    use koe_platform::{
        Clicked, NotificationBackend, NotificationError, Notifier, Shown, SystemNotification,
    };
    use serde_json::{json, Value};
    use tauri::ipc::{CallbackFn, InvokeBody, InvokeResponse};
    use tauri::test::{get_ipc_response, mock_builder, MockRuntime, INVOKE_KEY};
    use tauri::webview::InvokeRequest;
    use tauri::{Builder, WebviewWindow, WebviewWindowBuilder};

    #[test]
    fn native_file_drop_reaches_the_webview_and_can_be_claimed_over_ipc() {
        use tauri::{Listener, Manager};
        let window = window_over(LaterSystem::new(false));
        let (send, receive) = mpsc::channel();
        window
            .get_webview("main")
            .unwrap()
            .listen("koe-platform:drop", move |event| {
                let payload: (u64, f64, f64) = serde_json::from_str(event.payload()).unwrap();
                send.send(payload).unwrap();
            });
        let image = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("icons/icon.png");
        let event = tauri::DragDropEvent::Drop {
            paths: vec![image.clone(), image.with_extension("pdf")],
            position: tauri::PhysicalPosition::new(240., 360.),
        };
        koe_platform::handle_file_drop(window.app_handle(), "other", &event);
        assert!(receive.try_recv().is_err());
        koe_platform::handle_file_drop(window.app_handle(), "main", &event);
        let (id, x, y) = receive
            .recv_timeout(std::time::Duration::from_secs(2))
            .unwrap();
        assert_eq!((x, y), (240., 360.));
        let claim = || {
            request(
                "plugin:koe-platform|clipboard_images",
                json!({"dropId": id}),
            )
        };
        let response = get_ipc_response(&window, claim()).unwrap();
        let data = response.deserialize::<Vec<u8>>().unwrap();
        assert_eq!(&data[4..], std::fs::read(image).unwrap());
        assert!(get_ipc_response(&window, claim()).is_err());
    }

    /// The app with its own configuration and capabilities (`capabilities/default.json`) on the mock runtime, and its
    /// window, `main` (the mock runtime does not open the configured windows by itself).
    #[test]
    fn native_file_drop_is_enabled_in_the_merged_window_config() {
        let context: tauri::Context<MockRuntime> = tauri::generate_context!(test = true);
        let main = context
            .config()
            .app
            .windows
            .iter()
            .find(|w| w.label == "main")
            .unwrap();
        assert!(main.drag_drop_enabled);
    }

    fn window() -> WebviewWindow<MockRuntime> {
        window_of(mock_builder())
    }

    fn window_of(builder: Builder<MockRuntime>) -> WebviewWindow<MockRuntime> {
        let app = builder
            .build(tauri::generate_context!(test = true))
            .expect("the app builds on the mock runtime");
        WebviewWindowBuilder::new(&app, "main", Default::default())
            .build()
            .expect("the window the capability is for")
    }

    /// The window's page calling `command` with `args`.
    fn request(command: &str, args: Value) -> InvokeRequest {
        let page = if cfg!(windows) {
            "http://tauri.localhost"
        } else {
            "tauri://localhost"
        };
        InvokeRequest {
            cmd: command.into(),
            callback: CallbackFn(0),
            error: CallbackFn(1),
            url: page.parse().unwrap(),
            body: InvokeBody::Json(args),
            headers: Default::default(),
            invoke_key: INVOKE_KEY.to_owned(),
        }
    }

    /// What the window's page gets for `command` with `args`: its answer, or the error (a command the capability
    /// does not allow says «… not allowed»).
    fn invoke(
        window: &WebviewWindow<MockRuntime>,
        command: &str,
        args: Value,
    ) -> Result<Value, Value> {
        get_ipc_response(window, request(command, args))
            .map(|answer| answer.deserialize::<Value>().unwrap())
    }

    /// A notification system that answers out of the way, as the freedesktop notifications do: it notes what the
    /// window asked of it, in order, and refuses each notification or never answers.
    struct LaterSystem {
        refuses: bool,
        asked: Mutex<Vec<String>>,
        /// The answers never given, kept so they stay pending.
        pending: Mutex<Vec<tokio::sync::oneshot::Sender<Result<(), NotificationError>>>>,
    }

    impl LaterSystem {
        fn new(refuses: bool) -> Arc<Self> {
            Arc::new(Self {
                refuses,
                asked: Mutex::default(),
                pending: Mutex::default(),
            })
        }
    }

    impl NotificationBackend for LaterSystem {
        fn show(
            &self,
            notification: &SystemNotification,
            _clicked: Clicked,
        ) -> Result<Shown, NotificationError> {
            self.asked
                .lock()
                .unwrap()
                .push(format!("show {}", notification.id));
            let (answer, result) = tokio::sync::oneshot::channel();
            if self.refuses {
                let _ = answer.send(Err(NotificationError::System("refused".into())));
            } else {
                self.pending.lock().unwrap().push(answer);
            }
            Ok(Shown::Later(result))
        }

        fn withdraw(&self, id: &str) {
            self.asked.lock().unwrap().push(format!("withdraw {id}"));
        }
    }

    /// The app's window with `koe-platform` over `system` (managed before the plugin, whose own one then does not
    /// replace it).
    fn window_over(system: Arc<LaterSystem>) -> WebviewWindow<MockRuntime> {
        window_of(
            mock_builder()
                .manage(Notifier::new(system, |_, _| {}))
                .plugin(koe_platform::init()),
        )
    }

    /// The tray icon (`@koe/platform`'s `TauriTray`) carries the app's icon, which `core:default` does not let the
    /// page ask for: without its own permission the icon was never made, while closing the window still hid it.
    #[test]
    fn the_window_may_ask_for_the_apps_icon_and_the_tray_icon() {
        let window = window();
        let icon = invoke(&window, "plugin:app|default_window_icon", json!({}));
        assert!(icon.is_ok(), "{icon:?}");
        assert_eq!(
            invoke(&window, "plugin:tray|get_by_id", json!({ "id": "koecode" })),
            Ok(Value::Null)
        );
    }

    /// The test notification of the settings says «sent, or why not»: what the system refused reaches the
    /// page, also where it tells later.
    #[test]
    fn a_notification_the_system_refuses_later_reaches_the_page_as_an_error() {
        let window = window_over(LaterSystem::new(true));
        let answer = invoke(
            &window,
            "plugin:koe-platform|notify",
            json!({ "id": "test", "title": "KoeCode", "body": "Así te avisa KoeCode." }),
        );
        assert_eq!(
            answer,
            Err(json!({
                "kind": "system",
                "message": "the system could not show the notification: refused"
            }))
        );
    }

    /// A notification system that never answers leaves `notify` pending, and nothing else: the window's next call is
    /// answered, and the notification was handed over before it, in the order the page called.
    #[test]
    fn a_notification_system_that_never_answers_holds_up_neither_the_window_nor_a_later_withdraw() {
        let system = LaterSystem::new(false);
        let window = window_over(Arc::clone(&system));
        let (answered, answer) = mpsc::channel::<()>();
        window.as_ref().clone().on_message(
            request(
                "plugin:koe-platform|notify",
                json!({ "id": "n1", "title": "KoeCode", "body": "…" }),
            ),
            Box::new(move |_, _, _: InvokeResponse, _, _| {
                let _ = answered.send(());
            }),
        );
        // Handed to the system while the window's call was taken, as a command that does not wait: so a call that
        // comes after cannot overtake it.
        assert_eq!(*system.asked.lock().unwrap(), ["show n1"]);
        assert_eq!(
            invoke(
                &window,
                "plugin:koe-platform|withdraw",
                json!({ "id": "n1" })
            ),
            Ok(Value::Null)
        );
        assert_eq!(*system.asked.lock().unwrap(), ["show n1", "withdraw n1"]);
        assert!(answer.try_recv().is_err(), "notify was answered");
    }
}
