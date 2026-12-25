// The Developer page: curl commands and delegated API keys.
import { $, api, escapeHtml, formatAgo, formatBytes, formatDate, formatDuration, now } from './util.js';
import { data, onData, reload } from './data.js';
import { confirmDialog, copyOrShow, toast } from './ui.js';
import { showUploadsOf } from './library.js';

// Commands are shown with masked credentials; copying fills in temporary ones
const CREDENTIALS_MS = 4 * 60 * 1000; // the server keeps them for 5 minutes
let credentials = null;

const commands = auth => ({
    upload: `curl -u '${auth}' -F 'file=@./path/to/file' ${location.origin}/upload`,
    paste: `cmd | curl -T - -u '${auth}' ${location.origin}/paste`,
});
for (const [kind, command] of Object.entries(commands('********:********'))) $(`curl-${kind}`).textContent = command;

async function freshCredentials() {
    if (credentials && Date.now() - credentials.at < CREDENTIALS_MS) return credentials;
    const response = await fetch('/api/curl-credentials', { method: 'POST' });
    if (!response.ok) throw new Error(`server error (${response.status})`);
    const { username, password } = await response.json();
    credentials = { auth: `${username}:${password}`, at: Date.now() };
    return credentials;
}

// Fetched ahead of the click: some browsers only allow copying right after it
export function openDeveloper() {
    freshCredentials().catch(() => {});
    reload();
}
export function resetDeveloper() {
    credentials = null;
    hideNewKey();
}

document.addEventListener('click', async e => {
    const button = e.target.closest('[data-curl]');
    if (!button) return;
    try {
        const { auth } = await freshCredentials();
        await copyOrShow(commands(auth)[button.dataset.curl], 'Command copied. Its credentials work for 5 minutes.');
    } catch (err) {
        toast(`Couldn't get temporary credentials: ${err.message}`, { error: true });
    }
});

function showKeyError(message) {
    $('keyError').textContent = message;
    $('keyError').classList.toggle('hidden', !message);
}
function hideNewKey() {
    $('newKey').classList.add('hidden');
    $('newKeyToken').textContent = '';
    delete $('newKeyCopy').dataset.copy;
}

$('keyForm').addEventListener('submit', async e => {
    e.preventDefault();
    showKeyError('');
    $('keyCreate').disabled = true;
    try {
        const ttl = Number($('keyTtl').value);
        const { key, token } = await api('/api/keys', {
            json: { name: $('keyName').value.trim(), scope: $('keyScope').value, ...(ttl && { ttl_seconds: ttl }) },
        });
        $('newKeyName').textContent = key.name;
        $('newKeyToken').textContent = token;
        $('newKeyCopy').dataset.copy = token;
        $('newKey').classList.remove('hidden');
        $('keyForm').reset();
        $('newKeyCopy').focus();
        reload();
    } catch (err) {
        showKeyError(`Couldn't create the key: ${err.message}`);
    } finally {
        $('keyCreate').disabled = false;
    }
});
$('newKeyDone').addEventListener('click', () => {
    hideNewKey();
    $('keyName').focus();
});

function ago(value) {
    return `<time datetime="${escapeHtml(value)}" title="${escapeHtml(formatDate(value))}">${escapeHtml(formatAgo(Date.parse(value)))}</time>`;
}

// A table on wide screens, labelled cards on phones
function renderKeys() {
    $('keysEmpty').classList.toggle('hidden', !data.loaded || data.keys.length > 0);
    $('keysTable').classList.toggle('hidden', !data.keys.length);
    const cell = (label, value, classes = '') => `
        <td class="flex justify-between gap-3 py-0.5 md:table-cell md:px-3 md:py-2.5 ${classes}"><span class="text-muted-foreground md:hidden">${label}</span><span>${value}</span></td>
    `;
    const html = data.keys.map(key => {
        const name = escapeHtml(key.name);
        const left = key.expires_at ? (Date.parse(key.expires_at) - now()) / 1000 : null;
        const counted = key.uploads !== undefined;
        return `
            <tr class="block border-b border-border px-4 py-3 last:border-b-0 md:table-row md:p-0">
                <th scope="row" class="block pb-1 text-left font-medium md:table-cell md:max-w-56 md:px-4 md:py-2.5">
                    <span class="block truncate" title="${name}">${name}</span>
                    <span class="block truncate font-mono text-xs font-normal text-muted-foreground">${escapeHtml(key.prefix)}_…</span>
                </th>
                ${cell('Access', key.scope === 'full' ? 'Full' : 'Upload')}
                ${cell('Last used', key.last_used ? ago(key.last_used) : 'Never')}
                ${cell('Uploads', counted ? key.uploads.toLocaleString() : '–', 'tabular-nums md:text-right')}
                ${cell('Data', key.bytes_uploaded !== undefined ? formatBytes(key.bytes_uploaded) : '–', 'tabular-nums md:text-right')}
                ${cell('Expires', left === null ? 'Never' : `<span title="${escapeHtml(formatDate(key.expires_at))}">${left > 0 ? `in ${formatDuration(left)}` : 'Expired'}</span>`)}
                <td class="flex gap-2 pt-2 md:table-cell md:whitespace-nowrap md:py-1.5 md:pl-3 md:pr-2 md:text-right">
                    <button type="button" data-uploads="${escapeHtml(key.id)}" class="btn md:border-transparent md:bg-transparent" aria-label="Show uploads of ${name}"${key.uploads ? '' : ' disabled'}>Show uploads</button>
                    <button type="button" data-revoke="${escapeHtml(key.id)}" class="btn text-red-700 dark:text-red-400 md:border-transparent md:bg-transparent" aria-label="Revoke ${name}">Revoke</button>
                </td>
            </tr>
        `;
    }).join('');
    const body = $('keysBody');
    if (body.dataset.html === html) return;
    body.dataset.html = html;
    body.innerHTML = html;
}

$('keysBody').addEventListener('click', async e => {
    const uploads = e.target.closest('[data-uploads]');
    if (uploads) {
        location.hash = '';
        // The library is shown once the hash change has been handled
        window.addEventListener('hashchange', () => showUploadsOf(uploads.dataset.uploads), { once: true });
        return;
    }
    const button = e.target.closest('[data-revoke]');
    if (!button) return;
    const key = data.keys.find(k => k.id === button.dataset.revoke);
    const confirmed = await confirmDialog({
        title: `Revoke “${key.name}”?`,
        message: 'Apps using this key stop working immediately. Files it uploaded stay.',
        action: 'Revoke',
    });
    if (!confirmed) return;
    showKeyError('');
    try {
        await api(`/api/keys/${encodeURIComponent(key.id)}`, { method: 'DELETE' });
        toast(`Revoked ${key.name}`);
    } catch (err) {
        showKeyError(`Couldn't revoke the key: ${err.message}`);
    }
    reload();
});

onData(renderKeys);
