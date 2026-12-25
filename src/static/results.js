// Cards under the composer: uploads in progress, then the links they produced.
import { $, api, copyText, escapeHtml, ownLink, plural } from './util.js';
import { data, itemKey, onData, reload } from './data.js';
import { isTrashed, onGone, trash } from './trash.js';
import { flashCheck, toast } from './ui.js';
import { ICONS } from './icons.js';

const MAX_BUNDLE = 200;
// Older finished cards make room, except those whose link can't be found again
const KEEP_CARDS = 3;
let cards = [];

// A row is { name, state: 'working' | 'failed' | 'done', status, percent, error,
// retry, item, link, direct, hint, unique }. item is the library item it made.
export function addCard({ title, rows, cancel }) {
    const el = document.createElement('section');
    el.className = 'card overflow-hidden';
    el.setAttribute('aria-label', title);
    el.innerHTML = `
        <div class="flex min-h-12 items-center gap-2 border-b border-border py-1 pl-4 pr-2 sm:pl-5">
            <span data-icon class="shrink-0 empty:hidden"></span>
            <h2 data-title class="min-w-0 flex-1 truncate text-sm font-semibold"></h2>
            <button type="button" data-cancel class="btn btn-ghost">Cancel</button>
            <button type="button" data-dismiss class="icon-btn" aria-label="Dismiss" title="Dismiss">${ICONS.close}</button>
        </div>
        <ul class="divide-y divide-border"></ul>
        <div data-footer class="hidden flex-wrap items-center gap-2 border-t border-border px-4 py-3 sm:px-5"></div>
    `;
    const card = { el, rows, title, cancel, bundle: null };
    for (const row of rows) {
        row.el = document.createElement('li');
        row.el.className = 'px-4 py-3 sm:px-5';
        el.querySelector('ul').append(row.el);
        renderRow(row);
    }
    el.addEventListener('click', e => onClick(card, e));
    cards.unshift(card);
    $('results').prepend(el);
    renderCard(card);
    const finished = cards.filter(c => c !== card && !busy(c) && !c.rows.some(r => r.unique && !r.removed));
    for (const old of finished.slice(KEEP_CARDS - 1)) dropCard(old);
    return card;
}

const busy = card => card.rows.some(row => row.state === 'working');
const visible = row => !row.removed && !(row.item && isTrashed(row.item.key));

function dropCard(card) {
    cards = cards.filter(c => c !== card);
    card.el.remove();
}

export function clearResults() {
    cards.filter(busy).forEach(card => card.cancel?.());
    cards = [];
    $('results').replaceChildren();
}

export function renderCard(card) {
    const working = busy(card);
    const failed = card.rows.filter(row => row.state === 'failed').length;
    card.el.querySelector('[data-title]').textContent = card.title;
    card.el.querySelector('[data-icon]').innerHTML = working ? ICONS.spinner : failed ? '' : ICONS.check;
    card.el.querySelector('[data-cancel]').classList.toggle('hidden', !working || !card.cancel);
    card.el.querySelector('[data-dismiss]').classList.toggle('hidden', working);
    renderFooter(card);
    syncVisibility(card);
}

function renderFooter(card) {
    const footer = card.el.querySelector('[data-footer]');
    const done = shareable(card);
    const show = !busy(card) && (card.bundle || done.length > 1);
    footer.classList.toggle('hidden', !show);
    footer.classList.toggle('flex', Boolean(show));
    if (!show) return;
    let html;
    if (card.bundle) {
        html = `
            <div class="min-w-0 flex-1 basis-60">
                <p class="text-sm font-medium">One link for ${plural(card.bundle.count, 'file')}</p>
                <a href="${escapeHtml(card.bundle.link)}" target="_blank" rel="noopener noreferrer" class="link break-all text-sm">${escapeHtml(card.bundle.link)}</a>
            </div>
            <button type="button" data-copy="${escapeHtml(card.bundle.link)}" class="btn btn-primary">${ICONS.copy}Copy link</button>
        `;
    } else {
        html = `
            ${data.bundles && done.length <= MAX_BUNDLE ? '<button type="button" data-bundle class="btn btn-primary">Share as one link</button>' : ''}
            <button type="button" data-copy="${escapeHtml(done.map(row => row.link).join('\n'))}" data-copied="${done.length} links copied" class="btn">${ICONS.copy}Copy all links</button>
        `;
    }
    // Unchanged markup is left alone so its buttons keep focus
    if (footer.dataset.html !== html) {
        footer.dataset.html = html;
        footer.innerHTML = html;
    }
}

const shareable = card => card.rows.filter(row => row.state === 'done' && visible(row));

export function renderRow(row) {
    if (row.state === 'working') {
        if (row.bar) {
            row.bar.style.width = `${row.percent}%`;
            row.bar.parentElement.setAttribute('aria-valuenow', row.percent);
            row.statusEl.textContent = row.status;
            return;
        }
        row.el.innerHTML = `
            <div class="mb-2 flex items-baseline justify-between gap-3 text-sm">
                <span class="min-w-0 truncate font-medium">${escapeHtml(row.name)}</span>
                <span data-status class="shrink-0 text-xs tabular-nums text-muted-foreground">${escapeHtml(row.status)}</span>
            </div>
            <div role="progressbar" aria-label="${escapeHtml(row.name)}" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${row.percent}" class="h-1.5 overflow-hidden rounded-full bg-secondary">
                <div data-bar class="h-full rounded-full bg-primary transition-[width]" style="width:${row.percent}%"></div>
            </div>
        `;
        row.bar = row.el.querySelector('[data-bar]');
        row.statusEl = row.el.querySelector('[data-status]');
        return;
    }
    row.bar = null;
    if (row.state === 'failed') {
        row.el.innerHTML = `
            <div class="flex items-center gap-3">
                <div class="min-w-0 flex-1 text-sm">
                    <p class="truncate font-medium">${escapeHtml(row.name)}</p>
                    <p role="alert" class="text-red-700 dark:text-red-300">${escapeHtml(row.error)}</p>
                </div>
                ${row.retry ? '<button type="button" data-retry class="btn">Retry</button>' : ''}
            </div>
        `;
        return;
    }
    row.el.innerHTML = `
        <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
            <div class="min-w-0 flex-1 basis-60">
                <p class="truncate text-sm font-medium" title="${escapeHtml(row.name)}">${escapeHtml(row.name)}</p>
                <a href="${escapeHtml(row.link)}" target="_blank" rel="noopener noreferrer" class="link break-all text-sm">${escapeHtml(row.link)}</a>
                ${row.hint ? `<p class="hint mt-1 flex items-start gap-1.5"><span class="mt-0.5">${ICONS.lock}</span><span>${escapeHtml(row.hint)}</span></p>` : ''}
            </div>
            <div class="flex flex-wrap items-center gap-1.5">
                <button type="button" data-copy="${escapeHtml(row.link)}" class="btn">${ICONS.copy}Copy link</button>
                ${row.direct && row.direct !== row.link ? `<button type="button" data-copy="${escapeHtml(row.direct)}" data-copied="Direct link copied" class="btn btn-ghost">Copy direct link</button>` : ''}
                <button type="button" data-qr="${escapeHtml(row.link)}" class="icon-btn" aria-label="Show QR code" title="Show QR code">${ICONS.qr}</button>
            </div>
        </div>
    `;
}

function syncVisibility(card) {
    for (const row of card.rows) row.el.classList.toggle('hidden', !visible(row));
    const shown = card.rows.some(visible);
    // The bundle link outlives the deletion of some of its files, but not of all
    card.el.classList.toggle('hidden', !shown);
    if (card.rows.every(row => row.removed)) dropCard(card);
}

async function onClick(card, e) {
    if (e.target.closest('[data-dismiss]')) return dropCard(card);
    if (e.target.closest('[data-cancel]')) return card.cancel();
    const retry = e.target.closest('[data-retry]');
    if (retry) return card.rows.find(row => row.el.contains(retry))?.retry();
    const button = e.target.closest('[data-bundle]');
    if (!button) return;
    button.disabled = true;
    const rows = shareable(card);
    const bundle = await createBundle(rows.map(row => row.item.id), '');
    button.disabled = false;
    if (!bundle) return;
    card.bundle = bundle;
    renderFooter(card);
    const copyButton = card.el.querySelector('[data-footer] [data-copy]');
    copyButton.focus();
    if (bundle.copied) flashCheck(copyButton);
}

// Makes one link for several files and copies it. Resolves to
// { link, count, copied }, or null after showing why it failed.
export async function createBundle(hashes, title) {
    let bundle;
    try {
        ({ bundle } = await api('/api/bundles', { json: { hashes, ...(title && { title }) } }));
    } catch (err) {
        toast(`Couldn't create the link: ${err.message}`, { error: true, duration: 10000 });
        return null;
    }
    const link = ownLink(bundle.url);
    const item = { key: itemKey.bundle(bundle.id), kind: 'bundle', id: bundle.id, name: bundle.title || 'bundle link' };
    reload();
    return { link, count: bundle.file_count, copied: await announceLink(link, item, 'Link created') };
}

// Copies a new link and says so, or offers a button when the browser refused
export async function announceLink(link, item, made) {
    const copied = await copyText(link);
    const remove = { label: 'Delete', run: () => trash([item]) };
    if (copied) {
        toast('Link copied', { actions: [remove] });
    } else {
        const copy = {
            label: 'Copy link',
            run: async () => {
                if (await copyText(link)) toast('Link copied', { actions: [remove] });
                else toast('The browser blocked copying. Select the link and copy it by hand.', { error: true });
            },
        };
        toast(`${made}, but not copied`, { actions: [copy, remove], duration: 12000 });
    }
    return copied;
}

onGone(keys => {
    for (const card of cards) {
        for (const row of card.rows) if (row.item && keys.includes(row.item.key)) row.removed = true;
        if (card.bundle && card.rows.every(row => row.removed || row.state !== 'done')) card.bundle = null;
    }
});
onData(() => cards.slice().forEach(renderCard));
