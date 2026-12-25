// Receives files and text shared to the installed app (share_target in the
// manifest). They are parked in a cache for the page to pick up, so nothing
// is uploaded until the user chooses the options. Nothing else is cached.
const SHARE_CACHE = 'teacup-share';

self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', e => e.waitUntil(self.clients.claim()));

self.addEventListener('fetch', e => {
    const url = new URL(e.request.url);
    if (e.request.method === 'POST' && url.origin === location.origin && url.pathname === '/share-target') {
        e.respondWith(receiveShare(e.request));
    }
});

async function receiveShare(request) {
    const form = await request.formData();
    await caches.delete(SHARE_CACHE);
    const cache = await caches.open(SHARE_CACHE);
    const files = form.getAll('files').filter(f => f instanceof File && f.size > 0);
    await Promise.all(files.map((file, i) => cache.put(`/shared/${i}`, new Response(file, {
        headers: {
            'Content-Type': file.type || 'application/octet-stream',
            'X-Filename': encodeURIComponent(file.name),
        },
    }))));
    const text = ['title', 'text', 'url'].map(name => form.get(name)).filter(v => typeof v === 'string' && v).join('\n');
    if (text) await cache.put('/shared/text', new Response(text));
    return Response.redirect('/?shared=1', 303);
}
