// Deleting with undo. An item disappears at once; the request goes out when
// the undo time is over, or right away when the page is being left.
import { api, runLimited } from './util.js';
import { data, notify, onLoaded, reload } from './data.js';
import { toast } from './ui.js';

// Browser tests may shorten this with window.TEACUP_UNDO_MS (see e2e/)
const undoMs = () => Number(window.TEACUP_UNDO_MS) || 5000;
const pending = new Map(); // item key -> batch
const gone = new Map(); // item key -> when its deletion finished
const goneListeners = [];
export const onGone = listener => goneListeners.push(listener);

export const isTrashed = key => pending.has(key) || gone.has(key);

// Until a load that began after the deletion, a slower one could still list the item
onLoaded(started => {
    for (const [key, at] of gone) if (at < started) gone.delete(key);
});

const NOUNS = { file: 'file', paste: 'paste', link: 'short link', bundle: 'bundle' };
export function describe(items) {
    const kinds = new Set(items.map(item => item.kind));
    const noun = kinds.size === 1 ? NOUNS[items[0].kind] : 'item';
    return `${items.length} ${noun}${items.length === 1 ? '' : 's'}`;
}

async function remove(item) {
    const path = { link: 'urls', bundle: 'bundles' }[item.kind] || 'files';
    try {
        // keepalive lets the request outlive the page
        await api(`/api/${path}/${encodeURIComponent(item.id)}`, { method: 'DELETE', keepalive: true });
    } catch (err) {
        // Already deleted or expired
        if (err.status !== 404) throw err;
    }
}

function finish(items, errors) {
    const failed = items.filter((item, i) => errors[i]);
    const deleted = items.filter((item, i) => !errors[i]).map(item => item.key);
    for (const item of items) pending.delete(item.key);
    for (const key of deleted) gone.set(key, performance.now());
    goneListeners.forEach(listener => listener(deleted));
    notify();
    if (failed.length) {
        const what = failed.length === 1 ? failed[0].name : describe(failed);
        toast(`Couldn't delete ${what}: ${errors.find(Boolean)}`, { error: true, duration: 10000 });
    }
    if (data.loaded) reload();
    return failed;
}

export function trash(items) {
    if (!items.length) return;
    const batch = { items, sent: false };
    for (const item of items) pending.set(item.key, batch);
    batch.toast = toast(items.length === 1 ? `Deleted ${shorten(items[0].name)}` : `Deleted ${describe(items)}`, {
        keep: true,
        duration: Infinity,
        actions: [{ label: 'Undo', run: () => undo(batch) }],
    });
    batch.timer = setTimeout(() => commit(batch), undoMs());
    notify();
}

function shorten(name) {
    return name.length > 40 ? `${name.slice(0, 24)}…${name.slice(-12)}` : name;
}

function undo(batch) {
    if (batch.sent) return;
    clearTimeout(batch.timer);
    for (const item of batch.items) pending.delete(item.key);
    notify();
}

async function commit(batch) {
    if (batch.sent) return;
    batch.sent = true;
    clearTimeout(batch.timer);
    batch.toast.close();
    // All at once: when the page is going away there is no later
    finish(batch.items, await runLimited(batch.items, Infinity, remove));
}

export function undoLast() {
    const batch = [...pending.values()].filter(b => !b.sent).pop();
    if (!batch) return;
    batch.toast.close();
    undo(batch);
}

// Sends every waiting deletion now
export function flushTrash() {
    return Promise.all([...new Set(pending.values())].map(commit));
}

// Frees a short code that is waiting to be deleted, so it can be used again
export async function releaseKey(key) {
    if (pending.has(key)) await commit(pending.get(key));
    gone.delete(key);
}

// Deletes without undo, for batches too big to flush when the page goes away.
// Resolves to the items that couldn't be deleted.
export async function deleteNow(items, onProgress) {
    let done = 0;
    for (const item of items) pending.set(item.key, { items, sent: true });
    notify();
    const errors = await runLimited(items, 4, async item => {
        await remove(item);
        onProgress(++done);
    });
    return finish(items, errors);
}

window.addEventListener('pagehide', flushTrash);
// Phones may drop a background tab without firing pagehide
document.addEventListener('visibilitychange', () => {
    if (document.hidden && matchMedia('(pointer: coarse)').matches) flushTrash();
});
