/* Melechet AI service worker (hand-written, no build step).
 *
 * - App shell: index.html and the hashed assets it references are cached so the
 *   app launches offline. Navigations are network-first with the cached shell as
 *   the fallback.
 * - /api/ is never intercepted and never cached.
 * - Web push: payload is JSON {title, body, url}.
 */
const CACHE = "melechet-ai-shell-v4";
const SHELL_URL = "/";
const STATIC = [
  "/manifest.webmanifest",
  "/favicon.svg",
  "/color-scheme.js",
  "/icons/icon-192.png",
  "/icons/icon-512.png",
  "/icons/icon-maskable-512.png",
];

function assetUrlsIn(html) {
  const urls = new Set();
  const re = /(?:src|href)="(\/assets\/[^"]+)"/g;
  let m;
  while ((m = re.exec(html)) !== null) urls.add(m[1]);
  return [...urls];
}

/** Store a fresh index.html, make sure its assets are cached, drop stale ones. */
async function storeShell(response) {
  const cache = await caches.open(CACHE);
  const html = await response.clone().text();
  const wanted = assetUrlsIn(html);
  await Promise.all(
    wanted.map(async (url) => {
      if (await cache.match(url)) return;
      const res = await fetch(url, { cache: "no-cache" });
      if (res.ok) await cache.put(url, res);
    }),
  );
  await cache.put(SHELL_URL, response);
  const keep = new Set(wanted);
  for (const req of await cache.keys()) {
    const path = new URL(req.url).pathname;
    if (path.startsWith("/assets/") && !keep.has(path)) await cache.delete(req);
  }
}

self.addEventListener("install", (event) => {
  event.waitUntil(
    (async () => {
      const cache = await caches.open(CACHE);
      await Promise.all(
        STATIC.map(async (url) => {
          try {
            const res = await fetch(url, { cache: "no-cache" });
            if (res.ok) await cache.put(url, res);
          } catch {
            /* optional file; ignore */
          }
        }),
      );
      const shell = await fetch(SHELL_URL, { cache: "no-cache" });
      if (!shell.ok) throw new Error("app shell unavailable");
      await storeShell(shell);
      await self.skipWaiting();
    })(),
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    (async () => {
      for (const key of await caches.keys()) {
        if (key !== CACHE) await caches.delete(key);
      }
      await self.clients.claim();
    })(),
  );
});

async function handleNavigation(request) {
  try {
    const res = await fetch(request);
    const type = res.headers.get("Content-Type") || "";
    if (res.ok && type.includes("text/html")) {
      // The server answers every app route with index.html (SPA fallback).
      storeShell(res.clone()).catch(() => {});
    }
    return res;
  } catch (err) {
    const cached = await caches.match(SHELL_URL);
    if (cached) return cached;
    throw err;
  }
}

async function cacheFirst(request) {
  const cached = await caches.match(request);
  if (cached) return cached;
  const res = await fetch(request);
  if (res.ok) {
    const cache = await caches.open(CACHE);
    cache.put(request, res.clone()).catch(() => {});
  }
  return res;
}

async function networkFirst(request) {
  try {
    const res = await fetch(request);
    if (res.ok) {
      const cache = await caches.open(CACHE);
      cache.put(request, res.clone()).catch(() => {});
    }
    return res;
  } catch (err) {
    const cached = await caches.match(request);
    if (cached) return cached;
    throw err;
  }
}

self.addEventListener("fetch", (event) => {
  const request = event.request;
  if (request.method !== "GET") return;
  const url = new URL(request.url);
  if (url.origin !== self.location.origin) return;
  if (url.pathname.startsWith("/api/")) return; // never touch the API

  if (request.mode === "navigate") {
    event.respondWith(handleNavigation(request));
    return;
  }
  if (url.pathname.startsWith("/assets/")) {
    event.respondWith(cacheFirst(request)); // content-hashed, immutable
    return;
  }
  if (STATIC.includes(url.pathname)) {
    event.respondWith(networkFirst(request));
  }
});

self.addEventListener("push", (event) => {
  let payload = {};
  try {
    payload = event.data ? event.data.json() : {};
  } catch {
    payload = { body: event.data ? event.data.text() : "" };
  }
  const title = payload.title || "Melechet AI";
  event.waitUntil(
    self.registration.showNotification(title, {
      body: payload.body || "",
      icon: "/icons/icon-192.png",
      badge: "/icons/icon-192.png",
      tag: payload.url || undefined,
      data: { url: payload.url || "/" },
    }),
  );
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const raw = (event.notification.data && event.notification.data.url) || "/";
  const target = new URL(raw, self.location.origin);
  // Only ever open pages of this app.
  const url = target.origin === self.location.origin ? target.href : self.location.origin + "/";
  event.waitUntil(
    (async () => {
      const windows = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
      const existing = windows.find((c) => c.url === url) || windows[0];
      if (existing) {
        try {
          const focused = await existing.focus();
          // The app listens for this and routes without a reload.
          focused.postMessage({ type: "navigate", url });
          return;
        } catch {
          /* fall through to opening a window */
        }
      }
      await self.clients.openWindow(url);
    })(),
  );
});
