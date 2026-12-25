// Entry point of the web UI: signing in, the two pages, shortcuts and page-wide drops.
import { $, loadConfig, session } from './util.js';
import { data, reload, resetData } from './data.js';
import { flushTrash, undoLast } from './trash.js';
import { clearToasts, dialogOpen, toast } from './ui.js';
import { activeTab, addFiles, chooseFiles, dropFiles, resetComposer, selectTab, startComposer } from './composer.js';
import { resetLibrary } from './library.js';
import { openDeveloper, resetDeveloper } from './developer.js';

let signedIn = false;

const onDeveloperPage = () => location.hash === '#developer';

function showPage() {
    const developer = signedIn && onDeveloperPage();
    $('loginPage').classList.toggle('hidden', signedIn);
    $('sharePage').classList.toggle('hidden', !signedIn || developer);
    $('developerPage').classList.toggle('hidden', !developer);
    for (const el of document.querySelectorAll('[data-signed-in]')) el.classList.toggle('hidden', !signedIn);
    // Signed out, the login card carries the mark and the bar holds only the theme button
    for (const c of ['border-border', 'bg-card']) $('siteHeader').classList.toggle(c, signedIn);
    $('siteHeader').classList.toggle('border-transparent', !signedIn);
    for (const link of $('pages').querySelectorAll('a')) {
        if ((link.hash === '#developer') === developer) link.setAttribute('aria-current', 'page');
        else link.removeAttribute('aria-current');
    }
    if (developer) openDeveloper();
}
window.addEventListener('hashchange', showPage);

// Shortcuts and drops work from the Developer page too
function goToShare() {
    if (!onDeveloperPage()) return;
    history.pushState(null, '', location.pathname);
    showPage();
}

function setSignedIn(value) {
    signedIn = value;
    showPage();
    if (signedIn) reload();
    else $('username').focus();
}

session.addEventListener('unauthorized', () => {
    if (!signedIn) return;
    resetData();
    resetDeveloper();
    setSignedIn(false);
    toast('Your session expired. Sign in again; what you were writing is still here.', { duration: 10000 });
});

$('loginForm').addEventListener('submit', async e => {
    e.preventDefault();
    const button = $('loginBtn');
    const fail = message => {
        $('loginError').textContent = message;
        $('loginError').classList.remove('hidden');
        $('password').select();
    };
    button.disabled = true;
    button.textContent = 'Signing in…';
    $('loginError').classList.add('hidden');
    try {
        const response = await fetch('/login', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ username: $('username').value, password: $('password').value }),
        });
        const result = await response.json().catch(() => ({}));
        if (result.success) {
            $('loginForm').reset();
            clearToasts();
            setSignedIn(true);
        } else {
            fail(result.error || `Couldn't sign in: server error (${response.status})`);
        }
    } catch (err) {
        fail(`Couldn't reach the server: ${err.message}`);
    } finally {
        button.disabled = false;
        button.textContent = 'Sign in';
    }
});

$('logoutBtn').addEventListener('click', async () => {
    // Waiting deletions need the session
    await flushTrash();
    try {
        const response = await fetch('/logout', { method: 'POST' });
        if (!response.ok) throw new Error(`server error (${response.status})`);
    } catch (err) {
        toast(`Couldn't sign out: ${err.message}`, { error: true });
        return;
    }
    clearToasts();
    resetComposer();
    resetLibrary();
    resetDeveloper();
    resetData();
    setSignedIn(false);
});

// Buttons elsewhere that start something in the composer
document.addEventListener('click', e => {
    const compose = e.target.closest('[data-compose]')?.dataset.compose;
    if (compose === 'files') chooseFiles();
    else if (compose) {
        selectTab(compose, true);
        $('composer').scrollIntoView({ block: 'nearest' });
    }
    if (e.target.closest('[data-help]')) $('helpDialog').showModal();
});

// Shortcuts: plain keys, and never while typing
const SHORTCUTS = {
    '/': () => {
        goToShare();
        // Hidden while the library is empty
        if (data.items.length) $('librarySearch').focus();
        $('library').scrollIntoView({ block: 'nearest' });
    },
    u: () => {
        goToShare();
        chooseFiles();
    },
    t: () => {
        goToShare();
        selectTab('text', true);
    },
    l: () => {
        goToShare();
        selectTab('link', true);
    },
    z: undoLast,
    '?': () => $('helpDialog').showModal(),
};
const typing = el => el.closest?.('textarea, select, [contenteditable], input:not([type=checkbox], [type=radio])');

document.addEventListener('keydown', e => {
    if (!signedIn || e.ctrlKey || e.metaKey || e.altKey || e.repeat || e.isComposing || dialogOpen() || typing(e.target)) return;
    const run = SHORTCUTS[e.key.length === 1 ? e.key.toLowerCase() : e.key];
    if (!run) return;
    e.preventDefault();
    run();
});

// Dropping files anywhere uploads them; one file on the open editor loads into it
const overlay = $('dropOverlay');
let dragFromPage = false;
document.addEventListener('dragstart', () => { dragFromPage = true; });
document.addEventListener('dragend', () => { dragFromPage = false; });
const bringsFiles = e => !dragFromPage && e.dataTransfer?.types.includes('Files');
const overEditor = e => activeTab() === 'text' && e.target === $('pasteContent');

window.addEventListener('dragover', e => {
    if (!bringsFiles(e)) return;
    // Also without an upload: the browser would leave the page to open the file
    e.preventDefault();
    const allowed = signedIn && !dialogOpen();
    e.dataTransfer.dropEffect = allowed ? 'copy' : 'none';
    overlay.classList.toggle('hidden', !allowed);
    const single = e.dataTransfer.items.length < 2;
    $('dropMessage').textContent = overEditor(e) && single ? 'Drop to open in the editor' : 'Drop to upload';
});
window.addEventListener('dragleave', e => {
    // null: the pointer left the window
    if (!e.relatedTarget) overlay.classList.add('hidden');
});
window.addEventListener('drop', e => {
    overlay.classList.add('hidden');
    if (!bringsFiles(e)) return;
    e.preventDefault();
    if (!signedIn || dialogOpen()) return;
    goToShare();
    dropFiles(e.dataTransfer, overEditor(e));
});

// Pasted files upload from the Files tab; text pasted into a field stays there
window.addEventListener('paste', e => {
    if (!signedIn || onDeveloperPage() || dialogOpen() || activeTab() !== 'files') return;
    if (typing(e.target) && e.clipboardData.types.includes('text/plain')) return;
    const files = [...e.clipboardData.files].filter(file => file.size > 0);
    if (!files.length) return;
    e.preventDefault();
    addFiles(files);
});

async function checkAuth() {
    try {
        const response = await fetch('/check-auth');
        return Boolean((await response.json()).authenticated);
    } catch (err) {
        console.error('Error checking auth:', err);
        return false;
    }
}

const [authenticated] = await Promise.all([checkAuth(), loadConfig()]);
startComposer();
setSignedIn(authenticated);
