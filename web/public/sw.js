// Network-only navigation. API calls, log streams, files and submitted jobs
// always go directly to the controller. Never persist a dashboard snapshot.
self.addEventListener('install', event => event.waitUntil(self.skipWaiting()));
self.addEventListener('activate', event => event.waitUntil(self.clients.claim()));

self.addEventListener('fetch', event => {
  const request = event.request;
  if (request.mode !== 'navigate' || request.method !== 'GET') return;
  const url = new URL(request.url);
  if (url.origin !== self.location.origin || url.pathname !== '/') return;
  event.respondWith(fetch(request, { cache: 'no-store' }).catch(connectionLost));
});

function connectionLost() {
  const zh = self.navigator.language.startsWith('zh');
  return new Response(`<!doctype html>
    <html lang="${zh ? 'zh-CN' : 'en'}">
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width,initial-scale=1">
    <meta name="color-scheme" content="light dark">
    <title>Tarmac</title>
    <style>
      body { display:grid; min-height:100dvh; margin:0; place-items:center; font:14px system-ui; text-align:center }
      @media (prefers-color-scheme: dark) { body { background:#181e28; color:#e5ebf4 } }
      a { display:inline-block; background:#2563eb; border-radius:8px; color:white; padding:8px 16px; text-decoration:none }
    </style>
    <main>
      <strong>Tarmac</strong>
      <p>${zh ? '无法连接控制端，请检查网络或服务状态。' : 'Cannot reach the controller. Check your connection.'}</p>
      <a href="/">${zh ? '重新连接' : 'Reconnect'}</a>
    </main></html>`, {
    status: 503,
    headers: { 'Content-Type': 'text/html; charset=utf-8', 'Cache-Control': 'no-store' },
  });
}
