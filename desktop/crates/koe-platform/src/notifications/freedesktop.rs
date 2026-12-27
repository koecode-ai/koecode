//! Linux (and the BSDs): the freedesktop notifications, `org.freedesktop.Notifications` on the session bus, through
//! `zbus` (pure Rust), over one connection that lives as long as the app's notifier.
//!
//! One connection, not one per notification. GNOME Shell (46) keeps an app's notifications in one source, which
//! watches the bus name of the connection that sent its first notification and is destroyed, with every
//! notification in it, as soon as that name leaves the bus (`NotificationClosed`, reason 2, some 60 ms later). A
//! notification sent over a connection that closes after `Notify` neither stays on screen nor in the list, and one
//! closed together with its own connection would take the others with it. So `Notify`, `CloseNotification` and
//! `GetCapabilities` all go over the same connection, and the clicks (`ActionInvoked`) and the ends
//! (`NotificationClosed`) are heard on it.
//!
//! That connection can still end under the app (the user's bus restarts, or drops it): zbus then marks it closed,
//! the listening thread ends, and the next notification opens another ([`Server`]), as when there was no bus yet.
//!
//! Every call to the notification server goes from a thread of the notifier's own, `koe-platform-notifier`
//! ([`Notifications`]): the window's thread (where the `notify` command hands the notification over) and the app's
//! exit only hand it the work and go on, so a server that never answers holds up that thread alone, never the window
//! nor the exit. How a notification went comes back through a one-shot channel, which the `notify` command awaits:
//! the server's refusal, or no bus, reaches the window; a server that never answers leaves it pending.
//!
//! Also built in the tests on macOS, with a fake notification server at the other end of a pair of sockets.
#![cfg_attr(target_os = "macos", allow(dead_code))]

use std::collections::HashMap;
use std::sync::{mpsc, Arc, Mutex};

use zbus::blocking::{Connection, MessageIterator};
use zbus::message::Type;
use zbus::zvariant::Value;
use zbus::MatchRule;

use super::{
    Clicked, NotificationError, NotificationSound, ShowResult, SystemNotification, DEFAULT_ACTION,
};

/// The notification server's well-known name, its object and its interface (the freedesktop notifications spec).
pub const DESTINATION: &str = "org.freedesktop.Notifications";
pub const PATH: &str = "/org/freedesktop/Notifications";
pub const INTERFACE: &str = "org.freedesktop.Notifications";

/// The app's name the notifications carry.
const APP_NAME: &str = "KoeCode";

/// `Notify`'s `expire_timeout`: the server's own.
const SERVERS_TIMEOUT: i32 = -1;

/// A notification on the server: the app's id of it, and what runs when it is clicked or a button pressed.
struct Shown {
    id: String,
    clicked: Clicked,
}

/// The notifications shown, by the server's id.
type ShownByServerId = Arc<Mutex<HashMap<u32, Shown>>>;

/// The notifications of the app over one connection to the notification server.
pub struct Freedesktop {
    connection: Connection,
    shown: ShownByServerId,
}

fn system(error: impl std::fmt::Display) -> NotificationError {
    NotificationError::System(error.to_string())
}

/// How [`Server`] opens a connection: the session bus's in the app, a fake server's in the tests.
type Open = Box<dyn Fn() -> Result<Freedesktop, NotificationError> + Send + Sync>;

/// The app's connection to the notification server: opened by the first notification and kept while it is open; once
/// it has closed, the next notification opens another. Nothing is opened to withdraw: without a connection nothing
/// was shown.
pub struct Server {
    open: Open,
    current: Mutex<Option<Arc<Freedesktop>>>,
}

impl Default for Server {
    /// Over the session bus.
    fn default() -> Self {
        Self::new(Freedesktop::session)
    }
}

impl Server {
    pub fn new(
        open: impl Fn() -> Result<Freedesktop, NotificationError> + Send + Sync + 'static,
    ) -> Self {
        Self {
            open: Box::new(open),
            current: Mutex::new(None),
        }
    }

    /// The connection, opened now if there is none or the last one closed. When it cannot be opened (no session
    /// bus) it fails, and the next call tries again.
    pub fn get(&self) -> Result<Arc<Freedesktop>, NotificationError> {
        let mut current = self.current.lock().unwrap();
        if let Some(open) = current.as_ref().filter(|connection| connection.is_open()) {
            return Ok(Arc::clone(open));
        }
        let opened = Arc::new((self.open)()?);
        *current = Some(Arc::clone(&opened));
        Ok(opened)
    }

    /// The last connection opened, if any, open or not: what it showed is withdrawn through it.
    pub fn opened(&self) -> Option<Arc<Freedesktop>> {
        self.current.lock().unwrap().clone()
    }
}

/// What the notifier's thread is handed, in order.
enum Work {
    /// With where to tell how it went.
    Show(
        SystemNotification,
        Clicked,
        tokio::sync::oneshot::Sender<Result<(), NotificationError>>,
    ),
    Withdraw(String),
    WithdrawAll,
}

/// The app's notifications, with every call to the server on the notifier's own thread: showing and withdrawing only
/// hand it the work, in order, and return. What the server answers (or never does) is that thread's alone.
pub struct Notifications {
    work: mpsc::Sender<Work>,
}

impl Default for Notifications {
    /// Over the session bus.
    fn default() -> Self {
        Self::new(Server::default())
    }
}

impl Notifications {
    /// Starts the notifier's thread over `server`; it ends with the app (or when this is dropped).
    pub fn new(server: Server) -> Self {
        let (work, to_do) = mpsc::channel();
        std::thread::Builder::new()
            .name("koe-platform-notifier".into())
            .spawn(move || serve(&server, to_do))
            .expect("the system starts the notifier's thread");
        Self { work }
    }

    /// Shows `notification` on the notifier's thread, with its buttons only where the server has the `actions`
    /// capability (asked there each time: the server may change under the app). Returns at once; how it went (shown,
    /// refused by the server, no session bus) comes through what it returns when the thread knows it.
    pub fn show(&self, notification: SystemNotification, clicked: Clicked) -> ShowResult {
        let (answer, result) = tokio::sync::oneshot::channel();
        // A thread that is gone drops `answer` with the work: the result then says the notifier ended.
        let _ = self.work.send(Work::Show(notification, clicked, answer));
        result
    }

    /// Takes the notification `id` away, on the notifier's thread.
    pub fn withdraw(&self, id: &str) {
        let _ = self.work.send(Work::Withdraw(id.to_owned()));
    }

    /// Takes every notification still shown away, on the notifier's thread: at the app's end, which does not wait
    /// for it. Where the app ends first, its connection's end takes them too on GNOME.
    pub fn withdraw_all(&self) {
        let _ = self.work.send(Work::WithdrawAll);
    }
}

/// The notifier's thread: does the work in the order it was handed, until the app lets go of [`Notifications`].
fn serve(server: &Server, to_do: mpsc::Receiver<Work>) {
    for work in to_do {
        match work {
            Work::Show(mut notification, clicked, answer) => {
                let shown = server.get().and_then(|connection| {
                    if !notification.actions.is_empty() && !connection.supports_actions() {
                        notification.actions.clear();
                    }
                    connection.show(&notification, clicked)
                });
                // Nobody may be waiting any more (the page went): nothing to tell then.
                let _ = answer.send(shown);
            }
            Work::Withdraw(id) => {
                if let Some(connection) = server.opened() {
                    connection.withdraw(&id);
                }
            }
            Work::WithdrawAll => {
                if let Some(connection) = server.opened() {
                    connection.withdraw_all();
                }
            }
        }
    }
}

impl Freedesktop {
    /// Over the session bus. Fails without a session bus.
    pub fn session() -> Result<Self, NotificationError> {
        Self::over(Connection::session().map_err(system)?)
    }

    /// Over `connection`, whose other end is (or reaches) the notification server. Its signals are heard on a
    /// thread of its own, `koe-platform-notifications`, for as long as the connection lives.
    pub fn over(connection: Connection) -> Result<Self, NotificationError> {
        let rule = MatchRule::builder()
            .msg_type(Type::Signal)
            .interface(INTERFACE)
            .map_err(system)?
            .path(PATH)
            .map_err(system)?
            .build();
        let signals = MessageIterator::for_match_rule(rule, &connection, None).map_err(system)?;
        let shown = ShownByServerId::default();
        let heard = Arc::clone(&shown);
        std::thread::Builder::new()
            .name("koe-platform-notifications".into())
            .spawn(move || listen(signals, &heard))
            .map_err(system)?;
        Ok(Self { connection, shown })
    }

    /// Whether the connection is still open: zbus marks it closed when the other end or the bus ends it, or its
    /// socket fails. A closed one fails every call at once, and its listening thread has ended.
    pub fn is_open(&self) -> bool {
        !self.connection.is_closed()
    }

    /// Shows `notification`; `clicked` runs on the listening thread when it is clicked or one of its buttons
    /// pressed.
    pub fn show(
        &self,
        notification: &SystemNotification,
        clicked: Clicked,
    ) -> Result<(), NotificationError> {
        let reply = self
            .connection
            .call_method(
                Some(DESTINATION),
                PATH,
                Some(INTERFACE),
                "Notify",
                &(
                    APP_NAME,
                    0u32,
                    "",
                    notification.title.as_str(),
                    notification.body.as_str(),
                    actions(notification),
                    hints(notification.sound),
                    SERVERS_TIMEOUT,
                ),
            )
            .map_err(system)?;
        let server_id: u32 = reply.body().deserialize().map_err(system)?;
        // A signal about it that came before this line (a server that closes it at once) found nothing to do: the
        // entry then stays until it is withdrawn or replaced, or the app ends.
        self.shown.lock().unwrap().insert(
            server_id,
            Shown {
                id: notification.id.clone(),
                clicked,
            },
        );
        Ok(())
    }

    /// Takes the notification `id` off the screen and the server's list.
    pub fn withdraw(&self, id: &str) {
        let server_ids: Vec<u32> = {
            let mut shown = self.shown.lock().unwrap();
            let server_ids: Vec<u32> = shown
                .iter()
                .filter(|(_, shown)| shown.id == id)
                .map(|(server_id, _)| *server_id)
                .collect();
            for server_id in &server_ids {
                shown.remove(server_id);
            }
            server_ids
        };
        self.close(&server_ids);
    }

    /// Takes every notification still shown away, in the order the server numbered them.
    pub fn withdraw_all(&self) {
        let mut server_ids: Vec<u32> = self
            .shown
            .lock()
            .unwrap()
            .drain()
            .map(|(id, _)| id)
            .collect();
        server_ids.sort_unstable();
        self.close(&server_ids);
    }

    /// The server's `GetCapabilities` names `actions`. A server that cannot be asked has none.
    pub fn supports_actions(&self) -> bool {
        self.connection
            .call_method(
                Some(DESTINATION),
                PATH,
                Some(INTERFACE),
                "GetCapabilities",
                &(),
            )
            .ok()
            .and_then(|reply| reply.body().deserialize::<Vec<String>>().ok())
            .is_some_and(|capabilities| capabilities.iter().any(|c| c == "actions"))
    }

    /// `CloseNotification` of each one. Best effort: a notification the server no longer has needs nothing.
    fn close(&self, server_ids: &[u32]) {
        for &server_id in server_ids {
            let _ = self.connection.call_method(
                Some(DESTINATION),
                PATH,
                Some(INTERFACE),
                "CloseNotification",
                &(server_id,),
            );
        }
    }
}

/// `Notify`'s actions: the click on the notification itself (`default`, no text) and then its buttons, each its id
/// and its text.
fn actions(notification: &SystemNotification) -> Vec<&str> {
    let mut actions = vec![DEFAULT_ACTION, ""];
    for action in &notification.actions {
        actions.push(&action.id);
        actions.push(&action.label);
    }
    actions
}

/// `Notify`'s hints: the sound. The system's is no hint, as before the setting existed.
fn hints(sound: NotificationSound) -> HashMap<&'static str, Value<'static>> {
    let mut hints = HashMap::new();
    match sound {
        NotificationSound::System => {}
        NotificationSound::None => {
            hints.insert("suppress-sound", Value::from(true));
        }
        named => {
            if let Some(name) = named.freedesktop_name() {
                hints.insert("sound-name", Value::from(name));
            }
        }
    }
    hints
}

/// Hears the server's signals until the connection ends: a click or a button runs what the notification was shown
/// with, once; a notification closed (by the user, by its time or by the app) is forgotten.
fn listen(signals: MessageIterator, shown: &Mutex<HashMap<u32, Shown>>) {
    for message in signals {
        let Ok(message) = message else {
            continue;
        };
        let header = message.header();
        match header.member().map(|member| member.as_str()) {
            Some("ActionInvoked") => {
                let Ok((server_id, action)) = message.body().deserialize::<(u32, String)>() else {
                    continue;
                };
                let entry = shown.lock().unwrap().remove(&server_id);
                if let Some(entry) = entry {
                    (entry.clicked)((action != DEFAULT_ACTION).then_some(action.as_str()));
                }
            }
            Some("NotificationClosed") => {
                if let Ok((server_id, _reason)) = message.body().deserialize::<(u32, u32)>() {
                    shown.lock().unwrap().remove(&server_id);
                }
            }
            _ => {}
        }
    }
    // The connection is gone, and with it the notifications it showed.
    shown.lock().unwrap().clear();
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::notifications::NotificationAction;
    use std::os::unix::net::UnixStream;
    use std::sync::mpsc;
    use std::time::Duration;
    use zbus::zvariant::OwnedValue;

    /// A `Notify` the fake server heard: summary, body, actions and hints (each in GVariant's text).
    #[derive(Debug, Clone, PartialEq)]
    struct Notified {
        app_name: String,
        summary: String,
        body: String,
        actions: Vec<String>,
        hints: HashMap<String, String>,
    }

    #[derive(Default)]
    struct Heard {
        notified: Vec<Notified>,
        closed: Vec<u32>,
    }

    /// How a fake server answers.
    #[derive(Clone, Copy, PartialEq)]
    enum Answers {
        /// As the spec says.
        Yes,
        /// Never: it hears the calls and does not answer them, as a server that hangs.
        Never,
        /// With an error to `Notify`, as a server that refuses the notification.
        Refusing,
    }

    /// A notification server with the methods of the spec the app calls; ids from 1.
    struct FakeServer {
        heard: Arc<Mutex<Heard>>,
        capabilities: Vec<String>,
        answers: Answers,
        /// The name of each call, as it comes, once what it heard is noted: a name here means `heard` has it.
        calls: mpsc::Sender<String>,
    }

    impl FakeServer {
        /// Tells the test of `method`, after the method noted what it heard, and then answers, or never does.
        async fn called(&self, method: &str) {
            let _ = self.calls.send(method.to_owned());
            if self.answers == Answers::Never {
                std::future::pending::<()>().await;
            }
        }
    }

    #[zbus::interface(name = "org.freedesktop.Notifications")]
    impl FakeServer {
        #[allow(clippy::too_many_arguments)]
        async fn notify(
            &self,
            app_name: String,
            _replaces_id: u32,
            _app_icon: String,
            summary: String,
            body: String,
            actions: Vec<String>,
            hints: HashMap<String, OwnedValue>,
            _expire_timeout: i32,
        ) -> zbus::fdo::Result<u32> {
            let id = {
                let mut heard = self.heard.lock().unwrap();
                heard.notified.push(Notified {
                    app_name,
                    summary,
                    body,
                    actions,
                    hints: hints
                        .into_iter()
                        .map(|(key, value)| (key, value.to_string()))
                        .collect(),
                });
                heard.notified.len() as u32
            };
            self.called("Notify").await;
            if self.answers == Answers::Refusing {
                return Err(zbus::fdo::Error::Failed("too many notifications".into()));
            }
            Ok(id)
        }

        async fn close_notification(&self, id: u32) {
            self.heard.lock().unwrap().closed.push(id);
            self.called("CloseNotification").await;
        }

        async fn get_capabilities(&self) -> Vec<String> {
            self.called("GetCapabilities").await;
            self.capabilities.clone()
        }
    }

    /// The app's notifications over one end of a pair of sockets, and the fake server at the other.
    struct Rig {
        server: Connection,
        heard: Arc<Mutex<Heard>>,
        notifications: Freedesktop,
        clicks: mpsc::Receiver<String>,
        heard_click: mpsc::Sender<String>,
    }

    /// A fake server with `capabilities` at one end of a pair of sockets: its connection and what it hears, and the
    /// app's connection at the other end.
    fn pair(capabilities: &[&str]) -> (Connection, Arc<Mutex<Heard>>, Connection) {
        let (server, heard, _calls, app) = fake_pair(capabilities, Answers::Yes);
        (server, heard, app)
    }

    /// [`pair`], with the names of the calls the fake server hears, and a server that `answers` so.
    fn fake_pair(
        capabilities: &[&str],
        answers: Answers,
    ) -> (
        Connection,
        Arc<Mutex<Heard>>,
        mpsc::Receiver<String>,
        Connection,
    ) {
        let (server_end, app_end) = UnixStream::pair().unwrap();
        let heard = Arc::new(Mutex::new(Heard::default()));
        let (calls, heard_calls) = mpsc::channel();
        let fake = FakeServer {
            heard: Arc::clone(&heard),
            capabilities: capabilities.iter().map(|c| (*c).to_owned()).collect(),
            answers,
            calls,
        };
        let serving = std::thread::spawn(move || {
            zbus::blocking::connection::Builder::async_io_unix_stream(server_end)
                .server(zbus::Guid::generate())
                .unwrap()
                .p2p()
                .serve_at(PATH, fake)
                .unwrap()
                .build()
                .unwrap()
        });
        let app = zbus::blocking::connection::Builder::async_io_unix_stream(app_end)
            .p2p()
            .build()
            .unwrap();
        (serving.join().unwrap(), heard, heard_calls, app)
    }

    /// The fake servers' ends of the connections a [`Server`] opened, with what each heard.
    type Fakes = Arc<Mutex<Vec<(Connection, Arc<Mutex<Heard>>)>>>;

    impl Rig {
        fn new(capabilities: &[&str]) -> Self {
            let (server, heard, app) = pair(capabilities);
            let (heard_click, clicks) = mpsc::channel();
            Self {
                server,
                heard,
                notifications: Freedesktop::over(app).unwrap(),
                clicks,
                heard_click,
            }
        }

        /// Shows `id`; its click is heard as `id`, a button as `id#button`.
        fn show(&self, notification: SystemNotification) {
            let id = notification.id.clone();
            let heard = self.heard_click.clone();
            self.notifications
                .show(
                    &notification,
                    Box::new(move |action| {
                        let click = match action {
                            Some(action) => format!("{id}#{action}"),
                            None => id,
                        };
                        heard.send(click).unwrap();
                    }),
                )
                .unwrap();
        }

        /// The server emits `signal` with `body`, as the user's click or its close would.
        fn emit<B: serde::Serialize + zbus::zvariant::DynamicType>(&self, signal: &str, body: &B) {
            self.server
                .emit_signal(Option::<&str>::None, PATH, INTERFACE, signal, body)
                .unwrap();
        }

        /// The next click the app heard (the signals are heard on their own thread).
        fn next_click(&self) -> String {
            self.clicks.recv_timeout(Duration::from_secs(10)).unwrap()
        }
    }

    fn notification(id: &str) -> SystemNotification {
        SystemNotification {
            id: id.into(),
            title: format!("{id} title"),
            body: format!("{id} body"),
            sound: NotificationSound::System,
            actions: Vec::new(),
        }
    }

    #[test]
    fn notify_carries_the_texts_the_click_and_the_buttons_and_the_click_comes_back_on_the_same_connection(
    ) {
        let rig = Rig::new(&["actions", "body"]);
        rig.show(SystemNotification {
            actions: vec![
                NotificationAction {
                    id: "allow".into(),
                    label: "Permitir".into(),
                },
                NotificationAction {
                    id: "deny".into(),
                    label: "Denegar".into(),
                },
            ],
            ..notification("alerts/e1/a1")
        });
        rig.show(notification("alerts/e1/a2"));
        let notified = rig.heard.lock().unwrap().notified.clone();
        assert_eq!(
            notified[0],
            Notified {
                app_name: "KoeCode".into(),
                summary: "alerts/e1/a1 title".into(),
                body: "alerts/e1/a1 body".into(),
                actions: ["default", "", "allow", "Permitir", "deny", "Denegar"]
                    .map(str::to_owned)
                    .to_vec(),
                hints: HashMap::new(),
            }
        );
        assert_eq!(
            notified[1].actions,
            ["default", ""].map(str::to_owned).to_vec()
        );

        // After `show` has returned, the connection that sent `Notify` is still there and hears the user.
        rig.emit("ActionInvoked", &(1u32, "deny"));
        assert_eq!(rig.next_click(), "alerts/e1/a1#deny");
        rig.emit("ActionInvoked", &(2u32, DEFAULT_ACTION));
        assert_eq!(rig.next_click(), "alerts/e1/a2");
        // Each is heard once: a second signal about either is nobody's.
        rig.emit("ActionInvoked", &(1u32, "allow"));
        rig.show(notification("alerts/e1/a3"));
        rig.emit("ActionInvoked", &(3u32, DEFAULT_ACTION));
        assert_eq!(rig.next_click(), "alerts/e1/a3");
    }

    #[test]
    fn withdrawing_one_closes_it_on_the_same_connection_and_the_others_stay() {
        let rig = Rig::new(&["actions"]);
        rig.show(notification("n1"));
        rig.show(notification("n2"));
        rig.notifications.withdraw("n1");
        rig.notifications.withdraw("never-shown");
        assert_eq!(rig.heard.lock().unwrap().closed, vec![1]);
        // A late click on the one withdrawn is ignored; the other still answers.
        rig.emit("ActionInvoked", &(1u32, DEFAULT_ACTION));
        rig.emit("ActionInvoked", &(2u32, DEFAULT_ACTION));
        assert_eq!(rig.next_click(), "n2");
    }

    #[test]
    fn the_apps_end_closes_every_notification_still_shown_and_nothing_the_server_closed() {
        let rig = Rig::new(&["actions"]);
        for id in ["n1", "n2", "n3", "n4"] {
            rig.show(notification(id));
        }
        // The user closes n2 and clicks n4; the signals are heard in order, so once n4's click is heard n2's close
        // was too.
        rig.emit("NotificationClosed", &(2u32, 2u32));
        rig.emit("ActionInvoked", &(4u32, DEFAULT_ACTION));
        assert_eq!(rig.next_click(), "n4");
        rig.notifications.withdraw_all();
        assert_eq!(rig.heard.lock().unwrap().closed, vec![1, 3]);
        rig.notifications.withdraw_all();
        assert_eq!(rig.heard.lock().unwrap().closed, vec![1, 3]);
    }

    #[test]
    fn a_connection_that_closed_is_left_for_a_new_one_at_the_next_notification() {
        // Each connection the server opens is a new pair; the test keeps the fake servers' ends.
        let fakes: Fakes = Arc::default();
        let made = Arc::clone(&fakes);
        let server = Server::new(move || {
            let (fake, heard, app) = pair(&["actions"]);
            made.lock().unwrap().push((fake, heard));
            Freedesktop::over(app)
        });
        assert!(server.opened().is_none());
        let first = server.get().unwrap();
        first.show(&notification("n1"), Box::new(|_| {})).unwrap();
        assert!(Arc::ptr_eq(&first, &server.get().unwrap()));

        // The bus drops the app: its end of the connection closes.
        let (fake, first_heard) = fakes.lock().unwrap().remove(0);
        fake.close().unwrap();
        first.connection.closed();
        assert!(!first.is_open());
        // Withdrawing through the closed one fails at once, without an answer to wait for.
        first.withdraw("n1");
        first.withdraw_all();

        // The next notification goes over a new connection.
        let second = server.get().unwrap();
        assert!(!Arc::ptr_eq(&first, &second));
        assert!(second.is_open());
        second.show(&notification("n2"), Box::new(|_| {})).unwrap();
        let fakes = fakes.lock().unwrap();
        assert_eq!(fakes.len(), 1);
        let summaries = |heard: &Mutex<Heard>| -> Vec<String> {
            heard
                .lock()
                .unwrap()
                .notified
                .iter()
                .map(|n| n.summary.clone())
                .collect()
        };
        assert_eq!(summaries(&first_heard), vec!["n1 title".to_owned()]);
        assert_eq!(summaries(&fakes[0].1), vec!["n2 title".to_owned()]);
    }

    /// [`Notifications`] over one fake server: what it hears, the names of its calls, its end of the connection (kept
    /// open), and the clicks heard as in [`Rig::show`].
    struct Notifier {
        notifications: Arc<Notifications>,
        heard: Arc<Mutex<Heard>>,
        calls: mpsc::Receiver<String>,
        _fake: Arc<Mutex<Option<Connection>>>,
    }

    impl Notifier {
        fn new(capabilities: &'static [&'static str], answers: Answers) -> Self {
            let (server, heard, calls, app) = fake_pair(capabilities, answers);
            let fake = Arc::new(Mutex::new(Some(server)));
            let app = Mutex::new(Some(app));
            let notifications = Arc::new(Notifications::new(Server::new(move || {
                Freedesktop::over(app.lock().unwrap().take().expect("one connection"))
            })));
            Self {
                notifications,
                heard,
                calls,
                _fake: fake,
            }
        }

        /// The next call the server heard.
        fn next_call(&self) -> String {
            self.calls.recv_timeout(Duration::from_secs(10)).unwrap()
        }
    }

    /// Runs `work` on a thread of its own and gives what it returned, if it came back within the bound.
    fn returns<T: Send + 'static>(work: impl FnOnce() -> T + Send + 'static) -> Option<T> {
        let (done, came_back) = mpsc::channel();
        std::thread::spawn(move || {
            let _ = done.send(work());
        });
        came_back.recv_timeout(Duration::from_secs(5)).ok()
    }

    /// How a notification went, once the notifier's thread tells it.
    fn how_it_went(result: ShowResult) -> Result<(), NotificationError> {
        result
            .blocking_recv()
            .expect("the notifier's thread answers")
    }

    #[test]
    fn a_server_that_never_answers_holds_up_neither_the_window_nor_the_apps_end() {
        let notifier = Notifier::new(&["actions"], Answers::Never);
        let shown = Arc::clone(&notifier.notifications);
        let mut result = returns(move || {
            shown.show(
                SystemNotification {
                    actions: vec![NotificationAction {
                        id: "allow".into(),
                        label: "Permitir".into(),
                    }],
                    ..notification("n1")
                },
                Box::new(|_| {}),
            )
        })
        .expect("show came back");
        // The notifier's thread asked the server and is waiting for it; how the notification went is not known.
        assert_eq!(notifier.next_call(), "GetCapabilities");
        assert!(matches!(
            result.try_recv(),
            Err(tokio::sync::oneshot::error::TryRecvError::Empty)
        ));
        let more = Arc::clone(&notifier.notifications);
        assert!(returns(move || {
            drop(more.show(notification("n2"), Box::new(|_| {})));
            more.withdraw("n1");
            more.withdraw_all();
        })
        .is_some());
    }

    #[test]
    fn the_notifier_thread_shows_and_withdraws_in_order_and_drops_the_buttons_a_server_does_not_have(
    ) {
        let notifier = Notifier::new(&["body"], Answers::Yes);
        let first = notifier.notifications.show(
            SystemNotification {
                actions: vec![NotificationAction {
                    id: "allow".into(),
                    label: "Permitir".into(),
                }],
                ..notification("n1")
            },
            Box::new(|_| {}),
        );
        let second = notifier
            .notifications
            .show(notification("n2"), Box::new(|_| {}));
        notifier.notifications.withdraw("n1");
        notifier.notifications.withdraw_all();
        let calls: Vec<String> = (0..5).map(|_| notifier.next_call()).collect();
        assert_eq!(
            calls,
            [
                "GetCapabilities",
                "Notify",
                "Notify",
                "CloseNotification",
                "CloseNotification"
            ]
            .map(str::to_owned)
            .to_vec()
        );
        assert!(how_it_went(first).is_ok());
        assert!(how_it_went(second).is_ok());
        let heard = notifier.heard.lock().unwrap();
        assert_eq!(
            heard.notified[0].actions,
            ["default", ""].map(str::to_owned).to_vec()
        );
        assert_eq!(heard.closed, vec![1, 2]);
    }

    #[test]
    fn a_notification_the_server_refuses_or_that_finds_no_bus_comes_back_as_an_error() {
        let refusing = Notifier::new(&[], Answers::Refusing);
        let refused = how_it_went(
            refusing
                .notifications
                .show(notification("n1"), Box::new(|_| {})),
        )
        .unwrap_err()
        .to_string();
        assert!(refused.contains("too many notifications"), "{refused}");

        let without_bus = Notifications::new(Server::new(|| {
            Err(NotificationError::System("no session bus".into()))
        }));
        assert_eq!(
            how_it_went(without_bus.show(notification("n1"), Box::new(|_| {})))
                .unwrap_err()
                .to_string(),
            "the system could not show the notification: no session bus"
        );
    }

    #[test]
    fn the_buttons_are_there_when_the_server_names_actions() {
        assert!(Rig::new(&["body", "actions"])
            .notifications
            .supports_actions());
        assert!(!Rig::new(&["body"]).notifications.supports_actions());
    }

    #[test]
    fn the_sound_is_a_hint_and_the_systems_is_none() {
        let rig = Rig::new(&[]);
        for sound in [
            NotificationSound::System,
            NotificationSound::None,
            NotificationSound::Bell,
        ] {
            rig.show(SystemNotification {
                sound,
                ..notification("n")
            });
        }
        let hints: Vec<HashMap<String, String>> = rig
            .heard
            .lock()
            .unwrap()
            .notified
            .iter()
            .map(|n| n.hints.clone())
            .collect();
        assert_eq!(
            hints,
            vec![
                HashMap::new(),
                HashMap::from([("suppress-sound".to_owned(), "true".to_owned())]),
                HashMap::from([("sound-name".to_owned(), "\"bell\"".to_owned())]),
            ]
        );
    }
}
