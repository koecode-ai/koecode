// The page webview's console capture: the iPhone's script (apple/Shared/Services/WebSocket/WebViewSupport.swift,
// WebViewInterceptorScripts.console) and Android's (android/app/src/main/res/raw/web_console.js), run before each
// document's own scripts. Only the way out differs: the entries are queued and posted in batches to the app through
// Tauri's IPC, to `plugin:koe-project|web_console`, the one command the page webview may call (crates/koe-project).
// The same command, with `focus`, tells the app that the user pressed inside the page (its panel takes the focus).
(function () {
  if (window.__koeConsoleInstalled) return;
  window.__koeConsoleInstalled = true;
  // What the app keeps (WebConsole, 1000 entries of up to 8192 characters): more would only cross the IPC to be dropped.
  var MAX_QUEUED = 1000;
  var MAX_CHARS = 8193;
  var setTimer = window.setTimeout.bind(window);
  var queue = [];
  var scheduled = false;
  var schedule = function (delay) {
    if (scheduled) return;
    scheduled = true;
    setTimer(flush, delay);
  };
  var flush = function () {
    scheduled = false;
    if (!queue.length) return;
    var internals = window.__TAURI_INTERNALS__;
    if (!internals || typeof internals.invoke !== 'function') {
      schedule(50);
      return;
    }
    var entries = queue;
    queue = [];
    try {
      var sent = internals.invoke('plugin:koe-project|web_console', { entries: entries });
      if (sent && typeof sent.catch === 'function') sent.catch(function () {});
    } catch (e) {}
  };
  var post = function (level, args) {
    try {
      var parts = [];
      for (var i = 0; i < args.length; i++) {
        var a = args[i];
        if (a === null) { parts.push('null'); continue; }
        if (a === undefined) { parts.push('undefined'); continue; }
        if (typeof a === 'object') {
          try { parts.push(JSON.stringify(a)); }
          catch (e) { parts.push(String(a)); }
        } else {
          parts.push(String(a));
        }
      }
      var message = parts.join(' ');
      if (message.length > MAX_CHARS) message = message.slice(0, MAX_CHARS);
      if (queue.length >= MAX_QUEUED) queue.shift();
      queue.push({ level: level, message: message, timestamp: Date.now() });
      schedule(0);
    } catch (e) {}
  };
  ['log', 'info', 'warn', 'error', 'debug'].forEach(function (level) {
    var orig = console[level];
    console[level] = function () {
      post(level, arguments);
      if (orig) orig.apply(console, arguments);
    };
  });
  window.addEventListener('error', function (e) {
    post('error', [(e.message || 'Error') + ' at ' + (e.filename || '?') + ':' + (e.lineno || '?')]);
  });
  window.addEventListener('unhandledrejection', function (e) {
    var reason = e.reason && e.reason.message ? e.reason.message : String(e.reason);
    post('error', ['Unhandled promise rejection: ' + reason]);
  });
  // A document that goes away right after writing: what is queued leaves before it.
  window.addEventListener('pagehide', flush);
  // A press inside the page, or the page's window taking the system's focus: the app gives the page's panel the
  // focus, through the same command (`focus`). What is queued leaves first. The notice carries nothing of the page.
  var focused = function () {
    flush();
    var internals = window.__TAURI_INTERNALS__;
    if (!internals || typeof internals.invoke !== 'function') return;
    try {
      var sent = internals.invoke('plugin:koe-project|web_console', { entries: [], focus: true });
      if (sent && typeof sent.catch === 'function') sent.catch(function () {});
    } catch (e) {}
  };
  window.addEventListener('pointerdown', focused, true);
  window.addEventListener('focus', focused);
})();
