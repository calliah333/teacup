// The composer: Files, Text and Link tabs over one row of options.
import { $, api, CAN_ENCRYPT, config, escapeHtml, formatBytes, ownLink, plural, session, stored } from './util.js';
import { itemKey, reload } from './data.js';
import { releaseKey } from './trash.js';
import { addCard, announceLink, clearResults, renderCard, renderRow } from './results.js';
import { clearDraft, encryptPaste, openInEditor, pasteMeta, restoreDraft, setLanguage, setPasteBusy, updatePasteStats } from './editor.js';
import { expiryPicker, viewsPicker } from './options.js';
import { toast } from './ui.js';
import { ICONS, fileType, typeIcon } from './icons.js';

const PARALLEL_UPLOADS = 3;
const TABS = ['files', 'text', 'link'];
const PRIMARY = { files: 'uploadBtn', text: 'pasteBtn', link: 'shortenBtn' };

const fileInput = $('fileInput');
const passwordToggle = $('filePasswordToggle');
const passwordInput = $('filePassword');

// Options are remembered per browser; links keep their own expiry
const OPTIONS_KEY = 'teacup-options';
const saved = { share: {}, link: {}, ...stored.get(OPTIONS_KEY) };
function remember() {
    if (tab === 'link') saved.link = { expiry: expiry.value };
    else saved.share = { expiry: expiry.value, views: views.value };
    stored.set(OPTIONS_KEY, saved);
}
const expiry = expiryPicker($('expiryOptions'), { onChange: remember });
const views = viewsPicker($('viewOptions'), { onChange: remember });

let tab = 'files';
export const activeTab = () => tab;

export function selectTab(name, focus = false) {
    tab = name;
    for (const t of TABS) {
        const on = t === name;
        $(`${t}Tab`).setAttribute('aria-selected', String(on));
        $(`${t}Tab`).tabIndex = on ? 0 : -1;
        $(`${t}Panel`).classList.toggle('hidden', !on);
        $(PRIMARY[t]).classList.toggle('hidden', !on);
    }
    $('viewOptions').classList.toggle('hidden', name === 'link');
    showOptions();
    renderStaged();
    if (focus) ({ files: $('dropZone'), text: $('pasteContent'), link: $('urlInput') })[name].focus();
}

function showOptions() {
    expiry.show(tab === 'link' ? saved.link?.expiry : saved.share?.expiry, { links: tab === 'link' });
    views.show(saved.share?.views);
}

$('composerTabs').addEventListener('click', e => {
    const name = e.target.closest('[role=tab]')?.dataset.tab;
    if (name) selectTab(name);
});
$('composerTabs').addEventListener('keydown', e => {
    const at = TABS.indexOf(tab);
    const move = { ArrowRight: at + 1, ArrowLeft: at - 1, Home: 0, End: TABS.length - 1 }[e.key];
    if (move === undefined) return;
    e.preventDefault();
    selectTab(TABS[(move + TABS.length) % TABS.length]);
    $(`${tab}Tab`).focus();
});

$('composerForm').addEventListener('submit', e => {
    e.preventDefault();
    ({ files: uploadStaged, text: createPaste, link: shortenLink })[tab]();
});

// Expiry and view limit as form fields; null after pointing out an invalid one
function readOptions() {
    const time = expiry.read();
    const limit = time && views.read();
    if (time === null || limit === null) return null;
    const fields = [time.forever ? ['permanent', 'true'] : ['ttl_seconds', String(time.seconds)]];
    if (limit > 0) fields.push(['max_views', String(limit)]);
    return fields;
}

// Files. They upload as soon as they are chosen, unless a password is still
// missing or an option is invalid: then they wait here for the Upload button.
let staged = [];

export function chooseFiles() {
    selectTab('files');
    $('dropZone').focus();
    fileInput.click();
}
$('dropZone').addEventListener('click', () => fileInput.click());
fileInput.addEventListener('change', () => {
    addFiles([...fileInput.files]);
    fileInput.value = '';
});

export function addFiles(files) {
    if (!files.length) return;
    if (tab !== 'files') selectTab('files');
    const options = readOptions();
    const missing = passwordToggle.checked && !passwordInput.value;
    if (staged.length || missing || !options) {
        staged.push(...files);
        renderStaged();
        if (missing) askForPassword();
        return;
    }
    upload(files, options);
}

function askForPassword() {
    $('filePasswordError').classList.remove('hidden');
    passwordInput.setAttribute('aria-invalid', 'true');
    passwordInput.focus();
}

function uploadStaged() {
    if (!staged.length) {
        fileInput.click();
        return;
    }
    if (passwordToggle.checked && !passwordInput.value) {
        askForPassword();
        return;
    }
    const options = readOptions();
    if (!options) return;
    const files = staged;
    staged = [];
    renderStaged();
    upload(files, options);
}

function renderStaged() {
    const list = $('stagedFiles');
    list.classList.toggle('hidden', !staged.length);
    $('uploadBtn').classList.toggle('hidden', tab !== 'files' || !staged.length);
    $('uploadBtn').textContent = `Upload ${plural(staged.length, 'file')}`;
    list.innerHTML = staged.map((file, i) => `
        <li class="flex items-center gap-3 py-1 pl-3 pr-1 text-sm">
            <span class="text-muted-foreground">${typeIcon(fileType(file.name.split('.').pop()))}</span>
            <span class="min-w-0 flex-1 truncate">${escapeHtml(file.name)}</span>
            <span class="shrink-0 text-xs tabular-nums text-muted-foreground">${formatBytes(file.size)}</span>
            <button type="button" data-unstage="${i}" class="icon-btn" aria-label="Remove ${escapeHtml(file.name)}" title="Remove">${ICONS.close}</button>
        </li>
    `).join('');
}
$('stagedFiles').addEventListener('click', e => {
    const button = e.target.closest('[data-unstage]');
    if (!button) return;
    staged.splice(Number(button.dataset.unstage), 1);
    renderStaged();
    ($('stagedFiles').querySelector('button') || $('dropZone')).focus();
});

if (!CAN_ENCRYPT) {
    passwordToggle.disabled = true;
    $('filePasswordLabel').classList.add('opacity-50');
    $('filePasswordUnavailable').classList.remove('hidden');
}
passwordToggle.addEventListener('change', () => {
    $('filePasswordRow').classList.toggle('hidden', !passwordToggle.checked);
    clearPasswordError();
    if (passwordToggle.checked) passwordInput.focus();
    else setPassword('');
});
passwordInput.addEventListener('input', clearPasswordError);
$('filePasswordShow').addEventListener('click', () => showPassword(passwordInput.type === 'password'));

function clearPasswordError() {
    $('filePasswordError').classList.add('hidden');
    passwordInput.removeAttribute('aria-invalid');
}
function showPassword(show) {
    passwordInput.type = show ? 'text' : 'password';
    $('filePasswordShow').textContent = show ? 'Hide' : 'Show';
    $('filePasswordShow').setAttribute('aria-label', show ? 'Hide password' : 'Show password');
}
function setPassword(value) {
    passwordInput.value = value;
    showPassword(false);
}

let uploading = 0;
window.addEventListener('beforeunload', e => {
    if (uploading) e.preventDefault();
});

// One request per file, so each has its own progress and result
async function upload(files, options) {
    const password = passwordToggle.checked ? passwordInput.value : '';
    // The box stays ticked: the next file must not go out unprotected by surprise
    setPassword('');
    const requests = new Set();
    let cancelled = false;
    const rows = files.map(file => {
        const row = { name: file.name, file, state: 'working', status: 'Waiting', percent: 0 };
        const size = password ? TeacupCrypto.encryptedSize(file) : file.size;
        if (size > config.maxFileSize) {
            Object.assign(row, { state: 'failed', error: `${formatBytes(size)}${password ? ' once encrypted' : ''}, over the ${formatBytes(config.maxFileSize)} limit` });
        }
        return row;
    });
    const card = addCard({
        title: '',
        rows,
        cancel() {
            cancelled = true;
            requests.forEach(xhr => xhr.abort());
        },
    });

    async function send(row) {
        const update = changes => {
            Object.assign(row, changes);
            renderRow(row);
        };
        try {
            if (cancelled) throw new Error('Cancelled');
            const form = new FormData();
            for (const [name, value] of options) form.append(name, value);
            if (password) {
                update({ status: 'Encrypting…' });
                const sealed = await TeacupCrypto.encryptFile(row.file, password);
                if (cancelled) throw new Error('Cancelled');
                form.append('encrypted', 'true');
                form.append('files', sealed, 'encrypted.bin');
            } else {
                form.append('files', row.file);
            }
            const file = await post(form, requests, percent => update({
                percent,
                status: percent < 100 ? `Uploading ${percent}%` : 'Saving…',
            }));
            update({
                state: 'done',
                link: ownLink(file.page_url || file.url),
                direct: ownLink(file.url),
                hint: password ? "Encrypted with your password. Send it separately: without it nobody can open the file, and it can't be recovered." : '',
                item: { key: itemKey.file(file.hash), kind: 'file', id: file.hash, name: row.name },
            });
        } catch (err) {
            update({ state: 'failed', error: err.message, retry: () => run([row]) });
        }
    }

    async function run(batch) {
        cancelled = false;
        for (const row of batch) {
            Object.assign(row, { state: 'working', status: 'Waiting', percent: 0 });
            renderRow(row);
        }
        card.title = `Uploading ${plural(batch.length, 'file')}`;
        renderCard(card);
        uploading++;
        const queue = batch.slice();
        const worker = async () => {
            while (queue.length) await send(queue.shift());
        };
        // Encrypting holds whole files in memory, so those go one by one
        await Promise.all(Array.from({ length: password ? 1 : PARALLEL_UPLOADS }, worker));
        uploading--;
        const done = rows.filter(row => row.state === 'done').length;
        card.title = done === rows.length ? `Uploaded ${plural(done, 'file')}`
            : done ? `Uploaded ${done} of ${plural(rows.length, 'file')}` : 'Upload failed';
        renderCard(card);
        if (!batch.some(row => row.state === 'done')) return;
        reload();
        if (rows.length === 1) announceLink(rows[0].link, rows[0].item, 'Uploaded');
        else toast(card.title, { duration: 4000 });
    }
    const valid = rows.filter(row => row.state === 'working');
    if (valid.length) await run(valid);
    else {
        card.title = 'Upload failed';
        renderCard(card);
    }
}

// Sends the form with progress; resolves to the stored file
function post(form, requests, onProgress) {
    return new Promise((resolve, reject) => {
        const xhr = new XMLHttpRequest();
        requests.add(xhr);
        xhr.upload.addEventListener('progress', e => {
            if (e.lengthComputable) onProgress(Math.round(e.loaded / e.total * 100));
        });
        xhr.addEventListener('loadend', () => requests.delete(xhr));
        xhr.addEventListener('error', () => reject(new Error('Network error')));
        xhr.addEventListener('abort', () => reject(new Error('Cancelled')));
        xhr.addEventListener('load', () => {
            if (xhr.status === 401) {
                session.dispatchEvent(new Event('unauthorized'));
                reject(new Error('Your session expired. Sign in and retry.'));
                return;
            }
            let body = null;
            try {
                body = JSON.parse(xhr.responseText);
            } catch (err) {
                // A proxy's error page
            }
            if (body?.files?.length) resolve(body.files[0]);
            else if (xhr.status === 507) reject(new Error('The server is out of storage. Delete some files, or raise MAX_STORAGE_MB.'));
            else reject(new Error(body?.errors?.[0]?.error || body?.error || `Server error (${xhr.status})`));
        });
        xhr.open('POST', '/upload');
        xhr.send(form);
    });
}

// Text
let pasting = false;
async function createPaste() {
    const input = $('pasteContent');
    const content = input.value;
    if (!content.trim()) {
        input.focus();
        return;
    }
    if (pasting || updatePasteStats().over) return;
    const options = readOptions();
    if (!options) return;
    const meta = pasteMeta();
    const { filename, language } = meta;
    const encrypted = $('pasteEncrypt').checked;

    showFormError('');
    pasting = true;
    setPasteBusy(true);
    try {
        // Urlencoded: multipart encoding would turn every "\n" in the content into "\r\n"
        const body = new URLSearchParams(options);
        let key = '';
        if (encrypted) {
            const sealed = await encryptPaste(meta, content);
            body.append('content', sealed.content);
            body.append('encrypted', 'true');
            key = `#${sealed.key}`;
        } else {
            body.append('content', content);
            if (filename) body.append('filename', filename);
            if (language) body.append('language', language);
        }
        const paste = await api('/paste', { method: 'POST', body });
        const link = ownLink(paste.page_url || paste.url) + key;
        const name = encrypted ? filename || 'paste.txt' : paste.filename;
        const item = { key: itemKey.file(paste.hash), kind: 'paste', id: paste.hash, name };
        addCard({
            title: 'Paste created',
            rows: [{
                name,
                state: 'done',
                link,
                direct: encrypted ? '' : ownLink(paste.raw_url),
                item,
                unique: encrypted,
                hint: encrypted ? "End-to-end encrypted. The key is only in this link: the server can't read the paste, and losing the link loses the paste." : '',
            }],
        });
        // Text typed while the request was running is kept
        if (input.value === content) {
            input.value = '';
            $('pasteFilename').value = '';
            setLanguage('');
            clearDraft();
        }
        announceLink(link, item, 'Paste created');
        reload();
    } catch (err) {
        showFormError(`Couldn't create the paste: ${err.message}`);
    } finally {
        pasting = false;
        setPasteBusy(false);
    }
}

function showFormError(message) {
    $('composerError').textContent = message;
    $('composerError').classList.toggle('hidden', !message);
}
$('composerForm').addEventListener('input', () => showFormError(''));

// Link
function linkProblem(input, message) {
    showFormError(message);
    input.setAttribute('aria-invalid', 'true');
    input.focus();
}

async function shortenLink() {
    const urlInput = $('urlInput');
    const codeInput = $('customCode');
    let url = urlInput.value.trim();
    const code = codeInput.value.trim();
    if (url && !/^[a-z][a-z\d+.-]*:/i.test(url)) url = `https://${url}`;
    let valid = false;
    try {
        valid = !/\s/.test(url) && /^https?:$/.test(new URL(url).protocol);
    } catch (err) {
        // Reported below
    }
    if (!valid) {
        linkProblem(urlInput, 'Enter a web address, such as https://example.com.');
        return;
    }
    if (code && !/^[\w-]{3,20}$/.test(code)) {
        linkProblem(codeInput, 'A custom code has 3 to 20 letters, digits, hyphens or underscores.');
        return;
    }
    const time = expiry.read();
    if (!time) return;

    showFormError('');
    $('shortenBtn').disabled = true;
    try {
        if (code) await releaseKey(itemKey.link(code));
        const link = await api('/shorten', {
            json: { url, ...(code && { custom_code: code }), ...(time.seconds && { ttl_seconds: time.seconds }) },
        });
        const shortUrl = ownLink(link.short_url);
        const item = { key: itemKey.link(link.short_code), kind: 'link', id: link.short_code, name: link.short_code };
        addCard({ title: 'Link shortened', rows: [{ name: link.original_url, state: 'done', link: shortUrl, item }] });
        urlInput.value = '';
        codeInput.value = '';
        announceLink(shortUrl, item, 'Link shortened');
        reload();
    } catch (err) {
        if (err.status === 409) linkProblem(codeInput, err.message);
        else showFormError(`Couldn't shorten the link: ${err.message}`);
    } finally {
        $('shortenBtn').disabled = false;
    }
}
for (const input of [$('urlInput'), $('customCode')]) {
    input.addEventListener('input', () => input.removeAttribute('aria-invalid'));
}
$('shortPrefix').textContent = `${location.host}/s/`;

// Files dropped anywhere on the page, or pasted from the clipboard
export async function dropFiles(transfer, onEditor) {
    // Read before the first await: the transfer is emptied after the event
    const entries = [...transfer.items].filter(item => item.kind === 'file')
        .map(item => ({ file: item.getAsFile(), folder: item.webkitGetAsEntry?.()?.isDirectory }));
    const files = entries.filter(entry => !entry.folder && entry.file).map(entry => entry.file);
    if (entries.some(entry => entry.folder)) toast("Folders can't be uploaded. Zip them first.", { error: true });
    if (onEditor && files.length === 1) await openInEditor(files[0]);
    else addFiles(files);
}

export function startComposer() {
    $('maxFileSize').textContent = formatBytes(config.maxFileSize);
    selectTab(restoreDraft() ? 'text' : 'files');
    updatePasteStats();
}

// Signing out leaves nothing of the session behind; an expired session keeps
// the text and files so nothing is lost
export function resetComposer() {
    clearResults();
    staged = [];
    renderStaged();
    setPassword('');
    showFormError('');
}
