// Minimal app-shell cache ONLY (network-first so updates show immediately).
// Zero background polling or background sync.
const CACHE_NAME = "ww-health-shell-v25";
const SHELL_ASSETS = [
  "./",
  "./index.html",
  "./styles.css",
  "./vendor/jsQR.js",
  "./health.js",
  "./app.js",
  "./firebase-init.js",
  "./manifest.json",
  "./icons/icon.svg",
  "./locales/en-GB.json",
  "./locales/de-DE.json",
  "./locales/es-ES.json",
  "./locales/fr-FR.json",
  "./locales/it-IT.json",
  "./locales/ja-JP.json",
  "./locales/nl-NL.json",
  "./locales/pl-PL.json",
  "./locales/pt-BR.json",
  "./locales/ta-IN.json",
  "./locales/tr-TR.json",
  "./locales/zh-CN.json",
];

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches.open(CACHE_NAME).then((cache) => cache.addAll(SHELL_ASSETS)).then(() => self.skipWaiting())
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE_NAME).map((k) => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  // Never intercept external API calls — live weather always goes straight to the API when open.
  if (url.origin !== self.location.origin) return;

  // Network-first so updated files appear immediately without stale SW caches;
  // fall back to cache when offline.
  event.respondWith(
    fetch(req)
      .then((res) => {
        if (res && res.status === 200) {
          const copy = res.clone();
          caches.open(CACHE_NAME).then((cache) => cache.put(req, copy)).catch(() => {});
        }
        return res;
      })
      .catch(() => caches.match(req))
  );
});
