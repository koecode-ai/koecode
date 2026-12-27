// The web view's console capture: the iPhone's script
// (apple/Shared/Services/WebSocket/WebViewSupport.swift, WebViewInterceptorScripts.console), run by
// WebViewScreen before each document's own scripts (a document-start script, as the iPhone's). Only the line that posts differs: here it goes to the
// koeConsole JavaScript interface (WebConsoleBridge, to WebPages) instead of WebKit's message handler.
(function() {
  if (window.__koeConsoleInstalled) return;
  window.__koeConsoleInstalled = true;
  var post = function(level, args) {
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
      window.koeConsole.post(level, parts.join(' '));
    } catch (e) {}
  };
  ['log', 'info', 'warn', 'error', 'debug'].forEach(function(level) {
    var orig = console[level];
    console[level] = function() {
      post(level, arguments);
      if (orig) orig.apply(console, arguments);
    };
  });
  window.addEventListener('error', function(e) {
    post('error', [(e.message || 'Error') + ' at ' + (e.filename || '?') + ':' + (e.lineno || '?')]);
  });
  window.addEventListener('unhandledrejection', function(e) {
    var reason = e.reason && e.reason.message ? e.reason.message : String(e.reason);
    post('error', ['Unhandled promise rejection: ' + reason]);
  });
})();
