// What the server holds, loaded together so the library, results and API key
// list agree. Files, pastes, short links and bundles share one item shape.
import { api, now, ownLink } from './util.js';

export const data = {
    items: [],
    keys: [],
    stats: null,
    bundles: true, // false when the server has no bundle support
    loaded: false,
    error: '',
};

const listeners = [];
export const onData = listener => listeners.push(listener);
export const notify = () => listeners.forEach(listener => listener());

export const itemKey = { file: hash => `f:${hash}`, link: code => `l:${code}`, bundle: id => `b:${id}` };

function fileItem(f) {
    const uploaded = Date.parse(f.upload_time);
    return {
        key: itemKey.file(f.hash),
        kind: f.paste ? 'paste' : 'file',
        id: f.hash,
        name: f.filename,
        extension: f.extension || '',
        size: f.size || 0,
        created: uploaded,
        expires: f.permanent ? null : uploaded + (f.ttl_seconds || 0) * 1000,
        views: f.views || 0,
        maxViews: f.max_views || 0,
        encrypted: Boolean(f.encrypted),
        keyId: f.key_id || '',
        url: f.url,
        link: ownLink(f.page_url || f.view_url || f.url),
        search: `${f.filename}\n${f.hash}`.toLowerCase(),
    };
}

function linkItem(u) {
    return {
        key: itemKey.link(u.short_code),
        kind: 'link',
        id: u.short_code,
        name: u.short_code,
        target: u.original_url,
        size: null,
        created: Date.parse(u.created_time),
        expires: u.expires_at ? Date.parse(u.expires_at) : null,
        views: u.clicks || 0,
        maxViews: 0,
        keyId: u.key_id || '',
        link: ownLink(`/s/${encodeURIComponent(u.short_code)}`),
        search: `${u.short_code}\n${u.original_url}`.toLowerCase(),
    };
}

function bundleItem(b) {
    const name = b.title || `Bundle of ${b.file_count}`;
    return {
        key: itemKey.bundle(b.id),
        kind: 'bundle',
        id: b.id,
        name,
        count: b.file_count,
        size: b.size ?? null,
        created: Date.parse(b.created_time),
        // Lives as long as its files; undefined sorts and shows apart from "never"
        expires: undefined,
        views: 0,
        maxViews: 0,
        keyId: '',
        link: ownLink(b.url),
        search: `${name}\n${b.id}`.toLowerCase(),
    };
}

let latest = 0;
let loadedAt = 0;
// Deletions finished before this load began are reflected in it
let settled = () => {};
export const onLoaded = listener => { settled = listener; };

export async function reload() {
    const run = ++latest;
    const started = performance.now();
    const [files, urls, bundles, keys, stats] = await Promise.allSettled(
        ['/api/files', '/api/urls', '/api/bundles', '/api/keys', '/api/stats'].map(url => api(url)),
    );
    // A newer load, or signing out, makes this one stale
    if (run !== latest) return;
    const kept = kinds => data.items.filter(item => kinds.includes(item.kind));
    data.bundles = bundles.status === 'fulfilled' || bundles.reason.status !== 404;
    data.items = [
        ...(files.value ? (files.value.files || []).map(fileItem) : kept(['file', 'paste'])),
        ...(urls.value ? (urls.value.urls || []).map(linkItem) : kept(['link'])),
        ...(bundles.value ? (bundles.value.bundles || []).map(bundleItem) : data.bundles ? kept(['bundle']) : []),
    ];
    if (keys.value) data.keys = keys.value.keys || [];
    data.stats = stats.value || data.stats;
    data.error = [files, urls, data.bundles ? bundles : files].find(r => r.status === 'rejected')?.reason.message || '';
    data.loaded = true;
    loadedAt = Date.now();
    if (!data.error) settled(started);
    notify();
}

export function resetData() {
    latest++;
    loadedAt = 0;
    Object.assign(data, { items: [], keys: [], stats: null, loaded: false, error: '' });
    notify();
}

// View counts and uploads from other devices show up when coming back to the tab
document.addEventListener('visibilitychange', () => {
    if (!document.hidden && loadedAt && Date.now() - loadedAt > 15000) reload();
});

// Drops items whose time is up; the server deletes them on its own
export function dropExpired() {
    const time = now();
    const live = data.items.filter(item => !(item.expires && item.expires < time));
    if (live.length === data.items.length) return;
    data.items = live;
    notify();
    setTimeout(() => { if (loadedAt) reload(); }, 2000);
}

export function keyName(id) {
    return data.keys.find(key => key.id === id)?.name || 'a revoked key';
}
