// Drives the web app in a real browser and records it. Run by
// scripts/dev/record-demo.sh, which turns the frames into GIFs.
//
//   record.mjs COOKIE PROJECT_ID OUT_DIR tickets|schedule
import { mkdirSync, writeFileSync } from "node:fs";

const [, , cookie, project, out, part] = process.argv;
const base = process.env.APP_URL;
const devtools = process.env.DEVTOOLS_URL;
const size = { width: 1080, height: 700 };
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const tab = await (await fetch(`${devtools}/json/new?about:blank`, { method: "PUT" })).json();
const socket = new WebSocket(tab.webSocketDebuggerUrl);
await new Promise((r) => (socket.onopen = r));
const waiting = new Map();
let last = 0;
const send = (method, params = {}) =>
  new Promise((resolve, reject) => {
    waiting.set(++last, { resolve, reject });
    socket.send(JSON.stringify({ id: last, method, params }));
  });

// --- the recording: frames with how long each is shown ---
let film; // { dir, frames: [{ file, at }], clock, real, speed }
const tick = () => {
  const now = performance.now();
  film.clock += (now - film.real) / film.speed;
  film.real = now;
  return film.clock;
};
/** Waiting for an agent is shown this many times faster than it was. */
const faster = (n) => {
  tick();
  film.speed = n;
};
socket.onmessage = ({ data }) => {
  const m = JSON.parse(data);
  if (m.id) {
    const w = waiting.get(m.id);
    waiting.delete(m.id);
    return m.error ? w.reject(new Error(m.error.message)) : w.resolve(m.result);
  }
  if (m.method === "Page.screencastFrame") {
    void send("Page.screencastFrameAck", { sessionId: m.params.sessionId });
    if (!film) return;
    const file = `${String(film.frames.length).padStart(5, "0")}.png`;
    writeFileSync(`${film.dir}/${file}`, Buffer.from(m.params.data, "base64"));
    film.frames.push({ file, at: tick() });
  }
};
async function record(name, path, scene) {
  await go(path);
  film = { dir: `${out}/${name}`, frames: [], clock: 0, real: performance.now(), speed: 1 };
  mkdirSync(film.dir, { recursive: true });
  await send("Page.startScreencast", { format: "png", maxWidth: size.width, maxHeight: size.height });
  await scene();
  await sleep(300);
  const end = tick();
  await send("Page.stopScreencast");
  const { dir, frames } = film;
  film = undefined;
  const list = frames.map((f, i) => {
    const next = i + 1 < frames.length ? frames[i + 1].at : end;
    return `file '${f.file}'\nduration ${(Math.max(next - f.at, 1) / 1000).toFixed(3)}`;
  });
  list.push(`file '${frames.at(-1).file}'`); // ffmpeg needs the last one twice to keep its duration
  writeFileSync(`${dir}/frames.txt`, list.join("\n") + "\n");
  console.log(`${name}: ${frames.length} frames, ${(end / 1000).toFixed(1)} s`);
}

// --- the page ---
await send("Page.enable");
await send("Runtime.enable");
await send("Emulation.setDeviceMetricsOverride", { ...size, deviceScaleFactor: 1, mobile: false });
await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: "light" }] });
await send("Emulation.setTimezoneOverride", { timezoneId: "Europe/London" });
await send("Network.setCookie", { name: "__Host-session", value: cookie, url: base, secure: true, path: "/" });
// A pointer and a caption, which a screencast has no other way to show. The
// line that names the engine is hidden: it says "fake" for the scripted one.
await send("Page.addScriptToEvaluateOnNewDocument", {
  source: `addEventListener("DOMContentLoaded", () => {
    const make = (css) => { const e = document.createElement("div"); e.style.cssText = "position:fixed;pointer-events:none;z-index:99999;" + css; document.body.append(e); return e; };
    const pointer = make("left:0;top:0;width:22px;height:22px;transition:transform .45s ease-in-out;transform:translate(540px,420px)");
    pointer.innerHTML = '<svg viewBox="0 0 22 22" width="22" height="22"><path d="M3 2l15 9-7 1.500-3.500 6.500z" fill="#1c1420" stroke="#fff" stroke-width="1.500"/></svg>';
    const caption = make("left:50%;bottom:18px;transform:translateX(-50%);background:#1c1420;color:#fff;padding:9px 18px;border-radius:999px;font:600 17px system-ui,sans-serif;white-space:nowrap;display:none");
    const style = document.createElement("style"); style.textContent = ".run-facts{display:none!important}"; document.head.append(style);
    window.demo = {
      point: (x, y) => (pointer.style.transform = "translate(" + (x - 3) + "px," + (y - 2) + "px)"),
      press: () => pointer.animate([{ scale: 1 }, { scale: 0.7 }, { scale: 1 }], 220),
      say: (text) => { caption.textContent = text; caption.style.display = text ? "" : "none"; },
    };
  })`,
});
const page = async (expression) => {
  const r = await send("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true });
  if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? expression);
  return r.result.value;
};
async function until(expression, what = expression, seconds = 60) {
  for (let i = 0; i < seconds * 10; i++) {
    if (await page(expression).catch(() => false)) return;
    await sleep(100);
  }
  throw new Error(`never happened: ${what}`);
}
async function go(path) {
  await send("Page.navigate", { url: base + path });
  await until(`document.readyState === "complete" && !!window.demo && !!document.querySelector("h1")`, path);
  await sleep(900);
}
const say = (text) => page(`demo.say(${JSON.stringify(text)})`);
/** JavaScript for the first visible element that matches and contains the text. */
const el = (selector, text = "") =>
  `[...document.querySelectorAll(${JSON.stringify(selector)})].find((e) => e.textContent.includes(${JSON.stringify(text)}) && e.getClientRects().length)`;
const see = (selector, text, seconds) => until(`!!${el(selector, text)}`, `${selector} "${text ?? ""}"`, seconds);
async function show(selector, text, block = "center") {
  await see(selector, text);
  await page(`${el(selector, text)}.scrollIntoView({ behavior: "smooth", block: "${block}" })`);
  await sleep(700);
}
async function click(selector, text) {
  await see(selector, text);
  await page(`(() => { const r = ${el(selector, text)}.getBoundingClientRect(); if (r.top < 70 || r.bottom > innerHeight - 70) ${el(selector, text)}.scrollIntoView({ behavior: "smooth", block: "center" }); })()`);
  await sleep(600);
  const { x, y } = await page(`(() => { const r = ${el(selector, text)}.getBoundingClientRect(); return { x: r.x + Math.min(r.width / 2, 120), y: r.y + r.height / 2 }; })()`);
  await page(`demo.point(${x}, ${y})`);
  await sleep(550);
  await page("demo.press()");
  await send("Input.dispatchMouseEvent", { type: "mousePressed", x, y, button: "left", clickCount: 1 });
  await send("Input.dispatchMouseEvent", { type: "mouseReleased", x, y, button: "left", clickCount: 1 });
  await sleep(350);
}
async function type(text) {
  for (const part of text.match(/.{1,3}/gs)) {
    await send("Input.insertText", { text: part });
    await sleep(35);
  }
  await sleep(500);
}

// --- the scenes ---
const home = `/projects/${project}`;
let ticket;

if (part === "tickets") {
  await record("ticket", home, async () => {
    await say("1. Say what you want, in your own words");
    await click("textarea");
    await type("Customers keep emailing me to ask whether their order is ready. Let them check it themselves.");
    await click("button", "Create ticket");
    await until(`location.pathname.startsWith("/tickets/") || !!${el("a[href^='/tickets/']", "#1")}`);
    if (!(await page(`location.pathname.startsWith("/tickets/")`))) await click("a[href^='/tickets/']", "#1");
    ticket = await page("location.pathname");
    await say("The manager writes it up as a story");
    faster(3);
    await see(".gate button", "Approve");
    faster(1);
    await say("2. You approve the story, or send it back");
    await show(".gate");
    await sleep(2200);
    await click(".gate .btn-primary");
    await say("The planner splits it into tasks");
    faster(3);
    await see(".plan-tasks");
    faster(1);
    await say("3. You approve the plan");
    await show(".gate");
    await sleep(2400);
    await click(".gate .btn-primary");
    await say("Agents build, review and merge each task");
    await page(`scrollTo({ top: 0, behavior: "smooth" })`);
    await see(".now-run", "T1");
    await sleep(1200);
    faster(4);
    await until(`document.querySelectorAll(".now-run").length >= 2 && !document.querySelector(".now-runs").textContent.includes("queued")`, "two agents at once");
    faster(1);
    await say("Tasks that don't depend on each other run at once");
    await sleep(2500);
  });

  await record("watch", `${ticket}`, async () => {
    await say("Watch an agent while it works");
    await click(".now-run", "T2");
    await see(".run-detail");
    await show(".run-detail", "", "start");
    await until(`document.body.textContent.includes("ready for review")`, "the builder's last message", 40);
    await sleep(1200);
    const latest = () => page(`document.querySelector(".task-run:last-child").scrollIntoView({ behavior: "smooth", block: "center" })`);
    faster(3);
    await until(`document.querySelectorAll(".task-run").length >= 2`, "the review", 40);
    faster(1);
    await say("Then a second agent reviews the work, and a third checks its security");
    await latest();
    await until(`document.querySelectorAll(".task-run").length >= 3`, "the security check", 40);
    await sleep(500);
    await latest();
    await sleep(2500);
  });

  await go(ticket);
  await see(".gate .btn-primary", "", 90);
  await record("result", ticket, async () => {
    await say("An agent tried every acceptance test first");
    await show(".gate");
    await click(".check-passed summary");
    await sleep(2200);
    await say("Accept it, and it is done");
    await click(".gate .btn-primary");
    await see(".now-success");
    await page(`scrollTo({ top: 0, behavior: "smooth" })`);
    await sleep(1500);
    await say("Open any file the team made");
    await click(".now-success button, .now-success a", "status.html");
    await sleep(2400);
    await click("aside.artifact-panel button.icon-btn");
    await say("Take the code with you: Git, or a zip");
    await click("a.sidebar-link", "Code");
    await sleep(2600);
  });
} else {
  await record("schedule", home, async () => {
    await say("Have it done at set times");
    await click("label.choice", "On a schedule");
    await click("label.choice", "Brief me");
    await click("textarea");
    await type("What was finished yesterday, and what is waiting for me.");
    await say("Pick the days and times");
    await click("label.choice-day", "Fri");
    await sleep(1500);
    await click("button.btn-primary", "Create schedule");
    await say("It runs by itself from now on");
    await click("nav a", "What was finished");
    await sleep(2800);
  });
}
await fetch(`${devtools}/json/close/${tab.id}`);
socket.close();
