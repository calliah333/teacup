// The Text tab's editor: languages, size counter, drafts, Tab handling and
// loading dropped files.
import { $, CAN_ENCRYPT, config, formatBytes } from './util.js';

const pasteContent = $('pasteContent');
const pasteFilename = $('pasteFilename');
const pasteLanguage = $('pasteLanguage');
const pasteEncrypt = $('pasteEncrypt');
const pasteStats = $('pasteStats');
const pasteNotice = $('pasteNotice');
const submitBtn = $('pasteBtn');

// The options come from the server. The first, with no value, leaves the
// language to the filename, or to the viewer's detection without one.
const autoOption = pasteLanguage.options[0];

function languageOf(name) {
    const dot = name.lastIndexOf('.');
    const ext = dot > 0 ? name.slice(dot + 1).toLowerCase() : '';
    // The server names pastes .txt by default, so that says nothing about them
    if (!ext || ext === 'txt' || ext === 'text') return null;
    return [...pasteLanguage.options].find(o => o.dataset.exts?.split(' ').includes(ext))?.textContent ?? 'Plain text';
}

// The menu says what "auto" means for the filename, and the filename's
// placeholder what an unnamed paste will be called
function syncLanguage() {
    const label = languageOf(pasteFilename.value.trim());
    autoOption.textContent = label ? `Auto (${label})` : 'Auto-detect';
    pasteFilename.placeholder = defaultFilename();
}

function defaultFilename() {
    return `paste.${pasteLanguage.selectedOptions[0]?.dataset.exts?.split(' ')[0] || 'txt'}`;
}

export function setLanguage(value) {
    pasteLanguage.value = value;
    if (pasteLanguage.selectedIndex < 0) pasteLanguage.value = '';
    syncLanguage();
}

// What to submit: a chosen language also names a paste that has no filename
export function pasteMeta() {
    const language = pasteLanguage.value;
    return { language, filename: pasteFilename.value.trim() || (language ? defaultFilename() : '') };
}

pasteLanguage.addEventListener('change', () => {
    syncLanguage();
    updatePasteStatsSoon();
    saveDraftSoon();
});
pasteFilename.addEventListener('input', () => {
    syncLanguage();
    saveDraftSoon();
});

// Line count, UTF-8 byte length and JSON-escaped length (for the encrypted
// payload) of text, in one pass without copying it
function measureText(text) {
    let bytes = 0;
    let json = 0;
    let newlines = 0;
    for (let i = 0; i < text.length; i++) {
        const c = text.charCodeAt(i);
        if (c < 0x80) {
            bytes += 1;
            if (c === 10) newlines++;
            if (c === 34 || c === 92 || c === 8 || c === 9 || c === 10 || c === 12 || c === 13) json += 2;
            else json += c < 0x20 ? 6 : 1;
        } else if (c < 0x800) {
            bytes += 2;
            json += 2;
        } else if (c >= 0xd800 && c <= 0xdbff && (text.charCodeAt(i + 1) & 0xfc00) === 0xdc00) {
            bytes += 4;
            json += 4;
            i++;
        } else if (c >= 0xd800 && c <= 0xdfff) {
            // Lone surrogate: U+FFFD when UTF-8 encoded, \uXXXX in JSON
            bytes += 3;
            json += 6;
        } else {
            bytes += 3;
            json += 3;
        }
    }
    const lines = text ? newlines + (text.endsWith('\n') ? 0 : 1) : 0;
    return { bytes, json, lines };
}

// Size of the base64url content field the server stores for an encrypted paste:
// iv || AES-GCM(JSON {filename, language, content}) || tag
function encryptedPayloadSize({ filename, language }, contentJsonLength) {
    const wrapper = new TextEncoder().encode(JSON.stringify({ filename, language, content: '' })).length;
    return Math.ceil((12 + wrapper + contentJsonLength + 16) * 4 / 3);
}

let busy = false;
export function setPasteBusy(value) {
    busy = value;
    updatePasteStats();
}

// Refresh the line/byte counter and lock submission while over the size limit
export function updatePasteStats() {
    const { bytes, json, lines } = measureText(pasteContent.value);
    const encrypted = pasteEncrypt.checked;
    const size = encrypted ? encryptedPayloadSize(pasteMeta(), json) : bytes;
    const over = size > config.maxFileSize;
    let text = `${lines} ${lines === 1 ? 'line' : 'lines'} · ${formatBytes(bytes)}`;
    if (encrypted && bytes > 0) text += ` (${formatBytes(size)} encrypted)`;
    if (over) text += ` · over the ${formatBytes(config.maxFileSize)} limit`;
    pasteStats.textContent = text;
    for (const c of ['text-red-700', 'dark:text-red-300', 'font-medium']) pasteStats.classList.toggle(c, over);
    pasteStats.classList.toggle('text-muted-foreground', !over);
    submitBtn.disabled = busy || over;
    return { over };
}

// Counting a large paste on every keystroke would lag typing; once per frame is enough
let statsFrame = 0;
function updatePasteStatsSoon() {
    if (statsFrame) return;
    statsFrame = requestAnimationFrame(() => {
        statsFrame = 0;
        updatePasteStats();
    });
}

export function showPasteNotice(message) {
    pasteNotice.textContent = message;
    pasteNotice.classList.toggle('hidden', !message);
}

pasteContent.addEventListener('input', () => {
    showPasteNotice('');
    updatePasteStatsSoon();
    saveDraftSoon();
});
pasteFilename.addEventListener('input', updatePasteStatsSoon);

// Draft autosave: content, filename and language survive reloads until pasted
const DRAFT_KEY = 'teacup-paste-draft';
let draftTimer = 0;

function saveDraft() {
    clearTimeout(draftTimer);
    try {
        if (!pasteContent.value && !pasteFilename.value) {
            localStorage.removeItem(DRAFT_KEY);
            return;
        }
        localStorage.setItem(DRAFT_KEY, JSON.stringify({
            content: pasteContent.value,
            filename: pasteFilename.value,
            language: pasteLanguage.value,
        }));
    } catch (err) {
        // Over the storage quota (a very large paste) or storage blocked: no draft is kept
    }
}

function saveDraftSoon() {
    clearTimeout(draftTimer);
    draftTimer = setTimeout(saveDraft, 400);
}

export function clearDraft() {
    clearTimeout(draftTimer);
    try {
        localStorage.removeItem(DRAFT_KEY);
    } catch (err) {
        // Storage blocked: nothing was saved either
    }
}

// Restores a saved draft; true when it had content
export function restoreDraft() {
    let draft;
    try {
        draft = JSON.parse(localStorage.getItem(DRAFT_KEY));
    } catch (err) {
        return false;
    }
    if (!draft || typeof draft !== 'object') return false;
    pasteContent.value = typeof draft.content === 'string' ? draft.content : '';
    pasteFilename.value = typeof draft.filename === 'string' ? draft.filename : '';
    setLanguage(typeof draft.language === 'string' ? draft.language : '');
    return pasteContent.value !== '';
}

// Flush a pending save when the page goes away
window.addEventListener('pagehide', () => {
    if (draftTimer) saveDraft();
});

// Replace a textarea range through the editing command so the browser's undo history keeps it
function replaceRange(start, end, text) {
    pasteContent.setSelectionRange(start, end);
    const done = text ? document.execCommand('insertText', false, text) : document.execCommand('delete');
    if (!done) {
        pasteContent.setRangeText(text, start, end, 'end');
        pasteContent.dispatchEvent(new Event('input', { bubbles: true }));
    }
}

// Tab: insert a tab, or indent every selected line when the selection spans lines
function indentSelection() {
    const { selectionStart: start, selectionEnd: end, value } = pasteContent;
    if (!value.slice(start, end).includes('\n')) {
        replaceRange(start, end, '\t');
        return;
    }
    const lineStart = value.lastIndexOf('\n', start - 1) + 1;
    // A selection ending just after a newline doesn't include the next line
    const blockEnd = value[end - 1] === '\n' ? end - 1 : end;
    const block = value.slice(lineStart, blockEnd);
    const indented = block.replace(/^/gm, '\t');
    replaceRange(lineStart, blockEnd, indented);
    pasteContent.setSelectionRange(start + 1, blockEnd + indented.length - block.length);
}

// Shift+Tab: remove one tab or up to four spaces from the start of each selected line
function outdentSelection() {
    const { selectionStart: start, selectionEnd: end, value } = pasteContent;
    const lineStart = value.lastIndexOf('\n', start - 1) + 1;
    const blockEnd = end > start && value[end - 1] === '\n' ? end - 1 : end;
    const lineEnd = value.indexOf('\n', blockEnd);
    const blockStop = lineEnd === -1 ? value.length : lineEnd;
    let removedFirst = 0;
    let removedTotal = 0;
    const lines = value.slice(lineStart, blockStop).split('\n').map((line, i) => {
        const indent = line.match(/^(\t| {1,4})/);
        const n = indent ? indent[0].length : 0;
        if (i === 0) removedFirst = n;
        removedTotal += n;
        return line.slice(n);
    });
    if (!removedTotal) return;
    replaceRange(lineStart, blockStop, lines.join('\n'));
    const newStart = Math.max(lineStart, start - removedFirst);
    pasteContent.setSelectionRange(newStart, Math.max(newStart, end - removedTotal));
}

// Esc then Tab leaves the editor, so keyboard users aren't trapped by Tab indenting
let tabLeavesEditor = false;
pasteContent.addEventListener('keydown', (e) => {
    if (['Shift', 'Control', 'Alt', 'Meta'].includes(e.key)) return;
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
        e.preventDefault();
        if (!submitBtn.disabled) submitBtn.click();
        return;
    }
    if (e.key === 'Escape') {
        tabLeavesEditor = true;
        return;
    }
    const leave = tabLeavesEditor;
    tabLeavesEditor = false;
    if (e.key !== 'Tab' || e.altKey || e.ctrlKey || e.metaKey || leave) return;
    e.preventDefault();
    if (e.shiftKey) {
        outdentSelection();
    } else {
        indentSelection();
    }
});
pasteContent.addEventListener('blur', () => { tabLeavesEditor = false; });
if (/Mac|iPhone|iPad/.test(navigator.platform)) {
    document.getElementById('pasteSubmitKeys').textContent = '⌘+Enter';
}

// Dropping a text file onto the editor loads it; binary and non-UTF-8 files are refused
async function loadTextFile(file) {
    if (file.size > config.maxFileSize) {
        throw new Error(`${file.name} is ${formatBytes(file.size)}; pastes are limited to ${formatBytes(config.maxFileSize)}.`);
    }
    const bytes = new Uint8Array(await file.arrayBuffer());
    let text;
    try {
        // NUL bytes are valid UTF-8 but a sure sign of a binary file
        if (bytes.includes(0)) throw new Error('binary');
        text = new TextDecoder('utf-8', { fatal: true }).decode(bytes);
    } catch (err) {
        throw new Error(`${file.name} isn't UTF-8 text. Upload it from the Files tab instead.`);
    }
    pasteContent.value = text;
    pasteFilename.value = file.name;
    setLanguage('');
    updatePasteStats();
    saveDraft();
}

// Opens one file in the editor, or explains why it can't
export async function openInEditor(file) {
    try {
        await loadTextFile(file);
        showPasteNotice('');
        pasteContent.focus();
    } catch (err) {
        showPasteNotice(err.message);
    }
}

if (!CAN_ENCRYPT) {
    pasteEncrypt.disabled = true;
    $('pasteEncryptLabel').classList.add('opacity-50');
    $('pasteEncryptUnavailable').classList.remove('hidden');
}
function syncEncryptHint() {
    $('pasteEncryptHint').classList.toggle('hidden', !pasteEncrypt.checked);
    updatePasteStats();
}
pasteEncrypt.addEventListener('change', syncEncryptHint);

// End-to-end encryption (see the paste viewer for the matching decryption):
// AES-GCM-256 over JSON {filename, language, content}; stored as base64url(iv || ciphertext),
// with the key only in the share link's fragment
function base64url(bytes) {
    let binary = '';
    for (let i = 0; i < bytes.length; i += 0x8000) {
        binary += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000));
    }
    return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

export async function encryptPaste({ filename, language }, content) {
    const rawKey = crypto.getRandomValues(new Uint8Array(32));
    const iv = crypto.getRandomValues(new Uint8Array(12));
    const key = await crypto.subtle.importKey('raw', rawKey, 'AES-GCM', false, ['encrypt']);
    const plaintext = new TextEncoder().encode(JSON.stringify({ filename, language, content }));
    const ciphertext = new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, key, plaintext));
    const payload = new Uint8Array(iv.length + ciphertext.length);
    payload.set(iv);
    payload.set(ciphertext, iv.length);
    return { content: base64url(payload), key: base64url(rawKey) };
}
