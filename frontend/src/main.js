// Drag-to-install window.
//
// Inside the app, Wails exposes the Go backend as window.go.main.App and its
// runtime as window.runtime. In a plain browser (npm run dev) neither exists,
// so the page runs as a mockup with sample data and a simulated install.

const backend = window.go?.main?.App;
const wails = window.runtime;
const isApp = Boolean(backend);

const $ = (id) => document.getElementById(id);
const root = document.documentElement;
const win = $("window");
const icon = $("app-icon");
const chooseTile = $("choose-tile");
const target = $("drop-target");
const layer = $("cursors");
const hint = $("hint");
const notice = $("notice");
const installBtn = $("install-btn");
const progressBar = $("progress-bar");
const programRow = $("program-row");
const programSelect = $("program-select");

const RING = 163.4; // circumference of the progress ring (2πr, r = 26)
const FALLBACK_ICON = "/app.svg";
const HINT_EMPTY = "Drop an AppImage or app archive on this window, or choose one";

const MOCK_VIEW = {
  ready: true,
  name: "Stratus",
  version: "2.4.1",
  size: "118 MB",
  arch: "x86_64",
  icon: "/sample-app.svg",
  file: "Stratus-2.4.1-x86_64.AppImage",
  appsDir: "~/Applications",
  installed: false,
  installedVersion: "",
  isInstalledCopy: false,
  fuseMissing: "",
};

// An archive where Nimbus can't tell which program starts the app.
const MOCK_ARCHIVE_VIEW = {
  ...MOCK_VIEW,
  kind: "archive",
  file: "stratus-2.4.1-linux-x64.tar.gz",
  size: "96 MB",
  program: "bin/stratus-launcher",
  programs: ["bin/stratus-launcher", "run.sh", "bin/stratus-cli"],
  ambiguous: true,
};

if (isApp) {
  root.classList.add("app");
  $("mock-toolbar").remove();
}

// ---------- Theme ----------
const media = matchMedia("(prefers-color-scheme: dark)");
root.classList.toggle("dark", media.matches);
media.addEventListener("change", (e) => root.classList.toggle("dark", e.matches));

// ---------- Cursor companions ----------
// home: resting spot as a fraction of the window. lines: what each says per state.
const CURSORS = [
  { name: "mochi", color: "#f0544f", home: [0.5, 0.17], lines: { drag: "this way!", over: "drop it!", done: "yay!" } },
  { name: "pixel", color: "#7c5cff", home: [0.47, 0.67], lines: { drag: "keep going", over: "now!", done: "nice one" } },
  { name: "juno", color: "#10b3a3", home: [0.9, 0.2], lines: { drag: "over here", over: "perfect", done: "installed" } },
  { name: "kit", color: "#f59e0b", home: [0.08, 0.22], lines: { drag: "go go go", over: "let go!", done: "woo!" } },
  { name: "nova", color: "#3b82f6", home: [0.92, 0.66], lines: { drag: "almost…", over: "yes!", done: "🎉" } },
  { name: "bean", color: "#ec4899", home: [0.07, 0.66], lines: { drag: "wheee", over: "do it", done: "done!" } },
];

const ARROW_ANGLE = -117; // direction the unrotated cursor tip points, in degrees

const cursors = CURSORS.map((c, i) => {
  const pos = document.createElement("div");
  pos.className = "absolute top-0 left-0 transition-transform duration-700 ease-out-soft";
  pos.innerHTML = `
    <div class="animate-drift" style="animation-delay:${-i * 1.3}s; animation-duration:${6 + (i % 3)}s">
      <div class="hopper">
        <svg class="cursor-arrow size-[22px]" viewBox="0 0 22 24">
          <path d="M2 2v17l4.5-4.5 3 7 3-1.3-2.9-6.8H16z" fill="${c.color}" stroke="white" stroke-width="1.6" stroke-linejoin="round"/>
        </svg>
        <span class="tag absolute top-[18px] left-[14px] rounded-full px-2 py-[3px] text-[10.5px] font-semibold whitespace-nowrap text-white transition-all duration-300"
              style="background:${c.color}">${c.name}</span>
      </div>
    </div>`;
  layer.appendChild(pos);
  return {
    ...c,
    pos,
    arrow: pos.querySelector(".cursor-arrow"),
    tag: pos.querySelector(".tag"),
    hopper: pos.querySelector(".hopper"),
    x: 0,
    y: 0,
  };
});

const winRect = () => win.getBoundingClientRect();

function centerOf(el) {
  const w = winRect();
  const r = el.getBoundingClientRect();
  return { x: r.left - w.left + r.width / 2, y: r.top - w.top + r.height / 2 };
}

function moveCursor(c, x, y) {
  c.x = x;
  c.y = y;
  c.pos.style.transform = `translate(${x}px, ${y}px)`;
}

function aimCursor(c, px, py) {
  const deg = (Math.atan2(py - c.y, px - c.x) * 180) / Math.PI;
  c.arrow.style.transform = `rotate(${deg - ARROW_ANGLE}deg)`;
}

function say(c, text) {
  if (c.tag.textContent !== text) c.tag.textContent = text;
}

function restCursors() {
  const w = winRect();
  const anchor = centerOf(view?.ready ? icon : chooseTile);
  for (const c of cursors) {
    moveCursor(c, c.home[0] * w.width, c.home[1] * w.height);
    aimCursor(c, anchor.x, anchor.y);
    say(c, c.name);
  }
}

// Gather around the drop target in a loose ring, leaving the label below it
// clear and keeping name tags inside the window.
const GATHER_ANGLES = [-160, -120, -60, -15, 25, 155];

function gatherCursors(radius = 120) {
  const t = centerOf(target);
  const w = winRect();
  cursors.forEach((c, i) => {
    const a = GATHER_ANGLES[i % GATHER_ANGLES.length] * (Math.PI / 180);
    const x = t.x + Math.cos(a) * radius * 1.1;
    const y = t.y + Math.sin(a) * radius * 0.85;
    moveCursor(c, Math.min(Math.max(x, 16), w.width - 84), Math.min(Math.max(y, 16), w.height - 110));
  });
}

function aimAll(px, py) {
  for (const c of cursors) aimCursor(c, px, py);
}

function celebrate() {
  for (const [i, c] of cursors.entries()) {
    say(c, c.lines.done);
    c.hopper.classList.remove("animate-hop");
    void c.hopper.offsetWidth;
    c.hopper.style.animationDelay = `${i * 60}ms`;
    c.hopper.classList.add("animate-hop");
  }
}

// ---------- State & rendering ----------
let state = "empty"; // empty | error | idle | installing | done
let view = null;

function setState(next) {
  state = next;
  win.dataset.state = next;
  installBtn.disabled = next === "installing" || next === "done";
  $("apps-btn").disabled = next === "installing";
}

const esc = (s) => String(s).replace(/[&<>"']/g, (ch) => `&#${ch.charCodeAt(0)};`);

function setHint(html, { error = false } = {}) {
  hint.innerHTML = html;
  hint.classList.toggle("!text-[#b4532a]", error);
  hint.classList.toggle("dark:!text-[#f0a07a]", error);
}

function setNotice(text) {
  notice.textContent = text || "";
  notice.classList.toggle("hidden", !text);
}

function showPrograms(v) {
  const show = Boolean(v.ready && v.ambiguous && v.programs?.length > 1);
  programRow.classList.toggle("hidden", !show);
  programRow.classList.toggle("flex", show);
  if (!show) return;
  programSelect.replaceChildren(
    ...v.programs.map((p) => {
      const o = document.createElement("option");
      o.value = o.textContent = p;
      o.selected = p === v.program;
      return o;
    }),
  );
  programSelect.title = v.program;
}

programSelect.addEventListener("change", async () => {
  if (state !== "idle") return;
  const p = programSelect.value;
  render(isApp ? await backend.SetProgram(p) : { ...view, program: p });
});

function render(v) {
  view = v;
  showPrograms(v);
  $("apps-dir").textContent = v.appsDir || "~/Applications";
  progressBar.style.strokeDashoffset = String(RING);
  icon.dataset.lifted = "false";
  for (const c of cursors) c.hopper.classList.remove("animate-hop");

  if (!v.ready) {
    setState(v.error ? "error" : "empty");
    $("app-name").textContent = v.error ? v.file || "Unsupported file" : "No app";
    $("app-meta").innerHTML = "&nbsp;";
    setHint(esc(v.error || HINT_EMPTY), { error: Boolean(v.error) });
    setNotice(v.error ? "Choose a different file, or drop one on this window." : "");
    installBtn.textContent = "Choose file…";
    restCursors();
    return;
  }

  setState("idle");
  const iconSrc = v.icon || FALLBACK_ICON;
  for (const id of ["app-img", "installed-icon"]) $(id).src = iconSrc;
  document.title = `Install ${v.name}`;
  $("app-name").textContent = v.name;
  $("app-name").title = v.file;
  $("app-meta").textContent = [v.version, v.size].filter(Boolean).join(" · ");
  icon.setAttribute("aria-label", `Drag ${v.name} to Applications to install`);
  $("done-title").textContent = `${v.name} is installed`;
  $("done-sub").textContent = "You'll find it in your app menu.";
  $("open-btn").textContent = v.name.length <= 14 ? `Open ${v.name}` : "Open";

  if (v.isInstalledCopy) {
    setHint(`<span class="font-semibold text-ink/80 dark:text-ink-dark/80">${esc(v.name)}</span> is already installed`);
    installBtn.textContent = "Repair menu entry";
  } else if (v.ambiguous) {
    setHint(`Check which program starts <span class="font-semibold text-ink/80 dark:text-ink-dark/80">${esc(v.name)}</span>, then drag it into Applications`);
    installBtn.textContent = v.installed ? "Replace instead" : "Install instead";
  } else {
    setHint(`Drag <span class="font-semibold text-ink/80 dark:text-ink-dark/80">${esc(v.name)}</span> into Applications to install`);
    installBtn.textContent = v.installed ? "Replace instead" : "Install instead";
  }

  if (v.fuseMissing === "libfuse2") {
    setNotice("This app needs libfuse2 to run. On Ubuntu: sudo apt install libfuse2t64");
  } else if (v.fuseMissing) {
    setNotice("FUSE isn't installed, so this app may not start. Install the fuse3 package.");
  } else if (v.archNote) {
    setNotice(v.archNote);
  } else if (v.installed && !v.isInstalledCopy) {
    setNotice(v.installedVersion ? `Version ${v.installedVersion} is installed. Installing replaces it.` : "Already installed. Installing replaces it.");
  } else {
    setNotice("");
  }
  restCursors();
}

// ---------- Drag to install ----------
let drag = null;

function isOverTarget(x, y) {
  const r = target.getBoundingClientRect();
  const pad = 24; // forgiving hit area
  return x > r.left - pad && x < r.right + pad && y > r.top - pad && y < r.bottom + pad;
}

function makeGhost() {
  const r = icon.getBoundingClientRect();
  const ghost = $("app-img").cloneNode();
  ghost.removeAttribute("id");
  Object.assign(ghost.style, {
    position: "fixed",
    left: `${r.left}px`,
    top: `${r.top}px`,
    width: `${r.width}px`,
    height: `${r.height}px`,
    zIndex: 60,
    pointerEvents: "none",
    transition: "transform 120ms ease-out",
    willChange: "transform",
  });
  document.body.appendChild(ghost);
  return { el: ghost, rect: r };
}

icon.addEventListener("pointerdown", (e) => {
  if (state !== "idle" || e.button !== 0) return;
  e.preventDefault();
  icon.setPointerCapture(e.pointerId);
  const g = makeGhost();
  drag = { ...g, startX: e.clientX, startY: e.clientY, over: false };
  icon.dataset.lifted = "true";
  gatherCursors();
  for (const c of cursors) say(c, c.lines.drag);
  updateDrag(e);
});

icon.addEventListener("pointermove", (e) => drag && updateDrag(e));

function updateDrag(e) {
  const dx = e.clientX - drag.startX;
  const dy = e.clientY - drag.startY;
  const tilt = Math.max(-8, Math.min(8, dx / 25));
  drag.el.style.transform = `translate(${dx}px, ${dy}px) scale(1.06) rotate(${tilt}deg)`;

  const w = winRect();
  aimAll(e.clientX - w.left, e.clientY - w.top);

  const over = isOverTarget(e.clientX, e.clientY);
  if (over !== drag.over) {
    drag.over = over;
    target.dataset.over = String(over);
    for (const c of cursors) say(c, over ? c.lines.over : c.lines.drag);
    gatherCursors(over ? 100 : 120);
  }
}

icon.addEventListener("pointerup", endDrag);
icon.addEventListener("pointercancel", endDrag);
icon.addEventListener("keydown", (e) => {
  if ((e.key === "Enter" || e.key === " ") && state === "idle") {
    e.preventDefault();
    install();
  }
});

function endDrag() {
  if (!drag) return;
  const { el, over } = drag;
  drag = null;
  target.dataset.over = "false";

  if (over) {
    install(el);
  } else {
    // Spring back home.
    el.style.transition = "transform 450ms cubic-bezier(.2,.9,.25,1.15)";
    el.style.transform = "translate(0,0) scale(1) rotate(0)";
    el.addEventListener(
      "transitionend",
      () => {
        el.remove();
        icon.dataset.lifted = "false";
      },
      { once: true },
    );
    restCursors();
  }
}

// ---------- Install ----------
function showProgress(step, fraction) {
  if (state !== "installing") return;
  hint.textContent = step;
  progressBar.style.strokeDashoffset = String(RING * (1 - Math.max(0.04, fraction)));
}

if (isApp) wails.EventsOn("progress", (p) => showProgress(p.step, p.fraction));

async function flyIntoTarget(ghost) {
  const from = ghost.getBoundingClientRect();
  const to = target.getBoundingClientRect();
  const dx = to.left + to.width / 2 - (from.left + from.width / 2);
  const dy = to.top + to.height / 2 - (from.top + from.height / 2);
  const t = getComputedStyle(ghost).transform;
  const base = new DOMMatrix(t === "none" ? undefined : t);
  ghost.style.transition = "none";
  await ghost.animate(
    [
      { transform: base.toString(), opacity: 1 },
      { transform: `translate(${base.e + dx}px, ${base.f + dy}px) scale(0.35)`, opacity: 0 },
    ],
    { duration: 420, easing: "cubic-bezier(.5,0,.75,0)", fill: "forwards" },
  ).finished;
  ghost.remove();
}

async function simulateInstall() {
  const steps = [
    [view.kind === "archive" ? "Extracting to ~/Applications…" : "Copying to ~/Applications…", 0.35],
    ["Installing icon…", 0.8],
    ["Adding to app menu…", 1],
  ];
  for (const [text, f] of steps) {
    showProgress(text, f);
    await wait(650);
  }
}

async function install(ghost) {
  if (state !== "idle") return;
  setState("installing");
  ghost ??= makeGhost().el;
  icon.dataset.lifted = "true";
  setNotice("");

  // Start the real work right away; the animation runs alongside it.
  const work = isApp ? backend.Install() : simulateInstall();
  work.catch(() => {}); // handled below

  await flyIntoTarget(ghost);
  const t = centerOf(target);
  gatherCursors(110);
  aimAll(t.x, t.y);
  showProgress(hint.textContent.includes("…") ? hint.textContent : "Installing…", 0.1);

  try {
    await Promise.all([work, wait(700)]); // keep the progress ring visible briefly
  } catch (err) {
    render(view);
    setHint(esc(`Couldn't install: ${errorText(err)}`), { error: true });
    return;
  }
  setState("done");
  celebrate();
}

const errorText = (err) => (typeof err === "string" ? err : err?.message || "unknown error");
const wait = (ms) => new Promise((r) => setTimeout(r, ms));

// ---------- Buttons ----------
async function choose() {
  if (isApp) render(await backend.ChooseFile());
  else render(MOCK_VIEW);
}

installBtn.addEventListener("click", () => {
  if (state === "idle") install();
  else if (state === "empty" || state === "error") choose();
});
chooseTile.addEventListener("click", choose);

$("done-btn").addEventListener("click", () => (isApp ? backend.Quit() : render(MOCK_VIEW)));

$("open-btn").addEventListener("click", async (e) => {
  if (!isApp) return render(MOCK_VIEW);
  e.currentTarget.disabled = true;
  try {
    await backend.Launch();
    setTimeout(() => backend.Quit(), 400);
  } catch (err) {
    $("done-sub").textContent = `Couldn't open it: ${errorText(err)}`;
    e.currentTarget.disabled = false;
  }
});


addEventListener("keydown", (e) => {
  if (e.key !== "Escape") return;
  if (appsOpen) closeApps();
  else if (isApp && state !== "installing") backend.Quit();
});

// Files dropped on the window from a file manager (sent by Go). Large
// archives take a few seconds to read, so say so meanwhile.
if (isApp) {
  wails.EventsOn("loading", (file) => state !== "installing" && setHint(`Reading ${esc(file)}…`));
  wails.EventsOn("view", (v) => state !== "installing" && render(v));
}

// ---------- Installed apps ----------
const appsBtn = $("apps-btn");
const appsPanel = $("apps-panel");
const appsList = $("apps-list");
const appsError = $("apps-error");
let appsOpen = false;
let appsChanged = false; // something was uninstalled while the panel was open

let mockInstalled = [
  { id: "stratus", name: "Stratus", version: "2.4.1", kind: "AppImage", location: "~/Applications/Stratus.AppImage", icon: "/sample-app.svg" },
  { id: "firefox", name: "Firefox", version: "133.0", kind: "archive", location: "~/Applications/Firefox", icon: "" },
  { id: "notes", name: "Notes", version: "", kind: "AppImage", location: "~/Applications/Notes.AppImage", icon: "", missing: true },
];

const BTN_QUIET =
  "rounded-full px-3 py-1.5 text-[12px] font-semibold text-ink/55 ring-1 ring-ink/10 transition hover:bg-ink/[0.06] hover:text-ink disabled:opacity-40 dark:text-ink-dark/55 dark:ring-white/10 dark:hover:bg-white/[0.07] dark:hover:text-ink-dark";
const BTN_DANGER =
  "rounded-full bg-[#b4532a] px-3 py-1.5 text-[12px] font-semibold text-white transition hover:bg-[#9c4521] disabled:opacity-50 dark:bg-[#c8643a] dark:hover:bg-[#b4532a]";

function button(text, cls, onClick) {
  const b = document.createElement("button");
  b.textContent = text;
  b.className = cls;
  b.addEventListener("click", onClick);
  return b;
}

function appRow(app) {
  const li = document.createElement("li");
  li.className = "flex items-center gap-3 rounded-xl px-3 py-2 transition-opacity duration-300 hover:bg-ink/[0.04] dark:hover:bg-white/[0.04]";
  li.dataset.id = app.id;

  const img = document.createElement("img");
  img.src = app.icon || FALLBACK_ICON;
  img.alt = "";
  img.draggable = false;
  img.className = "size-9 shrink-0 object-contain";

  const text = document.createElement("div");
  text.className = "min-w-0 flex-1";
  const meta = [app.version, app.kind === "archive" ? "folder" : "AppImage"].filter(Boolean).join(" · ");
  text.innerHTML = `
    <p class="truncate text-[13px] font-semibold">${esc(app.name)}
      <span class="ml-1 font-normal text-ink/45 dark:text-ink-dark/45">${esc(meta)}</span>
      ${app.missing ? '<span class="ml-1 rounded-full px-1.5 py-px text-[10.5px] font-semibold text-[#b4532a] ring-1 ring-[#b4532a]/30 dark:text-[#f0a07a]">files missing</span>' : ""}
    </p>
    <p class="truncate font-mono text-[11px] text-ink/40 dark:text-ink-dark/40" title="${esc(app.location)}">${esc(app.location)}</p>`;

  const actions = document.createElement("div");
  actions.className = "flex shrink-0 items-center gap-1.5";
  const idle = () => actions.replaceChildren(button("Uninstall", BTN_QUIET, confirm));
  function confirm() {
    const remove = button("Remove", BTN_DANGER, () => uninstall(app, li, remove));
    actions.replaceChildren(button("Cancel", BTN_QUIET, idle), remove);
    remove.focus();
  }
  idle();

  li.append(img, text, actions);
  return li;
}

function renderApps(apps) {
  $("apps-count").textContent = apps.length ? String(apps.length) : "";
  appsList.replaceChildren(...apps.map(appRow));
  const empty = apps.length === 0;
  appsList.classList.toggle("hidden", empty);
  $("apps-empty").classList.toggle("hidden", !empty);
  $("apps-empty").classList.toggle("flex", empty);
}

function showAppsError(text) {
  appsError.textContent = text || "";
  appsError.classList.toggle("hidden", !text);
}

async function uninstall(app, li, btn) {
  btn.disabled = true;
  btn.textContent = "Removing…";
  showAppsError("");
  let apps;
  try {
    if (isApp) {
      apps = await backend.Uninstall(app.id);
    } else {
      await wait(400);
      apps = mockInstalled = mockInstalled.filter((a) => a.id !== app.id);
    }
  } catch (err) {
    showAppsError(`Couldn't fully remove ${app.name}: ${errorText(err)}`);
    if (isApp) apps = await backend.Installed().catch(() => null);
    if (!apps) return;
  }
  appsChanged = true;
  li.style.opacity = "0";
  await wait(200);
  renderApps(apps);
}

async function openApps() {
  if (state === "installing") return;
  appsOpen = true;
  appsChanged = false;
  showAppsError("");
  appsPanel.classList.replace("hidden", "flex");
  try {
    renderApps(isApp ? await backend.Installed() : mockInstalled);
  } catch (err) {
    renderApps([]);
    showAppsError(`Couldn't read the installed apps: ${errorText(err)}`);
  }
  $("apps-close").focus();
}

async function closeApps() {
  appsOpen = false;
  appsPanel.classList.replace("flex", "hidden");
  appsBtn.focus();
  // The loaded app may have just been uninstalled: refresh what the window says.
  if (appsChanged && isApp && state !== "installing") render(await backend.Current());
}

appsBtn.addEventListener("click", openApps);
$("apps-close").addEventListener("click", closeApps);

// ---------- Mockup controls (browser only) ----------
document.addEventListener("click", (e) => {
  const action = e.target.closest("[data-mock]")?.dataset.mock;
  if (action === "theme") root.classList.toggle("dark");
  if (action === "install" && state === "idle") install();
  if (action === "reset") render(MOCK_VIEW);
  if (action === "archive") render(MOCK_ARCHIVE_VIEW);
  if (action === "empty") render({ ready: false, appsDir: "~/Applications" });
  if (action === "error") render({ ready: false, error: "This file isn't an AppImage or an app archive (.tar.gz, .tar.xz, .tar.bz2, .tar.zst, .tar or .zip)", file: "notes.txt", appsDir: "~/Applications" });
});

addEventListener("resize", () => (state === "idle" || state === "empty") && restCursors());

// ---------- Start ----------
for (const c of cursors) c.pos.style.transition = "none";
if (isApp) setHint("Reading…");
render(isApp ? await backend.Load() : MOCK_VIEW);
requestAnimationFrame(() =>
  requestAnimationFrame(() => {
    for (const c of cursors) c.pos.style.transition = "";
  }),
);
