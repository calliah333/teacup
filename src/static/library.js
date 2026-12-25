// The library: files, pastes, short links and bundles in one sortable,
// filterable list.
import { $, api, escapeHtml, formatAgo, formatBytes, formatDate, formatDuration, now, plural, runLimited, session, stored } from './util.js';
import { data, dropExpired, keyName, onData, reload } from './data.js';
import { deleteNow, describe, isTrashed, trash } from './trash.js';
import { confirmDialog, copyOrShow, flashCheck, openMenu, showQr, toast } from './ui.js';
import { createBundle } from './results.js';
import { expiryPicker } from './options.js';
import { ICONS, fileType, typeIcon } from './icons.js';

// Rows are added as they scroll into reach, so thousands of items stay quick
const PAGE = 100;
// Undo covers this many at once; more ask first and are deleted right away
const UNDO_LIMIT = 10;
// Thumbnails are the original files: past this size they cost more than they show
const MAX_THUMB = 20 << 20;
const THUMB = /^\.(png|jpe?g|gif|webp|avif|svg)$/i;
const NO_KEY_NOTE = "This link has no decryption key, so it can't open the encrypted paste on its own. Only the link shown when the paste was created includes the key.";

const list = $('libraryList');
const search = $('librarySearch');

const view = { kind: 'all', key: '', sort: 'created', desc: true, limit: PAGE, ...stored.get('teacup-library') };
const selected = new Set();
let shown = [];

// Sorting. Items without a value go last either way.
const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });
const SORT_VALUE = {
    name: item => item.name,
    size: item => item.size,
    created: item => item.created,
    // null is "never", so it outlasts any date
    expires: item => (item.expires === null ? Infinity : item.expires),
};
if (!(view.sort in SORT_VALUE)) view.sort = 'created';

function compare(a, b) {
    const x = SORT_VALUE[view.sort](a);
    const y = SORT_VALUE[view.sort](b);
    if (x == null || y == null) return (x == null) - (y == null) || b.created - a.created;
    const order = view.sort === 'name' ? collator.compare(x, y) : x === y ? 0 : x < y ? -1 : 1;
    return (view.desc ? -order : order) || b.created - a.created;
}

function setSort(sort, desc) {
    Object.assign(view, { sort, desc, limit: PAGE });
    stored.set('teacup-library', { sort, desc });
    render();
}
$('libraryHead').addEventListener('click', e => {
    const sort = e.target.closest('[data-sort]')?.dataset.sort;
    if (!sort) return;
    // First click: names A to Z, soonest expiry, but newest and largest first
    setSort(sort, sort === view.sort ? !view.desc : sort === 'created' || sort === 'size');
});
$('librarySort').addEventListener('change', e => {
    const [sort, order] = e.target.value.split(':');
    setSort(sort, order === 'desc');
});

// Rows
const canPreview = item => item.kind === 'file' && !item.encrypted && !item.maxViews;
const hasThumb = item => canPreview(item) && THUMB.test(item.extension) && item.size <= MAX_THUMB;
const lacksKey = item => item.kind === 'paste' && item.encrypted;

function rowIcon(item) {
    if (item.kind !== 'file') return typeIcon(item.kind);
    return typeIcon(item.encrypted ? 'locked' : fileType(item.extension));
}

const TAG = 'inline-flex items-center gap-1';
function details(item) {
    const parts = [];
    if (item.kind === 'link') parts.push(`<span class="min-w-0 truncate" title="${escapeHtml(item.target)}">${escapeHtml(item.target)}</span>`);
    if (item.kind === 'bundle') parts.push(plural(item.count, 'file'));
    if (item.kind === 'paste') parts.push('Paste');
    if (item.encrypted) parts.push(`<span class="${TAG}">${ICONS.lock}Encrypted</span>`);
    if (item.maxViews) {
        parts.push(`<span class="text-violet-700 dark:text-violet-300">${item.views} of ${plural(item.maxViews, 'view')}</span>`);
    } else if (item.views) {
        parts.push(plural(item.views, item.kind === 'link' ? 'click' : 'view'));
    }
    if (item.keyId) parts.push(`<span class="min-w-0 max-w-40 truncate" title="Uploaded with ${escapeHtml(keyName(item.keyId))}">via ${escapeHtml(keyName(item.keyId))}</span>`);
    return parts;
}

function rowHtml(item) {
    const name = escapeHtml(item.name);
    const size = item.size === null ? '' : formatBytes(item.size);
    const time = `<time data-time="${item.created}" datetime="${new Date(item.created).toISOString()}" title="${escapeHtml(formatDate(item.created))}"></time>`;
    const thumb = 'flex h-10 w-10 shrink-0 items-center justify-center overflow-hidden rounded-md border border-border bg-secondary text-muted-foreground';
    const parts = details(item).map(part => (part.startsWith('<') ? part : `<span class="shrink-0">${escapeHtml(part)}</span>`));
    const mobile = [size && `<span class="shrink-0 tabular-nums md:hidden">${size}</span>`, `<span class="shrink-0 md:hidden">${time}</span>`].filter(Boolean);
    const dot = '<span aria-hidden="true" class="shrink-0">·</span>';
    const mobileDot = '<span aria-hidden="true" class="shrink-0 md:hidden">·</span>';
    const copyLabel = lacksKey(item) ? 'Copy link without its decryption key' : 'Copy link';
    return `
        <div role="cell" class="self-start md:self-center"><label class="flex h-10 w-8 cursor-pointer items-center justify-center"><input type="checkbox" class="check" data-do="select" aria-label="Select ${name}"></label></div>
        <div role="cell">${hasThumb(item)
            ? `<button type="button" data-do="preview" class="${thumb} focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring" aria-label="Preview ${name}"><img src="${escapeHtml(item.url)}" alt="" loading="lazy" decoding="async" class="h-full w-full object-cover"></button>`
            : `<span class="${thumb}">${rowIcon(item)}</span>`}</div>
        <div role="cell" class="col-span-2 min-w-0 md:col-span-1">
            <a href="${escapeHtml(item.link)}" target="_blank" rel="noopener noreferrer" data-do="open" class="block truncate rounded-sm text-sm font-medium hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring" title="${name}">${name}</a>
            <div class="hint flex ${item.kind === 'link' ? '' : 'flex-wrap'} items-center gap-x-1.5 md:flex-nowrap">${mobile.join(mobileDot)}${mobile.length && parts.length ? mobileDot : ''}${parts.join(dot)}</div>
        </div>
        <div role="cell" class="hidden text-right text-sm tabular-nums text-muted-foreground md:block">${size || '<span aria-label="No size">–</span>'}</div>
        <div role="cell" class="hidden text-sm text-muted-foreground md:block">${time}</div>
        <div role="cell" class="col-start-3 text-xs md:col-start-auto md:text-sm"><span data-expiry${item.expires ? ` title="${escapeHtml(formatDate(item.expires))}"` : ''}></span></div>
        <div role="cell" class="flex justify-end">
            <button type="button" data-do="copy" class="icon-btn" aria-label="${copyLabel}: ${name}" title="${copyLabel}">${ICONS.copy}</button>
            <button type="button" data-do="delete" class="icon-btn icon-btn-danger" aria-label="Delete ${name}" title="Delete">${ICONS.trash}</button>
            <button type="button" data-do="menu" class="icon-btn" aria-label="More actions for ${name}" title="More actions" aria-haspopup="menu" aria-expanded="false">${ICONS.more}</button>
        </div>
    `;
}

const ROW = 'grid grid-cols-[auto_auto_minmax(0,1fr)_auto] items-center gap-x-2 border-b border-border py-2 pl-1 pr-1 last:border-b-0 hover:bg-accent/50 md:grid-cols-[auto_auto_minmax(0,1fr)_4.5rem_6.5rem_6.5rem_auto] md:gap-x-4 md:pl-2 md:pr-2';
// Row elements are kept while their markup is unchanged, so thumbnails,
// focus and scroll position survive a refresh
let rows = new Map();

function rowFor(item) {
    const html = rowHtml(item);
    let row = rows.get(item.key);
    if (row?.html !== html) {
        const el = document.createElement('div');
        el.setAttribute('role', 'row');
        el.className = ROW;
        el.dataset.key = item.key;
        el.innerHTML = html;
        row = { html, el, box: el.querySelector('input'), times: el.querySelectorAll('[data-time]'), expiry: el.querySelector('[data-expiry]') };
    }
    row.item = item;
    const on = selected.has(item.key);
    row.box.checked = on;
    row.el.classList.toggle('bg-primary/5', on);
    paintTimes(row);
    return row;
}

const EXPIRY_TONES = {
    calm: 'text-muted-foreground',
    soon: 'font-medium text-amber-700 dark:text-amber-400',
    now: 'font-medium text-red-700 dark:text-red-400',
};
function setText(el, text) {
    if (el.textContent !== text) el.textContent = text;
}
function paintTimes(row) {
    for (const el of row.times) setText(el, formatAgo(row.item.created));
    const { expires, kind } = row.item;
    let tone = 'calm';
    let text = 'Never';
    if (kind === 'bundle') {
        text = 'With its files';
    } else if (expires) {
        const seconds = (expires - now()) / 1000;
        text = seconds > 0 ? `in ${formatDuration(seconds)}` : 'Expired';
        tone = seconds < 600 ? 'now' : seconds < 3600 ? 'soon' : 'calm';
    }
    // The column heading isn't shown on phones
    if (!wide.matches && text !== 'Expired') text = text === 'Never' ? 'Never expires' : `Expires ${text[0].toLowerCase()}${text.slice(1)}`;
    setText(row.expiry, text);
    if (row.expiry.className !== EXPIRY_TONES[tone]) row.expiry.className = EXPIRY_TONES[tone];
}
const wide = matchMedia('(min-width: 768px)');
wide.addEventListener('change', () => rows.forEach(paintTimes));

setInterval(() => {
    if (document.hidden || !data.loaded) return;
    dropExpired();
    rows.forEach(paintTimes);
    renderStats();
}, 1000);

const KINDS = [['all', 'All'], ['file', 'Files'], ['paste', 'Pastes'], ['link', 'Links'], ['bundle', 'Bundles']];

function render() {
    const query = search.value.trim().toLowerCase();
    const alive = data.items.filter(item => !isTrashed(item.key));
    const byKey = item => !view.key || (view.key === 'owner' ? !item.keyId : item.keyId === view.key);
    const matching = alive.filter(item => byKey(item) && (!query || item.search.includes(query)));
    if (view.kind === 'bundle' && !data.bundles) view.kind = 'all';
    shown = matching.filter(item => view.kind === 'all' || item.kind === view.kind).sort(compare);

    renderFilters(matching);
    renderKeyFilter(alive);
    renderHead();
    renderStats();
    renderRows();
    renderEmpty(alive.length, query);
    syncSelection();

    $('libraryError').classList.toggle('hidden', !data.error);
    $('libraryErrorText').textContent = data.error ? `Couldn't load everything: ${data.error}` : '';
}

function renderRows() {
    const active = document.activeElement;
    const focused = list.contains(active) && {
        key: active.closest('[data-key]').dataset.key,
        action: active.dataset.do,
        index: [...list.children].indexOf(active.closest('[data-key]')),
    };
    const next = new Map();
    let at = list.firstElementChild;
    for (const item of shown.slice(0, view.limit)) {
        const row = rowFor(item);
        next.set(item.key, row);
        if (row.el === at) at = at.nextElementSibling;
        else list.insertBefore(row.el, at);
    }
    while (at) {
        const after = at.nextElementSibling;
        at.remove();
        at = after;
    }
    rows = next;
    $('libraryMore').classList.toggle('hidden', shown.length <= view.limit);
    // A row that went away hands focus to the one that took its place
    if (focused && !list.contains(document.activeElement)) {
        const row = next.get(focused.key)?.el || list.children[Math.min(focused.index, list.children.length - 1)];
        (row?.querySelector(`[data-do="${focused.action}"]`) || row?.querySelector('[data-do="open"]') || $('libraryTitle')).focus({ preventScroll: true });
    }
}
const more = new IntersectionObserver(entries => {
    // Fast scrolling can deliver several at once; the last one is current
    const entry = entries.at(-1);
    if (!entry.isIntersecting || shown.length <= view.limit) return;
    view.limit += PAGE;
    renderRows();
    // Observing afresh reports again if the end is still in reach
    more.unobserve(entry.target);
    more.observe(entry.target);
}, { rootMargin: '1200px' });
more.observe($('libraryMore'));

function renderFilters(matching) {
    const html = KINDS.filter(([kind]) => kind !== 'bundle' || data.bundles).map(([kind, label]) => {
        const count = kind === 'all' ? matching.length : matching.filter(item => item.kind === kind).length;
        return `<label class="chip"><input type="radio" name="libraryKind" value="${kind}"${kind === view.kind ? ' checked' : ''}><span class="gap-1.5">${label}<span class="text-xs tabular-nums opacity-70">${count}</span></span></label>`;
    }).join('');
    const root = $('libraryKinds');
    if (root.dataset.html === html) return;
    const hadFocus = root.contains(document.activeElement);
    root.dataset.html = html;
    root.innerHTML = html;
    if (hadFocus) root.querySelector(':checked').focus();
}
$('libraryKinds').addEventListener('change', e => {
    view.kind = e.target.value;
    view.limit = PAGE;
    render();
});

function renderKeyFilter(alive) {
    const ids = new Set(alive.map(item => item.keyId).filter(Boolean));
    if (view.key && view.key !== 'owner') ids.add(view.key);
    const select = $('libraryKey');
    select.classList.toggle('hidden', !ids.size && !view.key);
    const names = [...ids].map(id => [id, keyName(id)]).sort((a, b) => collator.compare(a[1], b[1]));
    const html = `<option value="">Any uploader</option><option value="owner">You</option>${names.map(([id, name]) => `<option value="${escapeHtml(id)}">${escapeHtml(name)}</option>`).join('')}`;
    if (select.dataset.html !== html) {
        select.dataset.html = html;
        select.innerHTML = html;
    }
    select.value = view.key;
}
$('libraryKey').addEventListener('change', e => {
    view.key = e.target.value;
    view.limit = PAGE;
    render();
});

// Lists only what one API key uploaded
export function showUploadsOf(id) {
    Object.assign(view, { key: id, kind: 'all', limit: PAGE });
    search.value = '';
    render();
    $('libraryTitle').focus({ preventScroll: true });
    $('library').scrollIntoView();
}

function renderHead() {
    for (const cell of $('libraryHead').querySelectorAll('[role=columnheader]')) {
        const button = cell.querySelector('[data-sort]');
        if (!button) continue;
        const on = button.dataset.sort === view.sort;
        if (on) cell.setAttribute('aria-sort', view.desc ? 'descending' : 'ascending');
        else cell.removeAttribute('aria-sort');
        button.querySelector('[data-arrow]').textContent = on ? (view.desc ? '↓' : '↑') : '';
        button.classList.toggle('text-foreground', on);
    }
    $('librarySort').value = `${view.sort}:${view.desc ? 'desc' : 'asc'}`;
}

function renderStats() {
    const bar = $('statsLine');
    bar.classList.toggle('hidden', !data.stats);
    if (!data.stats) return;
    const { bytes_used: used, max_storage_bytes: max } = data.stats;
    const percent = max > 0 ? Math.min(100, used / max * 100) : 0;
    setText($('statsStorage'), max == null ? `${formatBytes(used)} stored` : `${formatBytes(used)} of ${formatBytes(max)}`);
    $('statsBar').classList.toggle('hidden', max == null);
    $('statsBar').setAttribute('aria-valuenow', Math.round(percent));
    const fill = $('statsBar').firstElementChild;
    fill.style.width = `${percent.toFixed(1)}%`;
    fill.classList.toggle('bg-red-600', percent >= 90);
    fill.classList.toggle('bg-primary', percent < 90);
    let next = Infinity;
    for (const item of data.items) if (item.expires && item.expires < next && !isTrashed(item.key)) next = item.expires;
    setText($('statsExpiry'), next === Infinity ? 'Nothing expires' : `Next expiry in ${formatDuration(Math.max(1, (next - now()) / 1000))}`);
    $('statsExpiry').title = next === Infinity ? '' : formatDate(next);
}

function renderEmpty(total, query) {
    const loading = !data.loaded;
    $('libraryLoading').classList.toggle('hidden', !loading);
    $('libraryTable').classList.toggle('hidden', !shown.length);
    $('libraryEmpty').classList.toggle('hidden', loading || total > 0 || Boolean(data.error));
    const none = !loading && total > 0 && !shown.length;
    $('libraryNoMatch').classList.toggle('hidden', !none);
    $('libraryTools').classList.toggle('hidden', !loading && !total && !view.key);
    if (none) $('libraryNoMatchText').textContent = query ? `Nothing matches “${search.value.trim()}”` : 'Nothing here with these filters';
}
$('libraryClear').addEventListener('click', () => {
    search.value = '';
    Object.assign(view, { kind: 'all', key: '', limit: PAGE });
    render();
    search.focus();
});
search.addEventListener('input', () => {
    view.limit = PAGE;
    render();
});
$('libraryRefresh').addEventListener('click', async e => {
    const button = e.currentTarget;
    button.disabled = true;
    await reload();
    button.disabled = false;
    button.focus();
});
$('libraryRetry').addEventListener('click', reload);

// Selection: only items the filters show stay selected
function syncSelection() {
    const keys = new Set(shown.map(item => item.key));
    for (const key of selected) if (!keys.has(key)) selected.delete(key);
    const n = selected.size;
    for (const box of [$('selectAll'), $('selectAllMobile')]) {
        box.checked = n > 0 && n === shown.length;
        box.indeterminate = n > 0 && n < shown.length;
    }
    $('bulkBar').classList.toggle('hidden', !n);
    $('bulkBar').classList.toggle('flex', n > 0);
    $('bulkCount').textContent = `${n} selected`;
    const items = selection();
    $('bulkExpiry').disabled = !items.some(hasExpiry);
    $('bulkShare').classList.toggle('hidden', !data.bundles);
    $('bulkShare').disabled = !items.some(canBundle);
}
const selection = () => shown.filter(item => selected.has(item.key));
const hasExpiry = item => item.kind === 'file' || item.kind === 'paste';
const canBundle = item => hasExpiry(item) && !lacksKey(item);

for (const box of [$('selectAll'), $('selectAllMobile')]) {
    box.addEventListener('change', () => {
        selected.clear();
        if (box.checked) shown.forEach(item => selected.add(item.key));
        renderRows();
        syncSelection();
    });
}
$('bulkClear').addEventListener('click', () => {
    selected.clear();
    renderRows();
    syncSelection();
    $('libraryTitle').focus({ preventScroll: true });
});

let bulkDeleting = false;
$('bulkDelete').addEventListener('click', async () => {
    const items = selection();
    if (!items.length || bulkDeleting) return;
    if (items.length <= UNDO_LIMIT) {
        selected.clear();
        trash(items);
        return;
    }
    const confirmed = await confirmDialog({
        title: `Delete ${describe(items)}?`,
        message: "They are deleted right away and can't be restored.",
        action: 'Delete',
    });
    if (!confirmed) return;
    bulkDeleting = true;
    selected.clear();
    const progress = toast(`Deleting ${describe(items)}…`, { duration: Infinity });
    const failed = await deleteNow(items, () => {});
    bulkDeleting = false;
    progress.close();
    // Keep the failures selected so they can be retried
    failed.forEach(item => selected.add(item.key));
    render();
    if (!failed.length) toast(`Deleted ${describe(items)}`);
});

$('bulkExpiry').addEventListener('click', () => openExpiry(selection().filter(hasExpiry)));
$('bulkShare').addEventListener('click', () => openBundle(selection()));

// Row actions
list.addEventListener('change', e => {
    if (e.target.dataset.do !== 'select') return;
    const row = rows.get(e.target.closest('[data-key]').dataset.key);
    if (e.target.checked) selected.add(row.item.key);
    else selected.delete(row.item.key);
    row.el.classList.toggle('bg-primary/5', e.target.checked);
    syncSelection();
});
list.addEventListener('click', async e => {
    const button = e.target.closest('button[data-do]');
    if (!button) return;
    const { item } = rows.get(button.closest('[data-key]').dataset.key);
    if (button.dataset.do === 'preview') openPreview(item);
    if (button.dataset.do === 'delete') trash([item]);
    if (button.dataset.do === 'menu') openMenu(button, menuItems(item));
    if (button.dataset.do === 'copy') {
        const copied = await copyOrShow(item.link, lacksKey(item) ? "Link copied, but it doesn't include the decryption key" : 'Link copied');
        if (copied) flashCheck(button);
    }
});
// A picture the browser can't draw falls back to its icon ("error" doesn't bubble)
list.addEventListener('error', e => {
    if (e.target.tagName !== 'IMG') return;
    e.target.parentElement.innerHTML = typeIcon('image');
}, true);

const download = item => `${item.url}?dl=1`;

function menuItems(item) {
    const qr = { label: 'QR code', icon: ICONS.qr, run: () => showQr(item.link, lacksKey(item) ? NO_KEY_NOTE : '') };
    const change = { label: 'Change expiry', icon: ICONS.clock, run: () => openExpiry([item]) };
    const copy = (label, text, done) => ({ label, icon: ICONS.copy, run: () => copyOrShow(text, done) });
    if (item.kind === 'link') {
        return [
            { label: 'Open link', icon: ICONS.open, href: item.link },
            copy('Copy destination', item.target, 'Destination copied'),
            qr,
        ];
    }
    if (item.kind === 'bundle') {
        return [
            { label: 'Open bundle', icon: ICONS.open, href: item.link },
            { label: 'Download as zip', icon: ICONS.download, href: `${item.link}/zip`, download: true },
            qr,
        ];
    }
    const direct = copy('Copy direct link', location.origin + item.url, 'Direct link copied');
    if (item.kind === 'paste') {
        return [
            { label: 'Open paste', icon: ICONS.open, href: item.link, note: item.encrypted ? 'Stays unreadable without the key in its original link' : '' },
            ...(item.encrypted ? [] : [direct]),
            qr,
            change,
        ];
    }
    const preview = { label: 'Preview', icon: ICONS.eye, run: () => openPreview(item) };
    if (item.maxViews) Object.assign(preview, { disabled: true, note: 'Opening it would use up a view' });
    else if (item.encrypted) Object.assign(preview, { disabled: true, note: 'Open the share page to decrypt it' });
    return [
        preview,
        { label: 'Open share page', icon: ICONS.open, href: item.link },
        direct,
        qr,
        ...(item.maxViews || item.encrypted ? [] : [{ label: 'Download', icon: ICONS.download, href: download(item), download: true }]),
        change,
    ];
}

// Change expiry
const expiry = expiryPicker($('expiryPicker'), { label: 'Expires' });
let expiryItems = [];

function openExpiry(items) {
    if (!items.length) return;
    expiryItems = items;
    const [item] = items;
    const single = items.length === 1;
    $('expiryTitle').textContent = single ? 'Change expiry' : `Change expiry of ${describe(items)}`;
    $('expiryNow').textContent = !single ? 'The new time counts from now.'
        : item.expires ? `${item.name} expires in ${formatDuration(Math.max(1, (item.expires - now()) / 1000))}. The new time counts from now.`
        : `${item.name} never expires. The new time counts from now.`;
    expiry.show(single && !item.expires ? { choice: 'forever' } : null);
    $('expiryError').classList.add('hidden');
    $('expiryDialog').showModal();
    $('expiryPicker').querySelector(':checked')?.focus();
}

$('expiryForm').addEventListener('submit', async e => {
    e.preventDefault();
    const time = expiry.read();
    if (!time) return;
    const items = expiryItems;
    $('expirySave').disabled = true;
    const errors = await runLimited(items, 4, item => api(`/api/files/${encodeURIComponent(item.id)}`, {
        method: 'PATCH',
        json: time.forever ? { permanent: true } : { ttl_seconds: time.seconds },
    }));
    $('expirySave').disabled = false;
    const failed = items.filter((item, i) => errors[i]);
    if (failed.length === items.length) {
        $('expiryError').textContent = `Couldn't change the expiry: ${errors[0]}`;
        $('expiryError').classList.remove('hidden');
        return;
    }
    $('expiryDialog').close();
    if (items.length > 1) {
        selected.clear();
        failed.forEach(item => selected.add(item.key));
    }
    if (failed.length) {
        toast(`Changed ${items.length - failed.length} of ${items.length}. ${failed[0].name}: ${errors.find(Boolean)}`, { error: true, duration: 10000 });
    } else {
        toast(items.length === 1 ? 'Expiry changed' : `Expiry of ${describe(items)} changed`, { duration: 3000 });
    }
    reload();
});

// Share the selection as one link
let bundleItems = [];
function openBundle(items) {
    bundleItems = items.filter(canBundle);
    const left = items.filter(item => !canBundle(item));
    const encrypted = left.filter(lacksKey).length;
    const notes = [];
    if (encrypted) notes.push(`${plural(encrypted, 'encrypted paste')} left out: the key is only in the original link.`);
    if (left.length > encrypted) notes.push(`${plural(left.length - encrypted, 'link')} left out: only files and pastes can be bundled.`);
    if (bundleItems.length > 200) notes.push(`One link holds at most 200 files; ${bundleItems.length} are selected.`);
    $('bundleSummary').textContent = `${describe(bundleItems)} on one page, with a zip download. Each keeps its own expiry and view limit.`;
    $('bundleNotes').textContent = notes.join(' ');
    $('bundleNotes').classList.toggle('hidden', !notes.length);
    $('bundleCreate').disabled = bundleItems.length > 200;
    $('bundleTitle').value = '';
    $('bundleDialog').showModal();
    $('bundleTitle').focus();
}
$('bundleForm').addEventListener('submit', async e => {
    e.preventDefault();
    $('bundleCreate').disabled = true;
    const items = bundleItems;
    // Closed first: the toast with the result can't be used behind a dialog
    $('bundleDialog').close();
    if (await createBundle(items.map(item => item.id), $('bundleTitle').value.trim())) {
        selected.clear();
        render();
    }
});

// Preview
const TEXT_LIMIT = 256 << 10;
let previewRun = 0;

async function openPreview(item) {
    const run = ++previewRun;
    const body = $('previewBody');
    $('previewName').textContent = item.name;
    $('previewMeta').textContent = `${formatBytes(item.size)} · uploaded ${formatDate(item.created)}`;
    $('previewDownload').href = download(item);
    $('previewOpen').href = item.link;
    body.innerHTML = '<p class="hint p-8 text-center">Loading…</p>';
    $('previewDialog').showModal();
    const message = text => {
        if (run === previewRun) body.innerHTML = `<p class="p-10 text-center text-sm text-muted-foreground">${escapeHtml(text)}</p>`;
    };
    const url = escapeHtml(item.url);
    const type = fileType(item.extension);
    if (['image', 'video', 'audio'].includes(type)) {
        body.innerHTML = {
            image: `<img src="${url}" alt="${escapeHtml(item.name)}" class="mx-auto block max-h-[70dvh] max-w-full object-contain p-4">`,
            video: `<video src="${url}" controls class="mx-auto block max-h-[70dvh] max-w-full p-4"></video>`,
            audio: `<div class="p-8"><audio src="${url}" controls class="w-full"></audio></div>`,
        }[type];
        body.querySelector('img, video, audio').addEventListener('error', () => message("This browser can't show this file. Download it to open it."));
        return;
    }
    if (item.extension.toLowerCase() === '.pdf') {
        message("PDFs can't be shown here. Download it to open it.");
        return;
    }
    if (!item.size) {
        message('This file is empty.');
        return;
    }
    try {
        // The start is enough to tell whether it's text, and to show it
        const response = await fetch(item.url, { headers: { Range: `bytes=0-${TEXT_LIMIT - 1}` } });
        if (response.status === 404) throw new Error('it was deleted or has expired');
        if (!response.ok) throw new Error(`server error (${response.status})`);
        const bytes = new Uint8Array(await response.arrayBuffer());
        if (run !== previewRun) return;
        let text;
        try {
            if (bytes.includes(0)) throw new Error('binary');
            // stream: a character cut off by the limit isn't an error
            text = new TextDecoder('utf-8', { fatal: true }).decode(bytes, { stream: true });
        } catch (err) {
            message('No preview for this type of file. Download it to open it.');
            return;
        }
        body.innerHTML = `
            ${item.size > TEXT_LIMIT ? `<p class="hint border-b border-border px-4 py-2">Showing the first ${formatBytes(TEXT_LIMIT)} of ${formatBytes(item.size)}.</p>` : ''}
            <pre tabindex="0" class="max-h-[70dvh] overflow-auto p-4 font-mono text-xs leading-relaxed focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring">${escapeHtml(text)}</pre>
        `;
    } catch (err) {
        message(`Couldn't load the file: ${err.message}`);
    }
}
$('previewDialog').addEventListener('close', () => {
    previewRun++;
    // Stops playback and downloads
    $('previewBody').replaceChildren();
});

export function resetLibrary() {
    selected.clear();
    search.value = '';
    Object.assign(view, { kind: 'all', key: '', limit: PAGE });
}
// Dialogs would cover the sign-in form
session.addEventListener('unauthorized', () => document.querySelectorAll('dialog[open]').forEach(dialog => dialog.close()));

onData(render);
