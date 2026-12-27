// Windows test VM only. Build and run in an isolated folder.
using System;
using System.Collections.Concurrent;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows.Forms;
using Interop.UIAutomationClient;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

public class Notices : IUIAutomationEventHandler {
    public readonly ConcurrentQueue<string> Labels = new ConcurrentQueue<string>();

    public void HandleAutomationEvent(IUIAutomationElement source, int id) {
        try {
            var walker = new CUIAutomation().RawViewWalker;
            var text = source.CurrentName;
            for (var child = walker.GetFirstChildElement(source); child != null; child = walker.GetFirstChildElement(child)) {
                if (child.CurrentName != "") { text = child.CurrentName; break; }
            }
            Console.WriteLine("UIA " + text);
            Labels.Enqueue(text);
        } catch (Exception e) { Labels.Enqueue(e.Message); }
    }
}

class Probe : Form {
    readonly WebView2 view = new WebView2();
    readonly JavaScriptSerializer json = new JavaScriptSerializer();
    readonly Notices notices = new Notices();
    IUIAutomation automation;
    IUIAutomationElement root;
    CoreWebView2 Web { get { return view.CoreWebView2; } }

    delegate bool Visit(IntPtr hwnd, IntPtr param);
    [System.Runtime.InteropServices.DllImport("user32.dll")]
    static extern bool EnumChildWindows(IntPtr hwnd, Visit visit, IntPtr param);
    [System.Runtime.InteropServices.DllImport("user32.dll")]
    static extern int GetClassName(IntPtr hwnd, System.Text.StringBuilder name, int length);

    [STAThread]
    static void Main(string[] args) {
        Directory.SetCurrentDirectory(Environment.GetEnvironmentVariable("KOECODE_BUILD_DIR"));
        Environment.ExitCode = 1;
        var probe = new Probe { FormBorderStyle = FormBorderStyle.None, StartPosition = FormStartPosition.Manual, Location = Point.Empty };
        probe.Controls.Add(probe.view);
        probe.Shown += async delegate {
            try {
                await probe.Run(args.Single());
                Console.WriteLine("PASS " + args[0]);
                Environment.ExitCode = 0;
            } catch (Exception e) { Console.WriteLine(e); }
            finally { probe.Close(); }
        };
        Application.Run(probe);
    }

    async Task Run(string mode) {
        var env = await CoreWebView2Environment.CreateAsync(null, Path.GetFullPath("profile-" + Guid.NewGuid()),
            new CoreWebView2EnvironmentOptions("--force-renderer-accessibility --disable-backgrounding-occluded-windows"));
        Console.OutputEncoding = System.Text.Encoding.UTF8;
        Console.WriteLine(env.BrowserVersionString);
        await view.EnsureCoreWebView2Async(env);
        Web.SetVirtualHostNameToFolderMapping("screens.test", Path.GetFullPath("screens"), CoreWebView2HostResourceAccessKind.Deny);
        await Web.AddScriptToExecuteOnDocumentCreatedAsync(@"const fixed = Date.UTC(2026,2,14,10,30);
            window.Date = class extends Date {
              constructor(...args) { super(...(args.length ? args : [fixed])) }
              static now() { return fixed }
            }");
        if (mode == "check") {
            await Live("live", false);
            await Live("koe-live", true);
            await Live("panels-live", false);
            await Destinations();
        } else if (mode == "capture") await CaptureScenes();
        else if (mode == "settings") await Settings();
        else throw new Exception(mode);
        await Task.Run(() => automation.RemoveAllEventHandlers());
    }

    // WebView2 owns a separate UIA fragment. Bind to the renderer after navigation.
    async Task Bind() {
        var hwnd = IntPtr.Zero;
        EnumChildWindows(view.Handle, (h,p) => {
            var name = new System.Text.StringBuilder(256);
            GetClassName(h,name,256);
            if (name.ToString()=="Chrome_RenderWidgetHostHWND") hwnd=h;
            return true;
        },IntPtr.Zero);
        if (hwnd == IntPtr.Zero) throw new Exception("No WebView renderer");
        await Task.Run(() => {
            if (automation == null) automation = new CUIAutomation8();
            root = automation.ElementFromHandle(hwnd);
            // UIA_LiveRegionChangedEventId, scoped to this renderer only.
            automation.AddAutomationEventHandler(20024, root, TreeScope.TreeScope_Subtree, null, notices);
        });
    }

    async Task<string> Js(string expr) {
        var code = "(async()=>JSON.stringify(await (" + expr + ") ?? null))()";
        var reply = await Web.CallDevToolsProtocolMethodAsync("Runtime.evaluate",
            json.Serialize(new { expression = code, awaitPromise = true, returnByValue = true }));
        dynamic data = json.DeserializeObject(reply);
        if (data.ContainsKey("exceptionDetails")) throw new Exception(expr + " " + reply);
        return data["result"]["value"];
    }

    async Task Check(string expr) {
        if (await Js(expr) != "true") throw new Exception(expr);
    }

    async Task Scene(string scene, string theme, string lang = null) {
        string name = lang == null ? "connection-" + scene : scene;
        if (automation != null) await Task.Run(() => automation.RemoveAllEventHandlers());
        Console.WriteLine(scene + " " + theme);
        // The VM desktop can be smaller than the test viewport. Capture the WebView itself.
        ClientSize = view.Size = scene == "narrow" ? new Size(800,500) : new Size(1280,800);
        var loaded = new TaskCompletionSource<bool>();
        EventHandler<CoreWebView2NavigationCompletedEventArgs> handler = (s,e) => loaded.TrySetResult(e.IsSuccess);
        Web.NavigationCompleted += handler;
        Web.Navigate("https://screens.test/screens.html?screen=" + name + "&os=windows&lang=" + (lang ?? "es") + "&theme=" + theme);
        if (await Task.WhenAny(loaded.Task, Task.Delay(20000)) != loaded.Task || !loaded.Task.Result) throw new Exception("Navigation");
        Web.NavigationCompleted -= handler;
        for (int i=0; i<100 && await Js("!!document.documentElement.dataset.screenReady") != "true"; i++) await Task.Delay(100);
        await Check("!!document.documentElement.dataset.screenReady && document.documentElement.dataset.theme === '"+theme+"'");
        await Task.Delay(350);
        await Check("innerWidth === "+view.Width+" && innerHeight === "+view.Height);
        await Bind();
        string old;
        while (notices.Labels.TryDequeue(out old)) {}
    }

    async Task Step(string action) {
        await Js("koeConnection.step('"+action+"')");
        await Task.Delay(350);
    }

    async Task<tagRECT> Button(string name, bool invoke = false, int left = -1) {
        return await Task.Run(() => {
            // Match Button control type and Name, then use Invoke or ExpandCollapse.
            var nodes = root.FindAll(TreeScope.TreeScope_Descendants, automation.CreateAndCondition(
                automation.CreatePropertyCondition(30003, 50000), automation.CreatePropertyCondition(30005, name)));
            for (int i=0; i<nodes.Length; i++) {
                var node = nodes.GetElement(i);
                var box = node.CurrentBoundingRectangle;
                if (left >= 0 && Math.Abs(box.left-left)>1) continue;
                if (node.CurrentIsKeyboardFocusable == 0 || node.CurrentIsEnabled == 0) continue;
                var pattern = (IUIAutomationInvokePattern)node.GetCurrentPattern(10000);
                var expand = (IUIAutomationExpandCollapsePattern)node.GetCurrentPattern(10005);
                if (pattern == null && expand == null) throw new Exception("Missing action " + name);
                Console.WriteLine(name+" "+box.left+" "+box.top+" "+box.right+" "+box.bottom);
                if (invoke) {
                    if (pattern != null) pattern.Invoke();
                    else expand.Expand();
                }
                return box;
            }
            throw new Exception("Missing button " + name);
        });
    }

    async Task CheckEvents(int count) {
        var labels = json.Deserialize<string[]>(await Js("koeConnection.emissions.map(e=>e.label)"));
        if (labels.Length != count || !labels.SequenceEqual(notices.Labels))
            throw new Exception("Expected "+count+" events: "+string.Join("|",labels)+" vs "+string.Join("|",notices.Labels));
    }

    async Task Live(string scene, bool reduced) {
        await Web.CallDevToolsProtocolMethodAsync("Emulation.setEmulatedMedia", json.Serialize(new {
            features = new[] {new {name="prefers-reduced-motion", value=reduced?"reduce":"no-preference"}}
        }));
        await Scene(scene, reduced?"dark":"light");
        await Check("matchMedia('(prefers-reduced-motion: reduce)').matches === "+json.Serialize(reduced));
        await Ring("connected");
        var before = await Js(WorkLayout);
        var color = await Js("document.querySelector('.koe-session-avatar').dataset.color");
        await Step("cutOther");
        await Step("retryOther");
        await CheckEvents(2);
        await Ring("connected");
        await Step("cut");
        await CheckEvents(3);
        await Ring("reconnecting", !reduced);
        await Check("!document.querySelector('.koe-connection-flyout')");
        if (before != await Js(WorkLayout)) throw new Exception("Layout shifted");
        // The sidebar button has the same accessible name. Match the title by position.
        var box = await Button("Studio: Reconectando con el motor", true,
            int.Parse(await Js("Math.round(document.querySelector('.koe-avatar-target').getBoundingClientRect().left)")));
        await Task.Delay(350);
        await Check("!!document.querySelector('.koe-connection-flyout')");
        if (box.right-box.left < 28 || box.bottom-box.top < 28) throw new Exception("UIA bounds");
        await Check(@"(()=>{
          const avatar = document.querySelector('.koe-avatar-target');
          const a = avatar.getBoundingClientRect();
          return Math.abs(a.top-"+box.top+@") <= 1 && Math.abs(a.right-"+box.right+@") <= 1 &&
            document.querySelector('.koe-connection-flyout').getBoundingClientRect().top >= a.bottom &&
            [avatar,...document.querySelectorAll('.koe-session-title-part')].every(el=>{
              const {x,y,width,height}=el.getBoundingClientRect();
              return width>=28 && height>=28 && (el===avatar || x>=a.right) && !el.hasAttribute('data-tauri-drag-region') &&
                [[1,14],[width-1,14],[14,1],[14,height-1]].every(([dx,dy])=>el.contains(document.elementFromPoint(x+dx,y+dy)))
            })
        })()");
        await Button("Detalles del motor");
        await PointerClick("[data-action=session-title]");
        await Check("!document.querySelector('.koe-connection-flyout') && !!document.querySelector('.koe-session-actions[role=menu]')");
        await Escape();
        await Check("!document.querySelector('.koe-session-actions')");
        await PointerClick(".koe-avatar-target");
        await Check("!!document.querySelector('.koe-connection-flyout')");
        await Escape();
        await Check("!document.querySelector('.koe-connection-flyout')");
        await PointerClick(".koe-avatar-target");
        for (int i=0;i<3;i++) {
            await Step("retry");
            await CheckEvents(4);
            await Ring("failed");
            if (before != await Js(WorkLayout)) throw new Exception("Failure shifted layout");
        }
        await Button("Studio: Sin conexión con el motor: No se puede conectar con el motor", false, box.left);
        await Check("!document.querySelector('.koe-session-header [data-action=toggle-view]:enabled')");
        await Js("koeScreen.engine.start()");
        await Button("Reintentar", true);
        await Task.Delay(500);
        await CheckEvents(5);
        await Ring("connected");
        await Check("!document.querySelector('.koe-connection-flyout') && document.querySelector('.koe-session-avatar').dataset.color === "+color);
        await Step("cut");
        await Step("retry");
        await Button(notices.Labels.Last(), true, box.left);
        await Task.Delay(350);
        await Step("change");
        await CheckEvents(8);
        var events = notices.Labels.ToArray();
        if (!events.Take(2).All(x=>x.StartsWith("build-box: ")) || !events.Skip(2).All(x=>x.StartsWith("Studio: ")) ||
            events[4]!="Studio: Motor conectado" || events[5]!=events[2] || events[6]!=events[3] || !events[7].Contains("Actualiza KoeCode"))
            throw new Exception("Unexpected live region sequence");
        await Button(notices.Labels.Last(), false, box.left);
        await Button("Actualizar", true);
        await Task.Delay(350);
        await Check("!document.querySelector('.koe-connection-flyout') && koeScreen.platform.browsed.join() === 'https://koecode.ai/#download'");
    }

    const string WorkLayout = @"Array.from(document.querySelectorAll(
        '.koe-avatar-target,.koe-session-title-part,.koe-session-title-name,.koe-band-engine-name,.koe-session-folder,.koe-chat-list,.koe-panel,.xterm-screen'
    ), el => {
        const {x,y,width,height} = el.getBoundingClientRect();
        return [el.className,x,y,height,el.matches('.koe-session-folder') ? el.textContent : width]
    })";

    async Task Ring(string phase, bool spin = false) {
        await Check(@"(()=>{
            const a = document.querySelector('.koe-session-avatar');
            const moving = ['connecting','reconnecting'].includes(a.dataset.phase);
            return a.dataset.phase === '"+phase+@"' &&
              !!document.querySelector('button.koe-avatar-target') === (a.dataset.phase !== 'connected') &&
              (a.dataset.phase !== 'failed' || a.dataset.color === 'red') &&
              moving === !!a.querySelector('[stroke-dasharray]') &&
              getComputedStyle(a.querySelector(':scope > svg')).animationName === '"+(spin?"koe-avatar-spin":"none")+@"'
        })()");
    }

    async Task PointerClick(string selector) {
        var point = json.Deserialize<double[]>(await Js("((r)=>[r.x+r.width/2,r.y+r.height/2])(document.querySelector('"+selector+"').getBoundingClientRect())"));
        foreach (var type in new[] {"mousePressed","mouseReleased"})
            await Web.CallDevToolsProtocolMethodAsync("Input.dispatchMouseEvent", json.Serialize(new {
                type, x=point[0], y=point[1], button="left", clickCount=1
            }));
        await Task.Delay(250);
    }

    async Task Escape() {
        foreach (var type in new[] {"rawKeyDown","keyUp"})
            await Web.CallDevToolsProtocolMethodAsync("Input.dispatchKeyEvent", json.Serialize(new {
                type, key="Escape", code="Escape", windowsVirtualKeyCode=27
            }));
        await Task.Delay(250);
    }

    async Task Destinations() {
        foreach (var repair in new[] {false,true}) {
            await Scene("failed","light");
            if (repair) await Step("repairOther");
            var selector = "[data-engine-id="+await Js("koeScreen.world.remote.engineId")+"] [data-action=explain-engine]";
            var label = json.Deserialize<string>(await Js("document.querySelector('"+selector+"').ariaLabel"));
            if (!label.StartsWith("build-box: Sin conexión")) throw new Exception(label);
            await Button(label,true);
            await Task.Delay(350);
            await Button(repair?"Volver a emparejar":"Detalles del motor",true);
            await Task.Delay(500);
            if (repair) await Check(@"(()=>{
                const values=Array.from(document.querySelectorAll('[role=dialog] input'), n=>n.value);
                const {hosts,port}=koeScreen.world.remote;
                return values.includes(hosts[0]) && values.includes(String(port))
            })()");
            else await Check("document.querySelector('.koe-engine-page').dataset.engineId === koeScreen.world.remote.engineId");
        }
        await Scene("queued","light");
        await Step("recoverOther");
        await Check("!koeScreen.remote.sessionSends.length && !koeScreen.engine.sessionSends.length");
        await Step("recover");
        await Check("!koeScreen.remote.sessionSends.length && koeScreen.engine.sessionSends.length === 1 && koeScreen.engine.sessionSends[0].text === 'Repite las pruebas de sincronización.'");
    }

    async Task Settings() {
        Directory.CreateDirectory("webview2-settings");
        var scenes = json.Deserialize<string[]>(File.ReadAllText("connection-settings.json"));
        foreach (var lang in new[] {"es","en"}) foreach (var theme in new[] {"light","dark"}) foreach (var scene in scenes) {
            await Scene(scene,theme,lang);
            using (var file = File.Create("webview2-settings/"+scene+"-"+theme+"-"+lang+".png"))
                await Web.CapturePreviewAsync(CoreWebView2CapturePreviewImageFormat.Png,file);
            if (scene=="settings-engine-remote") {
                await Check("!!document.querySelector('[data-path]')");
                var selector = ".koe-engine-advanced [aria-expanded=false]";
                await Button(json.Deserialize<string>(await Js("document.querySelector('"+selector+"').innerText.trim()")));
                await PointerClick(selector);
                await Check("!!document.querySelector('.koe-engine-advanced [aria-expanded=true]')");
            }
            if (scene=="link-device") {
                await Check("!!document.querySelector('.koe-link-device-pin')");
            }
            if (scene=="link-device-pin-off")
                await Button(json.Deserialize<string>(await Js("document.querySelector('[data-action=copy-code]').innerText.trim()")));
            if (scene=="settings-devices")
                await Check("!document.querySelector('[data-setting=remote-access], [data-setting=local-network]')");
        }
    }

    async Task CaptureScenes() {
        await Web.CallDevToolsProtocolMethodAsync("Emulation.setEmulatedMedia",
            json.Serialize(new { features = new[] {new {name="prefers-reduced-motion", value="no-preference"}} }));
        Directory.CreateDirectory("webview2-shots");
        await Scene("live","light");
        var scenes = json.Deserialize<string[]>(await Js("koeScreens.filter(s=>s.startsWith('connection-')).map(s=>s.slice(11))"));
        if (scenes.Length < 15) throw new Exception("Missing scenes");
        foreach (var theme in new[] {"light","dark"}) foreach (var scene in scenes) {
            await Scene(scene,theme);
            if (scene=="connecting") {
                await Ring("connecting",true);
                var label = json.Deserialize<string>(await Js("document.querySelector('.koe-avatar-target').ariaLabel"));
                if (!label.EndsWith(": Conectando con el motor")) throw new Exception(label);
                await Button(label, false, int.Parse(await Js("Math.round(document.querySelector('.koe-avatar-target').getBoundingClientRect().left)")));
            }
            if (scene=="open" || scene=="changed" || scene=="startup") await Check("!!document.querySelector('.koe-connection-flyout')");
            if (scene=="list") await Button("Reintentar");
            using (var file = File.Create("webview2-shots/connection-"+scene+"-"+theme+".png"))
                await Web.CapturePreviewAsync(CoreWebView2CapturePreviewImageFormat.Png,file);
        }
    }
}
