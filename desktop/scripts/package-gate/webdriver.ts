/**
 * The package gate's hands on the packaged app (scripts/package-gate.sh): a small WebDriver client that talks to
 * tauri-driver in the gate's container, which opens the app as WebKitWebDriver's browser and drives its webview.
 * It only reads and presses what a person sees: the quit question is asked with Ctrl+Q through the webview.
 *
 *   node scripts/package-gate/webdriver.ts <driver URL> <state file> <command> [<argument>...]
 *
 *   open <application> [<arg>...]   starts the app (a new WebDriver session; its id goes to the state file) and
 *                                    goes through the welcome of a first launch when it shows
 *   connected                        waits until the sidebar says the own engine is connected; prints its state
 *   session <project> <name>         opens the project and waits until the own engine's group has a session row with that name
 *   quit-dialog [<answer>]           Ctrl+Q, waits for the quit question and prints its choices (primary and data-choice), one
 *                                    per line; then answers it: cancel (default), quit or quit_and_stop_sessions
 *   settings <category>              Ctrl+, and the category in Settings' sidebar (general, help…)
 *   sessions                         back from Settings to the sessions
 *   wait <selector> [<attribute>]    waits until an element matches and prints its text (or that attribute)
 *   click <selector>                 waits until an element matches and is enabled, and clicks it
 *   gone <selector>                  waits until no element matches
 *   count <selector>                 prints how many elements match, without waiting
 *   close                            ends the WebDriver session: WebKitWebDriver closes the app if it still runs
 *
 * Every wait gives up after KOE_WEBDRIVER_TIMEOUT seconds (default 60) with exit code 1 and what the window shows.
 * The selectors are the window's own attributes, never its texts: the gate does not depend on the language.
 */
import { readFileSync, rmSync, writeFileSync } from "node:fs";

const ELEMENT = "element-6066-11e4-a52e-4f735466cecf";
const OWN_GROUP = '.koe-engine-group[data-engine-id="own"]';
const TIMEOUT_MS = Number(process.env["KOE_WEBDRIVER_TIMEOUT"] ?? "60") * 1000;

interface WebDriverError {
  readonly error: string;
  readonly message: string;
}

class Driver {
  readonly url: string;
  session: string;

  constructor(url: string, session: string) {
    this.url = url.replace(/\/$/, "");
    this.session = session;
  }

  async call(method: string, path: string, body?: unknown): Promise<unknown> {
    const init: RequestInit = { method, headers: { "Content-Type": "application/json" } };
    if (body !== undefined) init.body = JSON.stringify(body);
    const response = await fetch(`${this.url}${path}`, init);
    const json = (await response.json()) as { value: unknown };
    const value = json.value as Partial<WebDriverError> | null;
    if (!response.ok || (value !== null && typeof value === "object" && typeof value.error === "string")) {
      throw new Error(`${method} ${path}: ${value?.error ?? response.status}: ${value?.message ?? ""}`);
    }
    return json.value;
  }

  /** Runs a function body in the window and returns what it returns. */
  run<T>(script: string, ...args: unknown[]): Promise<T> {
    return this.call("POST", `/session/${this.session}/execute/sync`, { script, args }) as Promise<T>;
  }

  /** Clicks the first element of the selector, as a pointer would. */
  async click(selector: string): Promise<void> {
    const found = (await this.call("POST", `/session/${this.session}/element`, { using: "css selector", value: selector })) as Record<string, string>;
    const id = found[ELEMENT];
    if (id === undefined) throw new Error(`no element for ${selector}`);
    await this.call("POST", `/session/${this.session}/element/${id}/click`, {});
  }

  // Send shortcuts directly. Clicking the body first activates whatever is at the window centre.
  /** Presses keys together (WebDriver's codes: \uE009 is Control) and lets them go in the reverse order. */
  async chord(...keys: string[]): Promise<void> {
    const actions = [...keys.map((value) => ({ type: "keyDown", value })), ...[...keys].reverse().map((value) => ({ type: "keyUp", value }))];
    await this.call("POST", `/session/${this.session}/actions`, { actions: [{ type: "key", id: "keyboard", actions }] });
    await this.call("DELETE", `/session/${this.session}/actions`);
  }

  /** What the window shows, short: for the message of a wait that gave up. */
  async seen(): Promise<string> {
    try {
      return await this.run<string>("return document.body.innerText.replace(/\\s+/g, ' ').slice(0, 400);");
    } catch (error) {
      return `(the window cannot be read: ${String(error)})`;
    }
  }

  /** Polls the script until it returns something that is not null, or gives up after the timeout. */
  async until<T>(what: string, script: string, ...args: unknown[]): Promise<T> {
    const end = Date.now() + TIMEOUT_MS;
    let last: unknown;
    for (;;) {
      try {
        const value = await this.run<T | null>(script, ...args);
        if (value !== null && value !== undefined) return value;
      } catch (error) {
        // The page may still be loading: the next round tries again.
        last = error;
      }
      if (Date.now() > end) {
        throw new Error(`gave up waiting for ${what} after ${TIMEOUT_MS / 1000} s${last === undefined ? "" : ` (${String(last)})`}; the window shows: ${await this.seen()}`);
      }
      await new Promise((resolve) => setTimeout(resolve, 500));
    }
  }
}

/** The welcome of a first launch: Start, Next while there are steps, Finish; until the window is there. */
async function throughWelcome(driver: Driver): Promise<void> {
  const end = Date.now() + TIMEOUT_MS;
  for (;;) {
    const next = await driver.until<string>(
      "the window or the welcome",
      `if (document.querySelector(".koe-window")) return "window";
       for (const action of ["finish", "next", "start"]) {
         const button = document.querySelector('.koe-welcome [data-action="' + action + '"]');
         if (button && !button.disabled) return action;
       }
       return null;`,
    );
    if (next === "window") return;
    if (Date.now() > end) throw new Error(`the welcome does not let the window open; it shows: ${await driver.seen()}`);
    await driver.click(`.koe-welcome [data-action="${next}"]`);
  }
}

/** Waits until an element matches the selector; its text (whitespace folded) or the attribute's value. */
function waitFor(driver: Driver, selector: string, attribute?: string): Promise<string> {
  return driver.until<string>(
    selector,
    `const e = document.querySelector(arguments[0]);
     if (!e) return null;
     return arguments[1] ? e.getAttribute(arguments[1]) : e.textContent.replace(/\\s+/g, " ").trim();`,
    selector,
    attribute ?? "",
  );
}

async function main(argv: readonly string[]): Promise<void> {
  const [url, stateFile, command, ...args] = argv;
  if (url === undefined || stateFile === undefined || command === undefined) {
    throw new Error("usage: webdriver.ts <driver URL> <state file> <command> [<argument>...]");
  }

  if (command === "open") {
    const [application, ...appArgs] = args;
    if (application === undefined) throw new Error("open needs the application's path");
    const driver = new Driver(url, "");
    const created = (await driver.call("POST", "/session", {
      capabilities: { alwaysMatch: { "tauri:options": { application, args: appArgs } } },
    })) as { sessionId: string };
    driver.session = created.sessionId;
    writeFileSync(stateFile, `${driver.session}\n`);
    await throughWelcome(driver);
    console.log(`open: ${application} (WebDriver session ${driver.session})`);
    return;
  }

  const driver = new Driver(url, readFileSync(stateFile, "utf8").trim());
  switch (command) {
    case "connected": {
      const status = await driver.until<string>(
        "the own engine connected",
        // The group carries its state: its header (and its state in words) is only drawn with two engines or more.
        `const g = document.querySelector('${OWN_GROUP}');
         return g && g.dataset.status === "connected" ? g.dataset.status : null;`,
      );
      console.log(`own engine: ${status}`);
      return;
    }
    case "session": {
      const [project, name] = args;
      if (!project || !name) throw new Error("session needs a project ID and a session name");
      const card = `${OWN_GROUP} .koe-project-row[data-project-id="${project}"]`;
      await waitFor(driver, card);
      await driver.click(card);
      await waitFor(driver, `${OWN_GROUP} [data-list="project"][data-project-id="${project}"]`);
      const row = await driver.until<string>(
        `a session row named ${name} under the own engine`,
        `for (const row of document.querySelectorAll('${OWN_GROUP} .koe-session-row')) {
           const n = row.querySelector(".koe-session-name");
           if (n && n.textContent === arguments[0]) return row.dataset.ref;
         }
         return null;`,
        name,
      );
      console.log(`session row: ${name} (${row}) under the own engine`);
      return;
    }
    case "quit-dialog": {
      const answer = args[0] ?? "cancel";
      if (!["cancel", "quit", "quit_and_stop_sessions"].includes(answer)) throw new Error(`no answer ${answer}`);
      await driver.chord("\uE009", "q");
      const choices = await driver.until<string[]>(
        "the quit question",
        `const d = document.querySelector('[role="alertdialog"]');
         if (!d || !d.querySelector(".koe-ui-dialog-cancel:enabled")) return null;
         const choices = [...d.querySelectorAll("[data-choice]:enabled")].map((b) => b.dataset.choice);
         if (d.querySelector(".koe-ui-dialog-primary:enabled")) choices.unshift("quit");
         return choices;`,
      );
      for (const choice of choices) console.log(choice);
      if (answer === "cancel") {
        await driver.click('[role="alertdialog"] .koe-ui-dialog-cancel');
      } else {
        if (!choices.includes(answer)) throw new Error(`missing quit choice ${answer}`);
        const button = answer === "quit" ? ".koe-ui-dialog-primary" : `[data-choice="${answer}"]`;
        try {
          await driver.click(`[role="alertdialog"] ${button}`);
        } catch (error) {
          // The app may be gone before WebKitWebDriver answers the click: the gate looks at its process.
          console.error(`(the click's answer: ${error instanceof Error ? error.message : String(error)})`);
        }
      }
      return;
    }
    case "settings": {
      const [category] = args;
      if (category === undefined) throw new Error("settings needs a category");
      await driver.chord("\uE009", ",");
      await waitFor(driver, `[data-settings-sidebar] [data-category="${category}"]`);
      await driver.click(`[data-settings-sidebar] [data-category="${category}"]`);
      await waitFor(driver, `main.koe-window-settings[data-category="${category}"]`);
      console.log(`settings: ${category}`);
      return;
    }
    case "sessions": {
      // Back from the engine page to Engines, then out of Settings.
      const back = '[data-screen="settings"] [data-action="back"]';
      await driver.click(back);
      await waitFor(driver, '[data-engines="list"]');
      await driver.click(back);
      await waitFor(driver, ".koe-sidebar-groups");
      return;
    }
    case "wait": {
      const [selector, attribute] = args;
      if (selector === undefined) throw new Error("wait needs a selector");
      console.log(await waitFor(driver, selector, attribute));
      return;
    }
    case "click": {
      const [selector] = args;
      if (selector === undefined) throw new Error("click needs a selector");
      await driver.until(
        `${selector} enabled`,
        `const e = document.querySelector(arguments[0]); return e && !e.disabled ? true : null;`,
        selector,
      );
      await driver.click(selector);
      return;
    }
    case "gone": {
      const [selector] = args;
      if (selector === undefined) throw new Error("gone needs a selector");
      await driver.until(`no ${selector}`, `return document.querySelector(arguments[0]) ? null : true;`, selector);
      return;
    }
    case "count": {
      const [selector] = args;
      if (selector === undefined) throw new Error("count needs a selector");
      console.log(await driver.run<number>(`return document.querySelectorAll(arguments[0]).length;`, selector));
      return;
    }
    case "close": {
      try {
        await driver.call("DELETE", `/session/${driver.session}`);
      } finally {
        rmSync(stateFile, { force: true });
      }
      return;
    }
    default:
      throw new Error(`no command ${command}`);
  }
}

main(process.argv.slice(2)).catch((error: unknown) => {
  console.error(`webdriver: ${error instanceof Error ? error.message : String(error)}`);
  process.exit(1);
});
