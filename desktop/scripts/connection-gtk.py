"""Run the synthetic screens in the Linux desktop WebView."""

import gi
import json
import os
import subprocess
import sys
import time
import mimetypes
from pathlib import Path

# Never send keyboard or pointer input to the login session. Start a private X server
# and accessibility bus before importing GTK, even when called from a graphical shell.
if not __debug__:
    raise RuntimeError("The checks require Python assertions")
if "KOE_GTK_CHILD" not in os.environ:
    os.environ.update(KOE_GTK_CHILD="1", GDK_BACKEND="x11", GIO_USE_VFS="local",
                      GSETTINGS_BACKEND="memory", WEBKIT_DISABLE_DMABUF_RENDERER="1")
    os.execvp("dbus-run-session", ["dbus-run-session", "--", "xvfb-run", "-a", "-s",
                                   "-screen 0 1440x900x24", sys.executable, "-u", *sys.argv])

gi.require_version("Gtk", "3.0")
gi.require_version("WebKit2", "4.1")
gi.require_version("Atspi", "2.0")
from gi.repository import Atspi, GLib, Gio, Gtk, Gdk, WebKit2

build = Path(os.environ["KOECODE_BUILD_DIR"])
mode = sys.argv[1]
Gtk.Settings.get_default().set_property("gtk-enable-animations", mode != "reduced")
window = Gtk.Window()
window.set_decorated(False)
window.set_default_size(1280, 800)
view = WebKit2.WebView.new_with_context(WebKit2.WebContext.new_ephemeral())
view.get_settings().set_hardware_acceleration_policy(WebKit2.HardwareAccelerationPolicy.NEVER)
view.get_settings().set_enable_write_console_messages_to_stdout(True)


def serve(request):
    path = (build / "gtk" / request.get_path().lstrip("/")).resolve()
    assert path.is_relative_to(build / "gtk")
    data = path.read_bytes()
    request.finish(Gio.MemoryInputStream.new_from_bytes(GLib.Bytes.new(data)), len(data), mimetypes.guess_type(path)[0])

view.get_user_content_manager().add_script(WebKit2.UserScript.new("""
    const fixed = Date.UTC(2026, 2, 14, 10, 30);
    window.Date = class extends Date {
        constructor(...args) { super(...(args.length ? args : [fixed])) }
        static now() { return fixed }
    };
""", WebKit2.UserContentInjectedFrames.TOP_FRAME, WebKit2.UserScriptInjectionTime.START, None, None))
view.get_context().register_uri_scheme("koetest", serve)
view.get_context().get_security_manager().register_uri_scheme_as_secure("koetest")
window.add(view)
window.show_all()
window.present()
view.grab_focus()


def until(fn, timeout=20):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        while Gtk.events_pending():
            Gtk.main_iteration()
        result = fn()
        if result:
            return result
        time.sleep(.002)
    raise TimeoutError(fn)


def pause(t=.18):
    end = time.monotonic() + t
    until(lambda: time.monotonic() >= end)


def js(expr):
    out = []
    code = "return JSON.stringify(await (" + expr + ") ?? null)"
    view.call_async_javascript_function(code, -1, None, None, None, None,
                                        lambda v, r: out.append(r))
    until(lambda: out)
    return json.loads(view.call_async_javascript_function_finish(out[0]).to_string())


def tree(a):
    yield a
    for i in range(a.get_child_count()):
        child = a.get_child_at_index(i)
        if child:
            yield from tree(child)

native = []


# GTK exposes aria-live changes as child insertions. Read the actual inserted
# accessible text before the next transition can retire that child.


def event(e, *_):
    attrs = e.source.get_attributes()
    if attrs.get("live") == "polite" and attrs.get("atomic") == "true":
        native.append(Atspi.Text.get_text(e.any_data, 0, -1))


def button(name):
    for node in tree(desktop):
        if (node.get_role() == Atspi.Role.PUSH_BUTTON and node.get_name() == name
                and node.get_attributes().get("tag") == "button"):
            assert node.get_state_set().contains(Atspi.StateType.FOCUSABLE)
            assert Atspi.Action.get_n_actions(node)
            return node
    raise AssertionError(name)


def xdo(*args):
    subprocess.run(["xdotool", *map(str, args)], check=True)
    pause()


def rect(selector):
    box = js(f"document.querySelector('{selector}').getBoundingClientRect().toJSON()")
    return [box[k] for k in ("x", "y", "width", "height")]


def click(selector):
    x, y, w, h = rect(selector)
    xdo("mousemove", int(x+w/2), int(y+h/2), "click", 1)


def exists(selector):
    return js(f"!!document.querySelector('{selector}')")


def load(scene, theme="light", lang="es"):
    name = scene if mode == "settings" else "connection-" + scene
    print(scene, theme, flush=True)
    window.resize(*((800, 500) if scene == "narrow" else (1280, 800)))
    xdo("mousemove", 1400, 880)
    uri = f"koetest://localhost/screens.html?screen={name}&os=gnome&lang={lang}&theme={theme}"
    view.load_uri(uri)
    until(lambda: not view.is_loading())
    until(lambda: js("document.documentElement.dataset.screenReady || document.documentElement.dataset.screenError"))
    assert not js("document.documentElement.dataset.screenError")
    assert js("document.documentElement.dataset.theme") == theme
    pause()
    # Enumerate before the first cut so WebKit has enabled the accessibility tree.
    if mode == "settings":
        return
    assert sum(a.get_attributes().get("live") == "polite" for a in tree(desktop)) >= 2
    pause()
    native.clear()


def step(action):
    js(f"koeConnection.step('{action}')")
    pause()


def check_events(count):
    labels = js("koeConnection.emissions.map(e=>e.label)")
    assert len(labels) == count and native == labels, (native, labels)


def layout():
    return js("""Array.from(document.querySelectorAll(
        '.koe-avatar-target,.koe-session-title-part,.koe-session-title-name,.koe-band-engine-name,.koe-session-folder,.koe-chat-list,.koe-panel,.xterm-screen'
    ), el => {
        const {x,y,width,height} = el.getBoundingClientRect();
        return [el.className,x,y,height,el.matches('.koe-session-folder') ? el.textContent : width]
    })""")


target = ".koe-avatar-target"
flyout = ".koe-connection-flyout"
title = "[data-action=session-title]"
avatar = ".koe-session-avatar"


def ring(phase, motion="none"):
    assert exists(f"{avatar}[data-phase={phase}]")
    assert js(f"getComputedStyle(document.querySelector('{avatar} > svg')).animationName") == motion
    assert exists(avatar+" [stroke-dasharray]") == (phase in ("connecting", "reconnecting"))
    if phase == "failed":
        assert exists(avatar+"[data-color=red]")


def live(scene, theme):
    load(scene, theme)
    reduced = theme == "dark"
    assert js("matchMedia('(prefers-reduced-motion: reduce)').matches") == reduced
    ring("connected")
    assert not exists("button"+target)
    color = js(f"document.querySelector('{avatar}').dataset.color")
    before = layout()
    step("cutOther")
    step("retryOther")
    check_events(2)
    ring("connected")
    step("cut")
    check_events(3)
    ring("reconnecting", "none" if reduced else "koe-avatar-spin")
    assert before == layout()
    node = button("Studio: Reconectando con el motor")
    box = Atspi.Component.get_extents(node, Atspi.CoordType.WINDOW)
    x, y, w, h = rect(target)
    print("AT-SPI", box.x, box.y, box.width, box.height, "CSS", x, y, w, h)
    assert box.width <= w+1 and box.height <= h+1
    assert min(box.width, box.height, w, h) >= 28
    assert abs(box.x-x) <= 1 and abs(box.y-y) <= 1
    assert js("""[...document.querySelectorAll('.koe-avatar-target,.koe-session-title-part')].every(el=>{
        const {x,y,width,height}=el.getBoundingClientRect();
        return width>=28 && height>=28 && !el.hasAttribute('data-tauri-drag-region') &&
          [[x+1,y+14],[x+width-1,y+14],[x+14,y+1],[x+14,y+height-1]].every(([px,py])=>el.contains(document.elementFromPoint(px,py)))
    })""")
    for part in ("[data-action=session-project]", title):
        if exists(part):
            assert rect(part)[0] >= x + w
            assert rect(part)[0] >= box.x + box.width - 1  # AT-SPI rounds edges out

    assert not exists(flyout)
    click(target)
    assert rect(flyout)[1] >= y+h
    button("Detalles del motor")
    click(title)
    assert not exists(flyout) and exists(".koe-session-actions[role=menu]")
    xdo("key", "Escape")
    assert not exists(".koe-session-actions")
    click(target)
    xdo("key", "Escape")
    assert not exists(flyout)
    xdo("key", "Return")
    assert exists(flyout)
    for _ in range(3):
        step("retry")
        ring("failed")
        check_events(4)
        assert before == layout()
    button("Studio: Sin conexión con el motor: No se puede conectar con el motor")
    assert not exists(".koe-session-header [data-action=toggle-view]:enabled")
    assert exists("[data-action=engine-details]:focus")
    xdo("key", "Tab")
    assert exists("[data-action=retry]:focus")
    button("Reintentar")
    js("koeScreen.engine.start()")
    xdo("key", "Return")
    js("koeScreen.settle()")
    check_events(5)
    ring("connected")
    assert exists(f"{avatar}[data-color={color}]") and not exists("button"+target)
    assert not exists(flyout)
    step("cut")
    step("retry")
    click(target)
    step("change")
    check_events(8)
    print(native)
    assert all(label.startswith("build-box: ") for label in native[:2])
    assert all(label.startswith("Studio: ") for label in native[2:])
    assert native[4] == "Studio: Motor conectado"
    assert native[5:7] == native[2:4] and "Actualiza KoeCode" in native[7]
    button(native[7])
    button("Actualizar")
    xdo("key", "Tab")
    assert exists("[data-action=update_app]:focus")
    xdo("key", "Return")
    pause()
    assert not exists(flyout) and js("koeScreen.platform.browsed") == ["https://koecode.ai/#download"]


Atspi.init()
listener = Atspi.EventListener.new(event, None)
listener.register("object:children-changed:add")
desktop = Atspi.get_desktop(0)
pause()
xdo("windowfocus", window.get_window().get_xid())


def destinations():
    load("failed")
    remote = js("(({engineId,hosts,port})=>({engineId,hosts,port}))(koeScreen.world.remote)")
    explain = f'[data-engine-id="{remote["engineId"]}"] [data-action=explain-engine]'
    click(explain)
    button("Detalles del motor")
    click("[data-action=engine-details]")
    assert exists(f'.koe-engine-page[data-engine-id="{remote["engineId"]}"]')
    load("failed")
    step("repairOther")
    click(explain)
    button("Volver a emparejar")
    click("[data-action=pair-again]")
    values = js("Array.from(document.querySelectorAll('[role=dialog] input'), n=>n.value)")
    assert remote["hosts"][0] in values and str(remote["port"]) in values, values
    load("queued")
    step("recoverOther")
    assert js("koeScreen.remote.sessionSends.length + koeScreen.engine.sessionSends.length") == 0
    step("recover")
    assert js("koeScreen.remote.sessionSends.length") == 0
    assert js("koeScreen.engine.sessionSends.map(s=>s.text)") == ["Repite las pruebas de sincronización."]


def check_advice(theme):
    def color(selector, prop="color"):
        return js(f"getComputedStyle(document.querySelector('{selector}')).{prop}")

    dark = theme == "dark"
    primary = '.koe-engine-explanation [data-variant="primary"]'
    accent = "rgb(96, 205, 255)" if dark else "rgb(0, 95, 184)"
    assert color(".koe-engine-explanation-remedy") == ("rgb(197, 197, 197)" if dark else "rgb(95, 95, 95)")
    assert color(".koe-engine-explanation-icon") == ("rgb(255, 153, 164)" if dark else "rgb(196, 43, 28)")
    assert color(primary, "backgroundColor") == accent
    assert color(primary) == ("rgb(0, 0, 0)" if dark else "rgb(255, 255, 255)")
    if exists(flyout):
        assert color('[data-action="engine-details"]') == accent


def capture():
    output = build / "gtk-shots"
    output.mkdir(exist_ok=True)
    scenes = js("koeScreens.filter(s=>s.startsWith('connection-'))")
    for theme in ("light", "dark"):
        for name in scenes:
            scene = name.removeprefix("connection-")
            load(scene, theme)
            if scene == "connecting":
                ring("connecting", "koe-avatar-spin")
                label = js("document.querySelector('.koe-avatar-target').ariaLabel")
                assert ": Conectando con el motor" in label, label
                button(label)
            if scene in ("open", "changed", "startup"):
                assert exists(flyout)
            if scene in ("open", "changed", "startup", "list"):
                check_advice(theme)
            if scene == "list":
                button("Reintentar")
            pix = Gdk.pixbuf_get_from_window(window.get_window(), 0, 0, *window.get_size())
            pix.savev(str(output / f"{name}-{theme}.png"), "png", [], [])


def settings():
    output = build / "gtk-settings"
    output.mkdir(exist_ok=True)
    scenes = json.loads(Path(__file__).with_name("connection-settings.json").read_text())
    for lang in ("es", "en"):
        for theme in ("light", "dark"):
            for name in scenes:
                load(name, theme, lang)
                pix = Gdk.pixbuf_get_from_window(window.get_window(), 0, 0, *window.get_size())
                pix.savev(str(output / f"{name}-{theme}-{lang}.png"), "png", [], [])
                if name == "settings-engine-history":
                    check_advice(theme)
                if name == "settings-engine-remote":
                    assert exists("[data-path]")
                    selector = ".koe-engine-advanced [aria-expanded=false]"
                    button(js(f"document.querySelector('{selector}').innerText.trim()"))
                    click(selector)
                    assert exists(".koe-engine-advanced [aria-expanded=true]")
                if name == "link-device":
                    assert exists(".koe-link-device-pin")
                if name == "link-device-pin-off":
                    button(js("document.querySelector('[data-action=copy-code]').innerText.trim()"))
                if name == "settings-devices":
                    assert not exists("[data-setting=remote-access], [data-setting=local-network]")


if mode == "settings":
    settings()
elif mode == "capture":
    load("live")
    capture()
elif mode == "reduced":
    live("koe-live", "dark")
elif mode == "check":
    live("live", "light")
    live("panels-live", "light")
    destinations()
else:
    raise ValueError(mode)
print("PASS", mode)
