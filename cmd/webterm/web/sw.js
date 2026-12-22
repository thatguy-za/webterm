'use strict';

// Keeps the app's own files available if the server is briefly unreachable.
// Network first, so a new release is picked up as soon as you are online.
// Nothing under /api/ is ever cached, and WebSockets bypass service workers.

const CACHE = 'webterm-shell-v34';
const SHELL = [
  '/', '/css/tokens.css', '/css/base.css', '/css/components.css', '/css/layouts.css', '/icons.svg', '/ui.js', '/app.js', '/workspace.js', '/rdp.js', '/vnc.js', '/offline.js',
  '/fonts/fonts.css', '/fonts/inter-latin-wght-normal.woff2', '/fonts/jetbrains-mono-latin-wght-normal.woff2',
  '/vendor/xterm.css', '/vendor/xterm.js', '/vendor/addon-fit.js', '/vendor/guacamole-common.js',
  '/icon.svg', '/favicon.svg', '/favicon.ico', '/icon-192.png', '/manifest.webmanifest',
];

self.addEventListener('install', event => {
  event.waitUntil(caches.open(CACHE).then(cache => cache.addAll(SHELL)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', event => {
  event.waitUntil(
    caches.keys()
      .then(keys => Promise.all(keys.filter(k => k !== CACHE).map(k => caches.delete(k))))
      .then(() => self.clients.claim()),
  );
});

self.addEventListener('fetch', event => {
  const req = event.request;
  const url = new URL(req.url);
  if (req.method !== 'GET' || url.origin !== self.location.origin ||
      url.pathname.startsWith('/api/') || url.pathname === '/healthz') return;
  event.respondWith(fromNetworkOrCache(req));
});

// Falls back to the saved copy when the server fails, a proxy in front of it says it is gone, or it does not
// answer in a few seconds (a machine that is switched off can take a minute to fail).
async function fromNetworkOrCache(req) {
  const saved = () => caches.match(req).then(hit => hit || (req.mode === 'navigate' ? caches.match('/') : undefined));
  const network = fetch(req).then(res => {
    if (res.ok) {
      const copy = res.clone();
      caches.open(CACHE).then(cache => cache.put(req, copy));
    }
    return res;
  });
  const first = await Promise.race([network.catch(() => null), new Promise(done => setTimeout(done, 4000, null))]);
  if (first && first.status < 500) return first;
  return (await saved()) || first || network;
}
