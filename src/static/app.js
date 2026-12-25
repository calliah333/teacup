const dropZone = document.getElementById('dropZone');
const fileInput = document.getElementById('fileInput');
const uploadForm = document.getElementById('uploadForm');
const results = document.getElementById('results');
const loginCard = document.getElementById('loginCard');
const uploadCard = document.getElementById('uploadCard');
const loginForm = document.getElementById('loginForm');
const loginBtn = document.getElementById('loginBtn');
const loginText = document.getElementById('loginText');
const loginSpinner = document.getElementById('loginSpinner');
const loginError = document.getElementById('loginError');
const logoutBtn = document.getElementById('logoutBtn');
const fileSizeError = document.getElementById('fileSizeError');
const permanentInput = document.getElementById('permanent');
const ttlControls = document.getElementById('ttlControls');
const ttlValueInput = document.getElementById('ttlValue');
const ttlUnitSelect = document.getElementById('ttlUnit');
const urlShortenerCard = document.getElementById('urlShortenerCard');
const shortenForm = document.getElementById('shortenForm');
const urlInput = document.getElementById('urlInput');
const customCodeInput = document.getElementById('customCodeInput');
const shortenBtn = document.getElementById('shortenBtn');
const shortenText = document.getElementById('shortenText');
const shortenIcon = document.getElementById('shortenIcon');
const shortenSpinner = document.getElementById('shortenSpinner');
const urlError = document.getElementById('urlError');
const curlCard = document.getElementById('curlCard');
const curlCommand = document.getElementById('curlCommand');
const copyCurlBtn = document.getElementById('copyCurlBtn');
const curlPasteRow = document.getElementById('curlPasteRow');
const curlPasteCommand = document.getElementById('curlPasteCommand');
const copyCurlPasteBtn = document.getElementById('copyCurlPasteBtn');
const maxViewsSelect = document.getElementById('maxViews');
const maxViewsCustom = document.getElementById('maxViewsCustom');
const uploadModeSwitch = document.getElementById('uploadModeSwitch');
const pastePanel = document.getElementById('pastePanel');
const pasteContent = document.getElementById('pasteContent');
const pasteFilename = document.getElementById('pasteFilename');
const pasteLanguage = document.getElementById('pasteLanguage');
const pasteEncrypt = document.getElementById('pasteEncrypt');
const pasteEncryptHint = document.getElementById('pasteEncryptHint');
const pasteStats = document.getElementById('pasteStats');
const pasteNotice = document.getElementById('pasteNotice');
const pasteBtn = document.getElementById('pasteBtn');
const urlTtlSelect = document.getElementById('urlTtl');

// Commands shown with masked credentials; the copy buttons use the real ones
const MASKED_AUTH = '********:********';
let curlAuth = 'username:password';
function curlCommands(auth) {
    return {
        upload: `curl -u '${auth}' -F 'file=@./path/to/file' ${location.origin}/upload`,
        paste: `cmd | curl -T - -u '${auth}' ${location.origin}/paste`,
    };
}
function renderCurlCommands() {
    const shown = curlCommands(MASKED_AUTH);
    curlCommand.textContent = shown.upload;
    curlPasteCommand.textContent = shown.paste;
}
renderCurlCommands();
async function refreshCurlCredentials() {
    const response = await fetch('/api/curl-credentials', { method: 'POST' });
    if (!response.ok) return;
    const credentials = await response.json();
    curlAuth = `${credentials.username}:${credentials.password}`;
}
for (const [btn, kind] of [[copyCurlBtn, 'upload'], [copyCurlPasteBtn, 'paste']]) {
    btn.addEventListener('click', async () => {
        await navigator.clipboard.writeText(curlCommands(curlAuth)[kind]);
        btn.textContent = 'Copied!';
        setTimeout(() => btn.textContent = 'Copy command', 1500);
    });
}
// Admin panel elements
const adminCard = document.getElementById('adminCard');
const filesTab = document.getElementById('filesTab');
const urlsTab = document.getElementById('urlsTab');
const filesTabContent = document.getElementById('filesTabContent');
const urlsTabContent = document.getElementById('urlsTabContent');
const keysTab = document.getElementById('keysTab');
const keysTabContent = document.getElementById('keysTabContent');
const filesList = document.getElementById('filesList');
const urlsList = document.getElementById('urlsList');
const filesCount = document.getElementById('filesCount');
const urlsCount = document.getElementById('urlsCount');
const refreshFilesBtn = document.getElementById('refreshFilesBtn');
const refreshUrlsBtn = document.getElementById('refreshUrlsBtn');
const shortenResult = document.getElementById('shortenResult');
const filesSearch = document.getElementById('filesSearch');
const urlsSearch = document.getElementById('urlsSearch');
const statsStrip = document.getElementById('statsStrip');
const filesSelectAll = document.getElementById('filesSelectAll');
const urlsSelectAll = document.getElementById('urlsSelectAll');
const filesBulkBar = document.getElementById('filesBulkBar');
const urlsBulkBar = document.getElementById('urlsBulkBar');
const filesBulkStatus = document.getElementById('filesBulkStatus');
const urlsBulkStatus = document.getElementById('urlsBulkStatus');

const COPY_ICON = `<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M8 16H6a2 2 0 01-2-2V6a2 2 0 012-2h8a2 2 0 012 2v2m-6 12h8a2 2 0 002-2v-8a2 2 0 00-2-2h-8a2 2 0 00-2 2v8a2 2 0 002 2z"></path></svg>`;
const CHECK_ICON = `<svg class="w-4 h-4 text-green-600 dark:text-green-400" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 13l4 4L19 7"></path></svg>`;
const VIEW_ICON = `<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 12a3 3 0 11-6 0 3 3 0 016 0z"></path><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M2.458 12C3.732 7.943 7.523 5 12 5c4.478 0 8.268 2.943 9.542 7-1.274 4.057-5.064 7-9.542 7-4.477 0-8.268-2.943-9.542-7z"></path></svg>`;
const TRASH_ICON = `<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"></path></svg>`;
const CLOCK_ICON = `<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 8v4l3 3m6-3a9 9 0 11-18 0 9 9 0 0118 0z"></path></svg>`;
const QR_ICON = `<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 4h6v6H4zM14 4h6v6h-6zM4 14h6v6H4zM14 14h2v2h-2zM18 14h2v2h-2zM14 18h2v2h-2zM18 18h2v2h-2z"></path></svg>`;
const LOCK_ICON = `<svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 15v2m-6 4h12a2 2 0 002-2v-6a2 2 0 00-2-2H6a2 2 0 00-2 2v6a2 2 0 002 2zm10-10V7a4 4 0 00-8 0v4h8z"></path></svg>`;
const THEME_ICONS = {
    system: `<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9.75 17L9 20l-1 1h8l-1-1-.75-3M3 13h18M5 17h14a2 2 0 002-2V5a2 2 0 00-2-2H5a2 2 0 00-2 2v10a2 2 0 002 2z"></path></svg>`,
    light: `<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 3v1m0 16v1m9-9h-1M4 12H3m15.364 6.364l-.707-.707M6.343 6.343l-.707-.707m12.728 0l-.707.707M6.343 17.657l-.707.707M16 12a4 4 0 11-8 0 4 4 0 018 0z"></path></svg>`,
    dark: `<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M20.354 15.354A9 9 0 018.646 3.646 9.003 9.003 0 0012 21a9.003 9.003 0 008.354-5.646z"></path></svg>`,
};
const ICON_BUTTON = 'p-1.5 rounded text-muted-foreground hover:text-foreground hover:bg-accent transition-colors';
const DELETE_BUTTON = 'p-1.5 rounded text-muted-foreground hover:text-destructive hover:bg-destructive/10 transition-colors';
const DISABLED_BUTTON = 'p-1.5 rounded text-muted-foreground opacity-30 cursor-not-allowed';
let adminFiles = [];
let adminUrls = [];

function copyButton(text, title = 'Copy link') {
    return `<button type="button" data-copy="${escapeHtml(text)}" class="${ICON_BUTTON}" title="${escapeHtml(title)}" aria-label="${escapeHtml(title)}">${COPY_ICON}</button>`;
}

// Opens the QR modal for url; note explains caveats such as a missing decryption key
function qrButton(url, note = '') {
    return `<button type="button" data-qr="${escapeHtml(url)}" data-qr-note="${escapeHtml(note)}" class="${ICON_BUTTON}" title="Show QR code" aria-label="Show QR code">${QR_ICON}</button>`;
}

// Badge colors with dark-mode variants
const BADGE = {
    blue: 'bg-blue-100 text-blue-900 dark:bg-blue-500/15 dark:text-blue-300',
    amber: 'bg-amber-100 text-amber-900 dark:bg-amber-500/15 dark:text-amber-300',
    slate: 'bg-slate-100 text-slate-600 dark:bg-slate-500/20 dark:text-slate-300',
    violet: 'bg-violet-100 text-violet-900 dark:bg-violet-500/15 dark:text-violet-300',
    rose: 'bg-rose-100 text-rose-900 dark:bg-rose-500/15 dark:text-rose-300',
    emerald: 'bg-emerald-100 text-emerald-900 dark:bg-emerald-500/15 dark:text-emerald-300',
};

function badge(label, classes, icon = '') {
    return `<span class="inline-flex items-center gap-1 whitespace-nowrap px-2 py-0.5 rounded-full text-xs font-medium ${classes}">${icon}${escapeHtml(label)}</span>`;
}

// Time-left badge; remaining === null means it never expires
function expiryBadge(remaining, neverLabel) {
    if (remaining === null) return badge(neverLabel, BADGE.blue);
    if (remaining > 0) return badge(`${formatDuration(remaining)} left`, BADGE.amber);
    return badge('Expired', BADGE.slate);
}

// "12 views" for unlimited files, "1/5 views" for view-limited ones
function viewsBadge(file) {
    const views = file.views || 0;
    if (file.max_views > 0) {
        return badge(`${views}/${file.max_views} views`, BADGE.rose);
    }
    return views > 0 ? badge(`${views} ${views === 1 ? 'view' : 'views'}`, BADGE.slate) : '';
}

function formatBytes(bytes) {
    if (bytes < 1024) return `${bytes} B`;
    const units = ['KB', 'MB', 'GB', 'TB'];
    let value = bytes / 1024;
    let unit = 0;
    while (value >= 1024 && unit < units.length - 1) {
        value /= 1024;
        unit++;
    }
    return `${value < 10 ? value.toFixed(1) : Math.round(value)} ${units[unit]}`;
}

// Any element with data-copy copies its value and briefly shows a check mark
document.addEventListener('click', async (e) => {
    const btn = e.target.closest('[data-copy]');
    if (!btn) return;
    try {
        await navigator.clipboard.writeText(btn.dataset.copy);
    } catch (err) {
        console.error('Failed to copy to clipboard:', err);
        return;
    }
    btn.innerHTML = CHECK_ICON;
    setTimeout(() => { btn.innerHTML = COPY_ICON; }, 1200);
});

// Theme: "light", "dark" or "system" in localStorage; absent means light
const THEME_KEY = 'teacup-theme';
const THEME_ORDER = ['light', 'dark', 'system'];
const themeBtn = document.getElementById('themeBtn');
const systemDark = matchMedia('(prefers-color-scheme: dark)');

function storedTheme() {
    try {
        const theme = localStorage.getItem(THEME_KEY);
        return THEME_ORDER.includes(theme) ? theme : 'light';
    } catch (err) {
        return 'light';
    }
}

// Held in memory too so the toggle still works when storage is blocked
let themeChoice = storedTheme();

function applyTheme() {
    const dark = themeChoice === 'dark' || (themeChoice === 'system' && systemDark.matches);
    document.documentElement.classList.toggle('dark', dark);
    const label = `Theme: ${themeChoice} (click to change)`;
    themeBtn.innerHTML = THEME_ICONS[themeChoice];
    themeBtn.title = label;
    themeBtn.setAttribute('aria-label', label);
}

themeBtn.addEventListener('click', () => {
    themeChoice = THEME_ORDER[(THEME_ORDER.indexOf(themeChoice) + 1) % THEME_ORDER.length];
    try {
        localStorage.setItem(THEME_KEY, themeChoice);
    } catch (err) {
        // Storage blocked: the choice lasts for this page only
    }
    applyTheme();
});
systemDark.addEventListener('change', applyTheme);
// Keep other open tabs in sync
window.addEventListener('storage', (e) => {
    if (e.key !== THEME_KEY && e.key !== null) return;
    themeChoice = storedTheme();
    applyTheme();
});
applyTheme();

// QR code modal
const qrModal = document.getElementById('qrModal');
const qrCanvas = document.getElementById('qrCanvas');
const qrUrl = document.getElementById('qrUrl');
const qrNote = document.getElementById('qrNote');
const qrError = document.getElementById('qrError');
const qrDownloadBtn = document.getElementById('qrDownloadBtn');
const qrCloseBtn = document.getElementById('qrCloseBtn');

// Draws text as a QR code: black modules on white with the standard 4-module quiet zone
function drawQr(text) {
    if (typeof qrcode !== 'function') {
        throw new Error('the QR code library failed to load');
    }
    qrcode.stringToBytes = qrcode.stringToBytesFuncs['UTF-8'];
    const qr = qrcode(0, 'M');
    qr.addData(text);
    qr.make();
    const margin = 4;
    const modules = qr.getModuleCount();
    const scale = Math.max(4, Math.floor(288 / (modules + 2 * margin)));
    const size = (modules + 2 * margin) * scale;
    qrCanvas.width = size;
    qrCanvas.height = size;
    const ctx = qrCanvas.getContext('2d');
    ctx.fillStyle = '#fff';
    ctx.fillRect(0, 0, size, size);
    ctx.fillStyle = '#000';
    for (let row = 0; row < modules; row++) {
        for (let col = 0; col < modules; col++) {
            if (qr.isDark(row, col)) {
                ctx.fillRect((col + margin) * scale, (row + margin) * scale, scale, scale);
            }
        }
    }
}

function openQrModal(url, note) {
    qrUrl.textContent = url;
    qrNote.textContent = note;
    qrNote.classList.toggle('hidden', !note);
    // Name the PNG after the link's last path segment (hash or short code)
    const slug = new URL(url, location.origin).pathname.split('/').filter(Boolean).pop() || 'link';
    qrDownloadBtn.dataset.filename = `teacup-${slug.replace(/[^\w.-]/g, '_')}-qr.png`;
    try {
        drawQr(url);
        qrCanvas.classList.remove('hidden');
        qrError.classList.add('hidden');
        qrDownloadBtn.disabled = false;
    } catch (err) {
        qrError.textContent = `Couldn't draw the QR code: ${err.message}`;
        qrError.classList.remove('hidden');
        qrCanvas.classList.add('hidden');
        qrDownloadBtn.disabled = true;
    }
    qrModal.classList.remove('hidden');
    qrCloseBtn.focus();
}

function closeQrModal() {
    qrModal.classList.add('hidden');
}

qrDownloadBtn.addEventListener('click', () => {
    qrCanvas.toBlob((blob) => {
        const link = document.createElement('a');
        link.href = URL.createObjectURL(blob);
        link.download = qrDownloadBtn.dataset.filename;
        link.click();
        setTimeout(() => URL.revokeObjectURL(link.href), 1000);
    }, 'image/png');
});
qrCloseBtn.addEventListener('click', closeQrModal);
qrModal.addEventListener('click', (e) => {
    if (e.target === qrModal) closeQrModal();
});
document.addEventListener('click', (e) => {
    const btn = e.target.closest('[data-qr]');
    if (btn) openQrModal(btn.dataset.qr, btn.dataset.qrNote || '');
});

function formatDuration(seconds) {
    const days = Math.floor(seconds / 86400);
    const hours = Math.floor((seconds % 86400) / 3600);
    const minutes = Math.floor((seconds % 3600) / 60);
    if (days > 0) return hours > 0 ? `${days}d ${hours}h` : `${days}d`;
    if (hours > 0) return minutes > 0 ? `${hours}h ${minutes}m` : `${hours}h`;
    return `${Math.max(minutes, 1)}m`;
}

function formatDate(value) {
    return new Date(value).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

// File viewer modal elements
const fileViewerModal = document.getElementById('fileViewerModal');
const fileViewerContent = document.getElementById('fileViewerContent');
const fileViewerName = document.getElementById('fileViewerName');
const fileViewerDownloadLink = document.getElementById('fileViewerDownloadLink');

// Change expiry modal elements
const expiryModal = document.getElementById('expiryModal');
const expiryForm = document.getElementById('expiryForm');
const expiryFileName = document.getElementById('expiryFileName');
const expiryTtlControls = document.getElementById('expiryTtlControls');
const expiryValueInput = document.getElementById('expiryValue');
const expiryUnitSelect = document.getElementById('expiryUnit');
const expiryPermanentRow = document.getElementById('expiryPermanentRow');
const expiryPermanentInput = document.getElementById('expiryPermanent');
const expiryTitle = document.getElementById('expiryTitle');
const expiryError = document.getElementById('expiryError');
const expirySaveBtn = document.getElementById('expirySaveBtn');

let MAX_FILE_SIZE = 100 * 1024 * 1024; // 100 MB in bytes (default)
let MAX_FILES_PER_REQUEST = 20;
let DEFAULT_TTL_SECONDS = 3 * 3600;
let PERMANENT_ALLOWED = true;
let MAX_VIEWS_LIMIT = 1000;

let isAuthenticated = false;

const UNIT_SECONDS = { minutes: 60, hours: 3600, days: 86400 };

// Set an expiry input pair to a duration in seconds, using the largest whole unit
function setTtlInput(valueInput, unitSelect, seconds) {
    if (seconds % 86400 === 0) {
        valueInput.value = seconds / 86400;
        unitSelect.value = 'days';
    } else if (seconds % 3600 === 0) {
        valueInput.value = seconds / 3600;
        unitSelect.value = 'hours';
    } else {
        valueInput.value = Math.max(1, Math.round(seconds / 60));
        unitSelect.value = 'minutes';
    }
}

// Duration in seconds from an expiry input pair; 0 when invalid
function readTtlSeconds(valueInput, unitSelect) {
    const val = parseInt(valueInput.value, 10);
    return isNaN(val) || val <= 0 ? 0 : val * UNIT_SECONDS[unitSelect.value];
}

// Dim and lock the TTL controls while "Keep forever" is checked
function toggleTtlControls(controls, disabled) {
    controls.classList.toggle('opacity-50', disabled);
    controls.classList.toggle('pointer-events-none', disabled);
}

// View limit from the max views control: 0 = unlimited, null = invalid custom value
function readMaxViews() {
    if (maxViewsSelect.value !== 'custom') return Number(maxViewsSelect.value);
    const n = Number(maxViewsCustom.value);
    return Number.isInteger(n) && n >= 1 && n <= MAX_VIEWS_LIMIT ? n : null;
}

// Shows why the custom view limit was rejected; returns false so callers can bail out
function rejectMaxViews() {
    results.innerHTML = errorBox('Invalid max views', `Enter a whole number from 1 to ${MAX_VIEWS_LIMIT}.`);
    maxViewsCustom.focus();
    return false;
}

// Show the number box only for "Custom…"; disabled while hidden so a stale
// invalid value can't block form validation
function syncMaxViewsInput() {
    const custom = maxViewsSelect.value === 'custom';
    maxViewsCustom.classList.toggle('hidden', !custom);
    maxViewsCustom.disabled = !custom;
    return custom;
}
maxViewsSelect.addEventListener('change', () => {
    if (syncMaxViewsInput()) maxViewsCustom.focus();
});
// The browser may restore the select's value on reload
syncMaxViewsInput();

// Expiry and view-limit fields shared by file uploads and pastes;
// false (after showing an error) when the view limit is invalid
function appendUploadOptions(formData) {
    const maxViews = readMaxViews();
    if (maxViews === null) return rejectMaxViews();
    if (permanentInput.checked) {
        formData.append('permanent', 'true');
    } else {
        const seconds = readTtlSeconds(ttlValueInput, ttlUnitSelect);
        if (seconds > 0) {
            formData.append('ttl_seconds', String(seconds));
        }
    }
    if (maxViews > 0) {
        formData.append('max_views', String(maxViews));
    }
    return true;
}

// Fetch server limits and defaults
async function loadConfig() {
    try {
        const response = await fetch('/api/capabilities');
        const data = await response.json();
        MAX_FILE_SIZE = data.maxFileSizeBytes;
        MAX_FILES_PER_REQUEST = data.maxFilesPerRequest;
        document.getElementById('maxFileSizeDisplay').textContent = data.maxFileSizeBytes / (1 << 20);
        document.getElementById('maxFilesDisplay').textContent = data.maxFilesPerRequest;
        if (data.maxTtlSeconds) {
            const maxTtlHint = document.getElementById('maxTtlHint');
            maxTtlHint.textContent = `(max ${formatDuration(data.maxTtlSeconds)})`;
            maxTtlHint.classList.remove('hidden');
        }
        DEFAULT_TTL_SECONDS = data.defaultTtlSeconds;
        setTtlInput(ttlValueInput, ttlUnitSelect, data.defaultTtlSeconds);
        PERMANENT_ALLOWED = data.permanentAllowed;
        if (!data.permanentAllowed) {
            permanentInput.checked = false;
            document.getElementById('permanentRow').classList.add('hidden');
            expiryPermanentRow.classList.add('hidden');
        }
        if (data.maxViewsLimit) {
            MAX_VIEWS_LIMIT = data.maxViewsLimit;
            maxViewsCustom.max = data.maxViewsLimit;
        }
        updatePasteStats();
    } catch (err) {
        console.error('Error loading config:', err);
    }
}

// Check authentication status on page load
async function checkAuth() {
    try {
        const response = await fetch('/check-auth');
        const data = await response.json();
        isAuthenticated = data.authenticated || false;
        updateUI();
    } catch (err) {
        console.error('Error checking auth:', err);
        isAuthenticated = false;
        updateUI();
    }
}

function updateUI() {
    if (isAuthenticated) {
        loginCard.classList.add('hidden');
        uploadCard.classList.remove('hidden');
        curlCard.classList.remove('hidden');
        urlShortenerCard.classList.remove('hidden');
        adminCard.classList.remove('hidden');
        logoutBtn.classList.remove('hidden');
        // Load admin data when authenticated
        loadFiles();
        loadURLs();
        loadKeys();
        refreshCurlCredentials();
    } else {
        loginCard.classList.remove('hidden');
        uploadCard.classList.add('hidden');
        curlCard.classList.add('hidden');
        urlShortenerCard.classList.add('hidden');
        adminCard.classList.add('hidden');
        logoutBtn.classList.add('hidden');
        results.innerHTML = '';
        shortenResult.innerHTML = '';
        hideKeyReveal();
    }
}

// Toggle TTL controls when permanent is checked
permanentInput.addEventListener('change', () => toggleTtlControls(ttlControls, permanentInput.checked));


// Login form handler
loginForm.addEventListener('submit', async (e) => {
    e.preventDefault();

    const username = document.getElementById('username').value;
    const password = document.getElementById('password').value;

    loginBtn.disabled = true;
    loginText.textContent = 'Logging in...';
    loginSpinner.classList.remove('hidden');
    loginError.classList.add('hidden');

    try {
        const response = await fetch('/login', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
            },
            body: JSON.stringify({ username, password }),
        });

        const data = await response.json();

        if (data.success) {
            isAuthenticated = true;
            updateUI();
            document.getElementById('username').value = '';
            document.getElementById('password').value = '';
        } else {
            loginError.textContent = data.error || 'Login failed';
            loginError.classList.remove('hidden');
        }
    } catch (err) {
        loginError.textContent = 'Login failed: ' + err.message;
        loginError.classList.remove('hidden');
    } finally {
        loginBtn.disabled = false;
        loginText.textContent = 'Login';
        loginSpinner.classList.add('hidden');
    }
});

// Logout handler
logoutBtn.addEventListener('click', async () => {
    try {
        await fetch('/logout', { method: 'POST' });
        isAuthenticated = false;
        updateUI();
    } catch (err) {
        console.error('Logout error:', err);
    }
});

// Click to select files
dropZone.addEventListener('click', () => {
    fileInput.click();
});

// Auto-upload when files are selected
fileInput.addEventListener('change', () => {
    fileSizeError.classList.add('hidden');
    // Automatically trigger upload when files are selected
    if (fileInput.files.length > 0) {
        uploadForm.dispatchEvent(new Event('submit', { cancelable: true }));
    }
});

// Add visual feedback when paste is ready
// Make the drop zone focusable to improve paste UX
dropZone.setAttribute('tabindex', '0');
dropZone.addEventListener('focus', () => {
    dropZone.classList.add('ring-2', 'ring-ring', 'ring-offset-2');
});
dropZone.addEventListener('blur', () => {
    dropZone.classList.remove('ring-2', 'ring-ring', 'ring-offset-2');
});

// Also listen for paste on the window to catch all paste events
window.addEventListener('paste', async (e) => {
    // Only handle paste if user is authenticated and upload card is visible
    if (!isAuthenticated || uploadCard.classList.contains('hidden')) {
        return;
    }

    // Check if clipboardData is available
    if (!e.clipboardData) {
        return;
    }

    // Pasted files upload only in Files mode; text pasted into a field stays in that field
    if (uploadMode !== 'files') {
        return;
    }
    if (e.target.closest?.('input, textarea') && e.clipboardData.types.includes('text/plain')) {
        return;
    }

    const items = e.clipboardData.items;
    if (!items || items.length === 0) {
        return;
    }

    const files = [];
    for (let i = 0; i < items.length; i++) {
        const item = items[i];
        // Check if the item is a file
        if (item.kind === 'file') {
            try {
                const file = item.getAsFile();
                if (file && file.size > 0) {
                    files.push(file);
                }
            } catch (err) {
                console.error('Error getting file from clipboard:', err);
            }
        }
    }

    if (files.length > 0) {
        e.preventDefault();
        e.stopPropagation();

        // Create new DataTransfer with pasted files
        const dt = new DataTransfer();

        // Add pasted files
        for (let file of files) {
            dt.items.add(file);
        }

        fileInput.files = dt.files;

        // Automatically trigger upload
        uploadForm.dispatchEvent(new Event('submit', { cancelable: true }));
    }
});

// Drag and drop handlers
dropZone.addEventListener('dragover', (e) => {
    e.preventDefault();
    dropZone.classList.add('border-primary', 'bg-accent/50');
    dropZone.classList.remove('border-input');
});

dropZone.addEventListener('dragleave', (e) => {
    e.preventDefault();
    dropZone.classList.remove('border-primary', 'bg-accent/50');
    dropZone.classList.add('border-input');
});

dropZone.addEventListener('drop', (e) => {
    e.preventDefault();
    dropZone.classList.remove('border-primary', 'bg-accent/50');
    dropZone.classList.add('border-input');

    const files = e.dataTransfer.files;
    if (files.length > 0) {
        const dt = new DataTransfer();
        for (let file of files) {
            dt.items.add(file);
        }
        fileInput.files = dt.files;
        uploadForm.dispatchEvent(new Event('submit', { cancelable: true }));
    }
});

// File count and size validation
function validateFiles(files) {
    const errors = [];
    if (files.length > MAX_FILES_PER_REQUEST) {
        errors.push(`${files.length} files selected (max ${MAX_FILES_PER_REQUEST} per upload)`);
    }
    for (let file of files) {
        if (file.size > MAX_FILE_SIZE) {
            const sizeMB = (file.size / (1024 * 1024)).toFixed(2);
            errors.push(`${file.name}: ${sizeMB} MB (max ${(MAX_FILE_SIZE / (1024 * 1024))} MB)`);
        }
    }
    return errors;
}

function errorBox(title, message) {
    return `
        <div class="bg-destructive/10 border-destructive/50 text-destructive rounded-lg border p-4">
            <p class="font-medium">${escapeHtml(title)}</p>
            ${message ? `<p class="text-sm mt-1">${escapeHtml(message)}</p>` : ''}
        </div>
    `;
}

const STORAGE_FULL_MESSAGE = 'The server has reached its storage limit. Delete some files to free space, or ask the admin to raise MAX_STORAGE_MB.';

// Success card listing created links ({ filename, url, hint? })
function resultCard(title, note, items) {
    return `
        <div class="bg-card text-card-foreground rounded-lg border border-border shadow-sm p-6">
            <div class="flex items-center justify-between gap-3 mb-4">
                <h3 class="text-lg font-semibold flex items-center">
                    <svg class="w-5 h-5 mr-2 text-green-600 dark:text-green-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                        <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z"></path>
                    </svg>
                    ${escapeHtml(title)}
                </h3>
                <span class="text-xs text-muted-foreground">${escapeHtml(note)}</span>
            </div>
            <div class="space-y-2">
                ${items.map(item => `
                    <div class="bg-accent rounded-md px-4 py-3 border border-border flex items-center gap-3">
                        <div class="flex-1 min-w-0">
                            <p class="text-sm font-medium text-foreground truncate">${escapeHtml(item.filename)}</p>
                            <a href="${escapeHtml(item.url)}" target="_blank" rel="noopener noreferrer" class="text-sm text-primary hover:underline font-mono break-all">${escapeHtml(item.url)}</a>
                            ${item.hint ? `<p class="text-xs text-muted-foreground mt-1 flex items-start gap-1">${LOCK_ICON}<span>${escapeHtml(item.hint)}</span></p>` : ''}
                        </div>
                        ${qrButton(item.url)}
                        ${copyButton(item.url)}
                    </div>
                `).join('')}
            </div>
        </div>
    `;
}

// Upload mode switch: "files" (drop zone) or "text" (paste form)
let uploadMode = 'files';
function setUploadMode(mode) {
    uploadMode = mode;
    for (const option of uploadModeSwitch.querySelectorAll('[data-mode]')) {
        const active = option.dataset.mode === mode;
        option.setAttribute('aria-pressed', String(active));
        for (const c of ['bg-background', 'text-foreground', 'shadow-sm']) option.classList.toggle(c, active);
        for (const c of ['text-muted-foreground', 'hover:text-foreground']) option.classList.toggle(c, !active);
    }
    dropZone.classList.toggle('hidden', mode !== 'files');
    pastePanel.classList.toggle('hidden', mode !== 'text');
    curlPasteRow.classList.toggle('hidden', mode !== 'text');
    fileSizeError.classList.add('hidden');
}
uploadModeSwitch.addEventListener('click', (e) => {
    const btn = e.target.closest('[data-mode]');
    if (!btn) return;
    setUploadMode(btn.dataset.mode);
    if (uploadMode === 'text') pasteContent.focus();
});

// Paste languages as [extension, label]; the viewer highlights by the filename's extension
const PASTE_LANGUAGES = [
    ['txt', 'Plain text'], ['sh', 'Bash / Shell'], ['c', 'C'], ['cpp', 'C++'], ['cs', 'C#'],
    ['css', 'CSS'], ['diff', 'Diff'], ['go', 'Go'], ['graphql', 'GraphQL'], ['html', 'HTML'],
    ['ini', 'INI'], ['java', 'Java'], ['js', 'JavaScript'], ['json', 'JSON'], ['kt', 'Kotlin'],
    ['lua', 'Lua'], ['md', 'Markdown'], ['pl', 'Perl'], ['php', 'PHP'], ['py', 'Python'],
    ['r', 'R'], ['rb', 'Ruby'], ['rs', 'Rust'], ['scss', 'SCSS'], ['sql', 'SQL'],
    ['swift', 'Swift'], ['toml', 'TOML'], ['ts', 'TypeScript'], ['xml', 'XML'], ['yaml', 'YAML'],
];
// Other extensions of the same languages, so typed filenames still select them
const LANGUAGE_ALIASES = {
    bash: 'sh', zsh: 'sh', h: 'c', cc: 'cpp', cxx: 'cpp', hpp: 'cpp', htm: 'html',
    mjs: 'js', cjs: 'js', jsx: 'js', tsx: 'ts', markdown: 'md', yml: 'yaml',
    text: 'txt', log: 'txt', patch: 'diff', py3: 'py',
};
const PASTE_LANGUAGE_EXTS = new Set(PASTE_LANGUAGES.map(([ext]) => ext));
// "Other" stays out of the list but shows when the filename has an unknown extension
pasteLanguage.innerHTML = `<option value="" hidden>Other</option>` +
    PASTE_LANGUAGES.map(([ext, label]) => `<option value="${ext}">${escapeHtml(label)}</option>`).join('');
pasteLanguage.value = 'txt';

function filenameExtension(name) {
    const dot = name.lastIndexOf('.');
    return dot > 0 ? name.slice(dot + 1).toLowerCase() : '';
}

// Select the language matching the filename; no extension means the server's .txt
function syncLanguage() {
    const ext = filenameExtension(pasteFilename.value.trim());
    if (!ext) {
        pasteLanguage.value = 'txt';
        return;
    }
    const language = LANGUAGE_ALIASES[ext] || ext;
    pasteLanguage.value = PASTE_LANGUAGE_EXTS.has(language) ? language : '';
}

// Choosing a language sets or replaces the filename's extension
pasteLanguage.addEventListener('change', () => {
    const ext = pasteLanguage.value;
    if (!ext) return;
    const name = pasteFilename.value.trim();
    const dot = name.lastIndexOf('.');
    const base = (dot > 0 ? name.slice(0, dot) : name) || 'paste';
    pasteFilename.value = `${base}.${ext}`;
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
// iv || AES-GCM(JSON {filename, content}) || tag
function encryptedPayloadSize(filename, contentJsonLength) {
    const wrapper = new TextEncoder().encode(`{"filename":${JSON.stringify(filename)},"content":""}`).length;
    return Math.ceil((12 + wrapper + contentJsonLength + 16) * 4 / 3);
}

let pasteBusy = false;

// Refresh the line/byte counter and lock submission while over the size limit
function updatePasteStats() {
    const { bytes, json, lines } = measureText(pasteContent.value);
    const encrypted = pasteEncrypt.checked;
    const size = encrypted ? encryptedPayloadSize(pasteFilename.value.trim(), json) : bytes;
    const over = size > MAX_FILE_SIZE;
    let text = `${lines} ${lines === 1 ? 'line' : 'lines'} · ${formatBytes(bytes)}`;
    if (encrypted && bytes > 0) text += ` (${formatBytes(size)} encrypted)`;
    if (over) text += ` · over the ${formatBytes(MAX_FILE_SIZE)} limit`;
    pasteStats.textContent = text;
    pasteStats.classList.toggle('text-destructive', over);
    pasteStats.classList.toggle('font-medium', over);
    pasteStats.classList.toggle('text-muted-foreground', !over);
    pasteBtn.disabled = pasteBusy || over;
    pasteBtn.title = over ? `Pastes are limited to ${formatBytes(MAX_FILE_SIZE)}` : '';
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

function showPasteNotice(message) {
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

function clearDraft() {
    clearTimeout(draftTimer);
    try {
        localStorage.removeItem(DRAFT_KEY);
    } catch (err) {
        // Storage blocked: nothing was saved either
    }
}

// Restores a saved draft; true when it had content
function restoreDraft() {
    let draft;
    try {
        draft = JSON.parse(localStorage.getItem(DRAFT_KEY));
    } catch (err) {
        return false;
    }
    if (!draft || typeof draft !== 'object') return false;
    pasteContent.value = typeof draft.content === 'string' ? draft.content : '';
    pasteFilename.value = typeof draft.filename === 'string' ? draft.filename : '';
    syncLanguage();
    if (typeof draft.language === 'string' && PASTE_LANGUAGE_EXTS.has(draft.language)) {
        pasteLanguage.value = draft.language;
    }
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
        if (!pasteBtn.disabled) uploadForm.requestSubmit();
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
    if (file.size > MAX_FILE_SIZE) {
        throw new Error(`${file.name} is ${formatBytes(file.size)}; pastes are limited to ${formatBytes(MAX_FILE_SIZE)}.`);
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
    syncLanguage();
    updatePasteStats();
    saveDraft();
}

function hasDraggedFiles(e) {
    return e.dataTransfer && Array.from(e.dataTransfer.types).includes('Files');
}
pasteContent.addEventListener('dragover', (e) => {
    if (!hasDraggedFiles(e)) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'copy';
    pasteContent.classList.add('ring-2', 'ring-ring');
});
pasteContent.addEventListener('dragleave', () => pasteContent.classList.remove('ring-2', 'ring-ring'));
pasteContent.addEventListener('drop', async (e) => {
    if (!hasDraggedFiles(e)) return;
    e.preventDefault();
    pasteContent.classList.remove('ring-2', 'ring-ring');
    const files = e.dataTransfer.files;
    if (!files.length) return;
    try {
        await loadTextFile(files[0]);
        showPasteNotice(files.length > 1 ? `Loaded ${files[0].name}; drop one file at a time to paste the others.` : '');
        pasteContent.focus();
    } catch (err) {
        showPasteNotice(err.message);
    }
});

// End-to-end encryption (see the paste viewer for the matching decryption):
// AES-GCM-256 over JSON {filename, content}; stored as base64url(iv || ciphertext),
// with the key only in the share link's fragment
const ENCRYPTION_AVAILABLE = Boolean(window.isSecureContext && window.crypto && crypto.subtle);
if (!ENCRYPTION_AVAILABLE) {
    pasteEncrypt.disabled = true;
    pasteEncrypt.parentElement.classList.add('opacity-50');
    pasteEncrypt.parentElement.title = 'Encryption needs HTTPS (or localhost)';
}
pasteEncrypt.addEventListener('change', () => {
    pasteEncryptHint.classList.toggle('hidden', !pasteEncrypt.checked);
    updatePasteStats();
});

function base64url(bytes) {
    let binary = '';
    for (let i = 0; i < bytes.length; i += 0x8000) {
        binary += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000));
    }
    return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

async function encryptPaste(filename, content) {
    const rawKey = crypto.getRandomValues(new Uint8Array(32));
    const iv = crypto.getRandomValues(new Uint8Array(12));
    const key = await crypto.subtle.importKey('raw', rawKey, 'AES-GCM', false, ['encrypt']);
    const plaintext = new TextEncoder().encode(JSON.stringify({ filename, content }));
    const ciphertext = new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, key, plaintext));
    const payload = new Uint8Array(iv.length + ciphertext.length);
    payload.set(iv);
    payload.set(ciphertext, iv.length);
    return { content: base64url(payload), key: base64url(rawKey) };
}

async function createPaste() {
    const content = pasteContent.value;
    if (!content.trim()) {
        pasteContent.focus();
        return;
    }
    if (pasteBusy || updatePasteStats().over) return;

    const formData = new FormData();
    if (!appendUploadOptions(formData)) return;
    const filename = pasteFilename.value.trim();
    const encrypted = pasteEncrypt.checked;

    pasteBusy = true;
    updatePasteStats();
    try {
        let key = '';
        if (encrypted) {
            const sealed = await encryptPaste(filename, content);
            formData.append('content', sealed.content);
            formData.append('encrypted', 'true');
            key = sealed.key;
        } else {
            formData.append('content', content);
            if (filename) {
                formData.append('filename', filename);
            }
        }

        // Sent urlencoded: multipart encoding would turn every "\n" in the content into "\r\n"
        const response = await fetch('/paste', { method: 'POST', body: new URLSearchParams(formData) });
        if (response.status === 401) {
            isAuthenticated = false;
            updateUI();
            results.innerHTML = errorBox('Session expired', 'Please login again to create pastes.');
            return;
        }
        if (response.status === 507) {
            results.innerHTML = errorBox('Storage is full', STORAGE_FULL_MESSAGE);
            return;
        }

        let data;
        try {
            data = await response.json();
        } catch (err) {
            data = { error: `Server error (${response.status})` };
        }
        if (!data.success) {
            results.innerHTML = errorBox('Paste failed', data.error || 'Unknown error occurred');
            return;
        }

        const url = key ? `${data.url}#${key}` : data.url;
        navigator.clipboard.writeText(url).catch(err => {
            console.error('Failed to copy to clipboard:', err);
        });
        results.innerHTML = resultCard('Paste created', 'Link copied to clipboard', [{
            filename: encrypted ? (filename || 'paste.txt') : data.filename,
            url,
            hint: encrypted ? "End-to-end encrypted. The key is only in this link: the server can't read the paste, and losing the link loses the paste." : '',
        }]);
        pasteContent.value = '';
        clearDraft();
        loadFiles();
    } catch (err) {
        results.innerHTML = errorBox('Paste failed', err.message);
    } finally {
        pasteBusy = false;
        updatePasteStats();
    }
}

// Form submission handler
uploadForm.addEventListener('submit', async (e) => {
    e.preventDefault();

    if (uploadMode === 'text') {
        createPaste();
        return;
    }

    if (!fileInput.files.length) return;

    // Validate file sizes before upload
    const sizeErrors = validateFiles(fileInput.files);
    if (sizeErrors.length > 0) {
        fileSizeError.innerHTML = `
            <p class="font-medium mb-2">Upload limit exceeded:</p>
            <ul class="list-disc list-inside space-y-1">
                ${sizeErrors.map(err => `<li>${escapeHtml(err)}</li>`).join('')}
            </ul>
        `;
        fileSizeError.classList.remove('hidden');
        return;
    }

    fileSizeError.classList.add('hidden');

    // Options first: an invalid view limit stops the upload before it starts
    const formData = new FormData();
    if (!appendUploadOptions(formData)) {
        fileInput.value = '';
        return;
    }

    // Create progress bars for each file
    const filesArray = Array.from(fileInput.files);
    const timestamp = Date.now();
    const fileIds = [];

    let progressHtml = `
        <div class="bg-card text-card-foreground rounded-lg border border-border shadow-sm p-6 mb-4">
            <h3 class="text-lg font-semibold mb-4 flex items-center">
                <svg class="w-5 h-5 mr-2 animate-spin" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                    <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15"></path>
                </svg>
                Uploading...
            </h3>
            <div class="space-y-3">
    `;

    filesArray.forEach((file, index) => {
        const fileId = `file-${index}-${timestamp}`;
        fileIds.push(fileId);
        progressHtml += `
            <div class="bg-accent rounded-md p-4 border border-border" data-file-index="${index}">
                <div class="flex items-start justify-between mb-2">
                    <div class="flex-1 min-w-0">
                        <p class="text-sm font-medium text-foreground truncate">${escapeHtml(file.name)}</p>
                        <p class="text-xs text-muted-foreground mt-1" id="${fileId}-status">Preparing...</p>
                    </div>
                </div>
                <div class="w-full bg-background rounded-full h-2 overflow-hidden">
                    <div class="bg-primary h-2 rounded-full transition-all duration-300 ease-out" id="${fileId}-progress" style="width: 0%"></div>
                </div>
            </div>
        `;
    });

    progressHtml += `
            </div>
        </div>
    `;

    results.innerHTML = progressHtml;

    for (let file of fileInput.files) {
        formData.append('files', file);
    }

    try {
        // Use XMLHttpRequest for progress tracking
        const xhr = new XMLHttpRequest();

        // Track overall upload progress
        xhr.upload.addEventListener('progress', (e) => {
            if (e.lengthComputable) {
                const percentComplete = Math.round((e.loaded / e.total) * 100);

                // Update all progress bars
                fileIds.forEach((fileId) => {
                    const progress = document.getElementById(`${fileId}-progress`);
                    const status = document.getElementById(`${fileId}-status`);
                    if (progress) {
                        progress.style.width = `${percentComplete}%`;
                    }
                    if (status) {
                        status.textContent = `Uploading... ${percentComplete}%`;
                    }
                });
            }
        });

        // Handle completion
        xhr.addEventListener('load', () => {
            // Handle authentication errors
            if (xhr.status === 401) {
                isAuthenticated = false;
                updateUI();
                results.innerHTML = errorBox('Session expired', 'Please login again to upload files.');
                fileInput.value = '';
                return;
            }

            let data;
            try {
                data = JSON.parse(xhr.responseText);
            } catch (err) {
                data = null;
            }

            // Nothing stored because the server hit its storage cap
            if (xhr.status === 507 && !data?.files?.length) {
                results.innerHTML = errorBox('Storage is full', STORAGE_FULL_MESSAGE);
                fileInput.value = '';
                loadStats();
                return;
            }
            if (!data) {
                results.innerHTML = errorBox('Upload failed', xhr.status >= 200 && xhr.status < 300 ? 'Failed to parse server response' : `Server error (${xhr.status})`);
                fileInput.value = '';
                return;
            }

            // Failed uploads still list per-file errors
            if (data.success || (data.errors && data.errors.length > 0)) {
                let html = '';

                // Show uploaded files
                if (data.files && data.files.length > 0) {
                    const items = data.files.map(file => ({
                        filename: file.filename,
                        url: window.location.origin + '/' + file.hash + (file.extension || ''),
                    }));

                    // Auto-copy first URL to clipboard
                    navigator.clipboard.writeText(items[0].url).catch(err => {
                        console.error('Failed to copy to clipboard:', err);
                    });

                    html += resultCard(
                        `Uploaded ${items.length === 1 ? '' : `${items.length} files`}`,
                        `${items.length === 1 ? 'Link' : 'First link'} copied to clipboard`,
                        items,
                    );
                    loadFiles();
                }

                // Show errors if any
                if (data.errors && data.errors.length > 0) {
                    html += `
                        <div class="bg-destructive/10 border-destructive/50 text-destructive rounded-lg border p-4">
                            <p class="font-medium mb-2">Upload errors:</p>
                            <ul class="list-disc list-inside space-y-1 text-sm">
                                ${data.errors.map(err => `<li><strong>${escapeHtml(err.filename)}</strong>: ${escapeHtml(err.error)}</li>`).join('')}
                            </ul>
                            ${data.errors.some(err => err.error === 'Storage is full') ? `<p class="text-sm mt-2">${escapeHtml(STORAGE_FULL_MESSAGE)}</p>` : ''}
                        </div>
                    `;
                }

                if (!html && (!data.files || data.files.length === 0)) {
                    html = `
                        <div class="bg-card text-card-foreground rounded-lg border border-border shadow-sm p-6">
                            <p class="text-muted-foreground">No files were uploaded.</p>
                        </div>
                    `;
                }

                results.innerHTML = html;
            } else {
                results.innerHTML = errorBox('Upload failed', data.error || 'Unknown error occurred');
            }

            fileInput.value = '';
        });

        // Handle errors
        xhr.addEventListener('error', () => {
            results.innerHTML = errorBox('Upload failed', 'Network error occurred');
            fileInput.value = '';
        });

        // Handle abort
        xhr.addEventListener('abort', () => {
            results.innerHTML = errorBox('Upload cancelled');
            fileInput.value = '';
        });

        // Start the upload
        xhr.open('POST', '/upload');
        xhr.send(formData);
    } catch (err) {
        results.innerHTML = errorBox('Upload failed', err.message);
        fileInput.value = '';
    }
});

// URL shortening form handler
shortenForm.addEventListener('submit', async (e) => {
    e.preventDefault();

    const url = urlInput.value.trim();
    const customCode = customCodeInput.value.trim();

    if (!url) {
        urlError.textContent = 'Please enter a URL';
        urlError.classList.remove('hidden');
        return;
    }

    shortenBtn.disabled = true;
    shortenText.textContent = 'Shortening...';
    shortenIcon.classList.add('hidden');
    shortenSpinner.classList.remove('hidden');
    urlError.classList.add('hidden');

    try {
        const requestBody = { url: url };
        if (customCode) {
            requestBody.custom_code = customCode;
        }
        if (urlTtlSelect.value) {
            requestBody.ttl_seconds = Number(urlTtlSelect.value);
        }

        const response = await fetch('/shorten', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
            },
            body: JSON.stringify(requestBody),
        });

        // Handle authentication errors
        if (response.status === 401) {
            isAuthenticated = false;
            updateUI();
            urlError.textContent = 'Session expired. Please login again.';
            urlError.classList.remove('hidden');
            shortenBtn.disabled = false;
            shortenText.textContent = 'Shorten URL';
            shortenIcon.classList.remove('hidden');
            shortenSpinner.classList.add('hidden');
            return;
        }

        const data = await response.json();

        if (data.success) {
            // Display the short URL inside the shortener card
            shortenResult.innerHTML = `
                <div class="bg-accent rounded-md px-4 py-3 border border-border flex items-center gap-3">
                    <svg class="w-5 h-5 text-green-600 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                        <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z"></path>
                    </svg>
                    <div class="flex-1 min-w-0">
                        <a href="${escapeHtml(data.short_url)}" target="_blank" rel="noopener noreferrer" class="text-sm text-primary hover:underline font-mono break-all">${escapeHtml(data.short_url)}</a>
                        <p class="text-xs text-muted-foreground truncate" title="${escapeHtml(data.original_url)}">→ ${escapeHtml(data.original_url)}</p>
                        <p class="text-xs text-muted-foreground">${data.expires_at ? `Expires ${escapeHtml(formatDate(data.expires_at))}` : 'Never expires'}</p>
                    </div>
                    ${qrButton(data.short_url)}
                    ${copyButton(data.short_url)}
                </div>
            `;

            // Auto-copy short URL to clipboard
            navigator.clipboard.writeText(data.short_url).catch(err => {
                console.error('Failed to copy to clipboard:', err);
            });

            // Clear form
            urlInput.value = '';
            customCodeInput.value = '';
            loadURLs();
        } else {
            urlError.textContent = data.error || 'Failed to shorten URL';
            urlError.classList.remove('hidden');
        }
    } catch (err) {
        urlError.textContent = 'Failed to shorten URL: ' + err.message;
        urlError.classList.remove('hidden');
    } finally {
        shortenBtn.disabled = false;
        shortenText.textContent = 'Shorten URL';
        shortenIcon.classList.remove('hidden');
        shortenSpinner.classList.add('hidden');
    }
});

// Escapes text for HTML content and quoted attribute values
function escapeHtml(text) {
    return String(text).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

// Case-insensitive match of a search box against any of the given fields
function matchesSearch(input, ...fields) {
    const query = input.value.trim().toLowerCase();
    return !query || fields.some(field => String(field ?? '').toLowerCase().includes(query));
}

// Row count, shown as "shown / total" while a search is active
function showCount(el, input, shown, total) {
    el.textContent = input.value.trim() ? `${shown} / ${total}` : total;
}

// JSON API call: resolves to the response data, throws with the server's
// message on failure, and drops back to the login card when the session expired
async function apiRequest(url, options) {
    const response = await fetch(url, options);
    if (response.status === 401) {
        if (isAuthenticated) {
            isAuthenticated = false;
            updateUI();
        }
        throw new Error('Session expired');
    }
    let data;
    try {
        data = await response.json();
    } catch (err) {
        data = { error: `Server error (${response.status})` };
    }
    if (!data.success) {
        throw new Error(data.error || `Server error (${response.status})`);
    }
    return data;
}

// Bulk requests go out a few at a time: parallel enough to be quick
// without flooding the server; resolves to per-item error messages (null = ok)
const BULK_CONCURRENCY = 4;
async function runLimited(items, task) {
    const errors = new Array(items.length).fill(null);
    let next = 0;
    async function worker() {
        while (next < items.length) {
            const i = next++;
            try {
                await task(items[i]);
            } catch (err) {
                errors[i] = err.message;
            }
        }
    }
    await Promise.all(Array.from({ length: Math.min(BULK_CONCURRENCY, items.length) }, worker));
    return errors;
}

function plural(n, noun) {
    return `${n} ${noun}${n === 1 ? '' : 's'}`;
}

// Summary of a bulk action under the bulk bar; failures are listed by name
const bulkStatusTimers = new Map();
function reportBulk(el, verb, noun, items, errors, label) {
    const failures = items.map((item, i) => ({ label: label(item), error: errors[i] })).filter(f => f.error);
    const done = items.length - failures.length;
    clearTimeout(bulkStatusTimers.get(el));
    if (!failures.length) {
        el.className = 'rounded-lg border border-border bg-secondary/50 p-3 text-sm';
        el.textContent = `${verb} ${plural(done, noun)}.`;
        // Success needs no attention; let it fade out
        bulkStatusTimers.set(el, setTimeout(() => el.classList.add('hidden'), 5000));
        return;
    }
    el.className = 'rounded-lg border bg-destructive/10 border-destructive/50 text-destructive p-3 text-sm';
    el.innerHTML = `
        <p class="font-medium">${escapeHtml(`${verb} ${done} of ${plural(items.length, noun)}; ${failures.length} failed:`)}</p>
        <ul class="list-disc list-inside mt-1 space-y-0.5">
            ${failures.map(f => `<li><strong>${escapeHtml(f.label)}</strong>: ${escapeHtml(f.error)}</li>`).join('')}
        </ul>
    `;
}

// Selections by hash / short code; only rows shown by the current search stay selected
const selectedFiles = new Set();
const selectedUrls = new Set();

function syncSelection(selected, shownKeys, selectAll, bar, countEl, noun) {
    const shown = new Set(shownKeys);
    for (const key of selected) {
        if (!shown.has(key)) selected.delete(key);
    }
    const n = selected.size;
    selectAll.checked = n > 0 && n === shown.size;
    selectAll.indeterminate = n > 0 && n < shown.size;
    selectAll.disabled = shown.size === 0;
    bar.classList.toggle('hidden', n === 0);
    countEl.textContent = `${plural(n, noun)} selected`;
}

function shownFiles() {
    return adminFiles.filter(file => matchesSearch(filesSearch, file.filename, file.hash));
}

function shownUrls() {
    return adminUrls.filter(url => matchesSearch(urlsSearch, url.short_code, url.original_url));
}

function syncFileSelection() {
    syncSelection(selectedFiles, shownFiles().map(f => f.hash), filesSelectAll, filesBulkBar, document.getElementById('filesSelectedCount'), 'file');
}

function syncUrlSelection() {
    syncSelection(selectedUrls, shownUrls().map(u => u.short_code), urlsSelectAll, urlsBulkBar, document.getElementById('urlsSelectedCount'), 'link');
}

function selectBox(key, checked, label) {
    return `<input type="checkbox" data-select="${escapeHtml(key)}" ${checked ? 'checked' : ''} class="h-4 w-4 accent-blue-600 shrink-0" aria-label="Select ${escapeHtml(label)}">`;
}

// Storage stats strip; concurrent refreshes (file and URL lists loading together) share one request
let statsRequest = null;
function loadStats() {
    statsRequest ??= fetchStats().finally(() => { statsRequest = null; });
    return statsRequest;
}

async function fetchStats() {
    try {
        const response = await fetch('/api/stats');
        const stats = response.ok ? await response.json() : null;
        if (!stats?.success) {
            statsStrip.classList.add('hidden');
            return;
        }
        renderStats(stats);
    } catch (err) {
        console.error('Error loading stats:', err);
        statsStrip.classList.add('hidden');
    }
}

function statTile(label, value, { extra = '', title = '', classes = '' } = {}) {
    return `
        <div class="rounded-md border border-border bg-secondary/30 px-3 py-2 min-w-0 ${classes}"${title ? ` title="${escapeHtml(title)}"` : ''}>
            <p class="text-xs text-muted-foreground">${escapeHtml(label)}</p>
            <p class="text-sm font-semibold tabular-nums truncate">${escapeHtml(value)}</p>
            ${extra}
        </div>
    `;
}

function renderStats(stats) {
    let storage = formatBytes(stats.bytes_used);
    let bar = '';
    if (stats.max_storage_bytes != null) {
        const percent = stats.max_storage_bytes > 0 ? Math.min(100, stats.bytes_used / stats.max_storage_bytes * 100) : 100;
        storage += ` of ${formatBytes(stats.max_storage_bytes)}`;
        bar = `
            <div class="mt-1.5 h-1.5 w-full rounded-full bg-foreground/10 overflow-hidden" role="progressbar" aria-label="Storage used" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${Math.round(percent)}">
                <div class="h-full rounded-full ${percent >= 90 ? 'bg-destructive' : 'bg-primary'}" style="width: ${percent.toFixed(1)}%"></div>
            </div>
        `;
    }
    let nextExpiry = 'None';
    let nextExpiryTitle = '';
    if (stats.next_expiry) {
        const seconds = Math.floor((Date.parse(stats.next_expiry) - Date.now()) / 1000);
        nextExpiry = seconds > 0 ? `in ${formatDuration(seconds)}` : 'now';
        nextExpiryTitle = formatDate(stats.next_expiry);
    }
    statsStrip.innerHTML = [
        statTile('Files', String(stats.files)),
        statTile('Pastes', String(stats.pastes)),
        statTile('Short links', String(stats.urls)),
        statTile('Next expiry', nextExpiry, { title: nextExpiryTitle }),
        statTile('Storage used', storage, { extra: bar, classes: 'col-span-2 sm:col-span-1', title: storage }),
    ].join('');
    statsStrip.classList.remove('hidden');
}

// Admin Panel Functions
async function loadFiles() {
    loadStats();
    try {
        const response = await fetch('/api/files');
        if (response.status === 401) {
            isAuthenticated = false;
            updateUI();
            return;
        }

        const data = await response.json();
        if (!data.success) {
            filesList.innerHTML = `<div class="px-4 py-8 text-center text-destructive text-sm">Failed to load files</div>`;
            return;
        }

        adminFiles = data.files || [];
        renderFiles();
    } catch (err) {
        console.error('Error loading files:', err);
        filesList.innerHTML = `<div class="px-4 py-8 text-center text-destructive text-sm">Error loading files</div>`;
    }
}

const NO_KEY_NOTE = "This link has no decryption key, so it can't open the encrypted paste on its own. Only the link shown when the paste was created includes the key.";

function renderFiles() {
    const files = shownFiles();
    showCount(filesCount, filesSearch, files.length, adminFiles.length);
    syncFileSelection();

    if (files.length === 0) {
        filesList.innerHTML = `<div class="px-4 py-8 text-center text-muted-foreground text-sm">${adminFiles.length ? 'No matching files' : 'No files uploaded'}</div>`;
        return;
    }

    filesList.innerHTML = files.map(file => {
        const hash = escapeHtml(file.hash);
        const viewUrl = escapeHtml(file.view_url);
        const link = window.location.origin + file.view_url;
        const size = formatBytes(file.size || 0);
        const name = file.paste
            ? `<a href="${viewUrl}" target="_blank" rel="noopener noreferrer" class="text-primary hover:underline">${escapeHtml(file.filename)}</a>`
            : escapeHtml(file.filename);

        // View-limited files can't be fetched for a preview; pastes open their viewer page
        let preview;
        if (file.max_views > 0) {
            preview = `<button type="button" disabled class="${DISABLED_BUTTON}" title="No preview: limited to ${plural(file.max_views, 'view')}" aria-label="Preview unavailable">${VIEW_ICON}</button>`;
        } else if (file.paste) {
            const title = file.encrypted ? 'Open paste (without the key it stays encrypted)' : 'Open paste';
            preview = `<a href="${viewUrl}" target="_blank" rel="noopener noreferrer" class="${ICON_BUTTON}" title="${title}" aria-label="${title}">${VIEW_ICON}</a>`;
        } else {
            preview = `<button type="button" data-action="view" data-hash="${hash}" class="${ICON_BUTTON}" title="Preview" aria-label="Preview">${VIEW_ICON}</button>`;
        }

        return `
            <div class="px-4 py-2.5 flex items-center gap-3 hover:bg-accent/50 transition-colors">
                ${selectBox(file.hash, selectedFiles.has(file.hash), file.filename)}
                <div class="flex-1 min-w-0 grid grid-cols-12 gap-2 sm:gap-4 items-center">
                    <div class="col-span-4 sm:col-span-3 text-sm min-w-0" title="${escapeHtml(file.filename)}">
                        <div class="truncate">${name}</div>
                        <div class="sm:hidden text-xs text-muted-foreground tabular-nums">${size}</div>
                    </div>
                    <div class="hidden sm:block col-span-2 text-sm text-muted-foreground">
                        ${formatDate(file.upload_time)}
                    </div>
                    <div class="hidden sm:block col-span-2 text-sm text-muted-foreground tabular-nums">
                        ${size}
                    </div>
                    <div class="col-span-3 sm:col-span-2 text-sm flex flex-wrap gap-1">
                        ${expiryBadge(file.permanent ? null : file.remaining_ttl, 'Permanent')}
                        ${file.paste ? badge('Text', BADGE.violet) : ''}
                        ${file.encrypted ? badge('Encrypted', BADGE.emerald, LOCK_ICON) : ''}
                        ${viewsBadge(file)}
                    </div>
                    <div class="col-span-5 sm:col-span-3 flex flex-wrap justify-end gap-0.5">
                        ${preview}
                        <button type="button" data-action="expiry" data-hash="${hash}" class="${ICON_BUTTON}" title="Change expiry" aria-label="Change expiry">${CLOCK_ICON}</button>
                        ${qrButton(link, file.encrypted ? NO_KEY_NOTE : '')}
                        ${copyButton(link, file.encrypted ? 'Copy link (without the decryption key)' : 'Copy link')}
                        <button type="button" data-action="delete" data-hash="${hash}" class="${DELETE_BUTTON}" title="Delete" aria-label="Delete">${TRASH_ICON}</button>
                    </div>
                </div>
            </div>
        `;
    }).join('');
}

async function loadURLs() {
    loadStats();
    try {
        const response = await fetch('/api/urls');
        if (response.status === 401) {
            isAuthenticated = false;
            updateUI();
            return;
        }

        const data = await response.json();
        if (!data.success) {
            urlsList.innerHTML = `<div class="px-4 py-8 text-center text-destructive text-sm">Failed to load URLs</div>`;
            return;
        }

        adminUrls = data.urls || [];
        renderURLs();
    } catch (err) {
        console.error('Error loading URLs:', err);
        urlsList.innerHTML = `<div class="px-4 py-8 text-center text-destructive text-sm">Error loading URLs</div>`;
    }
}

function renderURLs() {
    const urls = shownUrls();
    showCount(urlsCount, urlsSearch, urls.length, adminUrls.length);
    syncUrlSelection();

    if (urls.length === 0) {
        urlsList.innerHTML = `<div class="px-4 py-8 text-center text-muted-foreground text-sm">${adminUrls.length ? 'No matching URLs' : 'No shortened URLs'}</div>`;
        return;
    }

    urlsList.innerHTML = urls.map(url => {
        const shortLink = `${window.location.origin}/s/${url.short_code}`;
        const remaining = url.expires_at ? Math.floor((Date.parse(url.expires_at) - Date.now()) / 1000) : null;
        const clicks = url.clicks || 0;

        return `
            <div class="px-4 py-2.5 flex items-center gap-3 hover:bg-accent/50 transition-colors">
                ${selectBox(url.short_code, selectedUrls.has(url.short_code), url.short_code)}
                <div class="flex-1 min-w-0 grid grid-cols-12 gap-2 sm:gap-4 items-center">
                    <div class="col-span-3 sm:col-span-2 text-sm font-mono text-primary truncate" title="${escapeHtml(`${url.short_code} · ${plural(clicks, 'click')}`)}">
                        ${escapeHtml(url.short_code)}
                    </div>
                    <div class="col-span-3 text-sm text-muted-foreground truncate" title="${escapeHtml(url.original_url)}">
                        ${escapeHtml(url.original_url)}
                    </div>
                    <div class="hidden sm:block col-span-2 text-sm text-muted-foreground">
                        ${formatDate(url.created_time)}
                    </div>
                    <div class="hidden sm:block col-span-1 text-sm text-muted-foreground text-right tabular-nums" title="${plural(clicks, 'click')}">
                        ${clicks}
                    </div>
                    <div class="col-span-3 sm:col-span-2 text-sm"${url.expires_at ? ` title="${escapeHtml(formatDate(url.expires_at))}"` : ''}>
                        ${expiryBadge(remaining, 'Never')}
                    </div>
                    <div class="col-span-3 sm:col-span-2 flex flex-wrap justify-end gap-0.5">
                        ${qrButton(shortLink)}
                        ${copyButton(shortLink)}
                        <button type="button" data-action="delete" data-code="${escapeHtml(url.short_code)}" class="${DELETE_BUTTON}" title="Delete" aria-label="Delete">${TRASH_ICON}</button>
                    </div>
                </div>
            </div>
        `;
    }).join('');
}

async function deleteFile(hash) {
    if (!confirm('Are you sure you want to delete this file?')) {
        return;
    }

    try {
        await apiRequest(`/api/files/${encodeURIComponent(hash)}`, { method: 'DELETE' });
        loadFiles();
    } catch (err) {
        if (isAuthenticated) alert('Error deleting file: ' + err.message);
    }
}

async function deleteURL(shortCode) {
    if (!confirm('Are you sure you want to delete this URL shortcut?')) {
        return;
    }

    try {
        await apiRequest(`/api/urls/${encodeURIComponent(shortCode)}`, { method: 'DELETE' });
        loadURLs();
    } catch (err) {
        if (isAuthenticated) alert('Error deleting URL: ' + err.message);
    }
}

function setBulkBusy(bar, busy) {
    for (const btn of bar.querySelectorAll('button')) btn.disabled = busy;
}

async function bulkDeleteFiles() {
    const files = shownFiles().filter(f => selectedFiles.has(f.hash));
    if (!files.length || !confirm(`Delete ${plural(files.length, 'file')}? This can't be undone.`)) return;
    setBulkBusy(filesBulkBar, true);
    const errors = await runLimited(files, f => apiRequest(`/api/files/${encodeURIComponent(f.hash)}`, { method: 'DELETE' }));
    setBulkBusy(filesBulkBar, false);
    if (!isAuthenticated) return;
    // Keep the failures selected so they can be retried
    selectedFiles.clear();
    files.forEach((f, i) => errors[i] && selectedFiles.add(f.hash));
    reportBulk(filesBulkStatus, 'Deleted', 'file', files, errors, f => f.filename);
    loadFiles();
}

async function bulkDeleteUrls() {
    const urls = shownUrls().filter(u => selectedUrls.has(u.short_code));
    if (!urls.length || !confirm(`Delete ${plural(urls.length, 'short link')}? This can't be undone.`)) return;
    setBulkBusy(urlsBulkBar, true);
    const errors = await runLimited(urls, u => apiRequest(`/api/urls/${encodeURIComponent(u.short_code)}`, { method: 'DELETE' }));
    setBulkBusy(urlsBulkBar, false);
    if (!isAuthenticated) return;
    selectedUrls.clear();
    urls.forEach((u, i) => errors[i] && selectedUrls.add(u.short_code));
    reportBulk(urlsBulkStatus, 'Deleted', 'short link', urls, errors, u => u.short_code);
    loadURLs();
}

async function viewFile(file) {
    const filename = file.filename;
    const fileUrl = file.url;
    const ext = (file.extension || '').toLowerCase();

    // Update modal header
    fileViewerName.textContent = filename;
    fileViewerDownloadLink.href = fileUrl;

    // Show modal
    fileViewerModal.classList.remove('hidden');

    // Load and display file content
    try {
        const response = await fetch(fileUrl);

        if (!response.ok) {
            fileViewerContent.innerHTML = `<div class="p-6 text-center text-destructive"><p>Error loading file</p></div>`;
            return;
        }

        const contentType = response.headers.get('content-type') || '';

        // Image files
        if (contentType.startsWith('image/')) {
            const blob = await response.blob();
            const objectUrl = URL.createObjectURL(blob);
            fileViewerContent.innerHTML = `
                <div class="p-6 flex items-center justify-center">
                    <img src="${objectUrl}" alt="${escapeHtml(filename)}" class="max-w-full max-h-[calc(90vh-200px)] object-contain rounded">
                </div>
            `;
        }
        // PDF files
        else if (contentType === 'application/pdf' || ext === '.pdf') {
            const blob = await response.blob();
            const objectUrl = URL.createObjectURL(blob);
            fileViewerContent.innerHTML = `
                <div class="p-6 h-full">
                    <iframe src="${objectUrl}" class="w-full h-full rounded border border-border"></iframe>
                </div>
            `;
        }
        // Text files
        else if (contentType.startsWith('text/') || ['.txt', '.json', '.xml', '.csv', '.log', '.md', '.html', '.css', '.js', '.py', '.java', '.go', '.rs', '.c', '.cpp', '.h'].includes(ext)) {
            const text = await response.text();
            const displayText = text.length > 100000 
                ? text.substring(0, 100000) + '\n\n... [File truncated - too large to display in browser]'
                : text;
            fileViewerContent.innerHTML = `
                <div class="p-6">
                    <pre class="bg-secondary/50 p-4 rounded overflow-auto max-h-[calc(90vh-200px)] text-sm font-mono text-foreground border border-border"><code>${escapeHtml(displayText)}</code></pre>
                </div>
            `;
        }
        // Audio files
        else if (contentType.startsWith('audio/') || ['.mp3', '.wav', '.flac', '.m4a', '.aac', '.ogg'].includes(ext)) {
            const blob = await response.blob();
            const objectUrl = URL.createObjectURL(blob);
            fileViewerContent.innerHTML = `
                <div class="p-6 flex items-center justify-center">
                    <div class="w-full max-w-md">
                        <p class="text-sm text-muted-foreground mb-4">Audio Player</p>
                        <audio controls class="w-full">
                            <source src="${objectUrl}" type="${contentType}">
                            Your browser does not support the audio element.
                        </audio>
                    </div>
                </div>
            `;
        }
        // Video files
        else if (contentType.startsWith('video/') || ['.mp4', '.webm', '.mkv', '.mov', '.avi'].includes(ext)) {
            const blob = await response.blob();
            const objectUrl = URL.createObjectURL(blob);
            fileViewerContent.innerHTML = `
                <div class="p-6 flex items-center justify-center">
                    <video controls class="max-w-full max-h-[calc(90vh-200px)] rounded">
                        <source src="${objectUrl}" type="${contentType}">
                        Your browser does not support the video element.
                    </video>
                </div>
            `;
        }
        // Unsupported file types
        else {
            fileViewerContent.innerHTML = `
                <div class="p-6 text-center text-muted-foreground">
                    <svg class="w-16 h-16 mx-auto mb-4 opacity-50" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                        <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 12h6m-6 4h6m2 5H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z"></path>
                    </svg>
                    <p class="text-sm mb-2">File preview not supported</p>
                    <p class="text-xs">File type: <span class="font-mono">${escapeHtml(ext || 'unknown')}</span></p>
                    <p class="text-xs mt-2">Click "Download" to view this file</p>
                </div>
            `;
        }
    } catch (err) {
        console.error('Error loading file:', err);
        fileViewerContent.innerHTML = `<div class="p-6 text-center text-destructive"><p>Error loading file: ${escapeHtml(err.message)}</p></div>`;
    }
}

function closeFileViewer() {
    fileViewerModal.classList.add('hidden');
    fileViewerContent.innerHTML = '';
}

// Close modal when clicking outside
fileViewerModal.addEventListener('click', (e) => {
    if (e.target === fileViewerModal) {
        closeFileViewer();
    }
});

// Files the expiry modal applies to: one row, or the bulk selection
let expiryTargets = [];

function openExpiryModal(files) {
    expiryTargets = files;
    const single = files.length === 1 ? files[0] : null;
    expiryTitle.textContent = single ? 'Change expiry' : `Change expiry of ${plural(files.length, 'file')}`;
    expiryFileName.textContent = files.map(f => f.filename).join(', ');
    const permanent = Boolean(single?.permanent) && PERMANENT_ALLOWED;
    expiryPermanentInput.checked = permanent;
    toggleTtlControls(expiryTtlControls, permanent);
    const current = single && !single.permanent && single.remaining_ttl > 0 ? single.remaining_ttl : (single?.ttl_seconds || DEFAULT_TTL_SECONDS);
    setTtlInput(expiryValueInput, expiryUnitSelect, current);
    expiryError.classList.add('hidden');
    expiryModal.classList.remove('hidden');
    (permanent ? expiryPermanentInput : expiryValueInput).focus();
}

function closeExpiryModal() {
    expiryModal.classList.add('hidden');
}

function showExpiryError(message) {
    expiryError.textContent = message;
    expiryError.classList.remove('hidden');
}

expiryPermanentInput.addEventListener('change', () => toggleTtlControls(expiryTtlControls, expiryPermanentInput.checked));
document.getElementById('expiryCancelBtn').addEventListener('click', closeExpiryModal);
expiryModal.addEventListener('click', (e) => {
    if (e.target === expiryModal) {
        closeExpiryModal();
    }
});

expiryForm.addEventListener('submit', async (e) => {
    e.preventDefault();

    let body;
    if (expiryPermanentInput.checked) {
        body = { permanent: true };
    } else {
        const seconds = readTtlSeconds(expiryValueInput, expiryUnitSelect);
        if (!seconds) {
            showExpiryError('Enter a duration of at least 1');
            return;
        }
        body = { ttl_seconds: seconds };
    }

    expirySaveBtn.disabled = true;
    expiryError.classList.add('hidden');
    const files = expiryTargets;
    const errors = await runLimited(files, f => apiRequest(`/api/files/${encodeURIComponent(f.hash)}`, {
        method: 'PATCH',
        headers: {
            'Content-Type': 'application/json',
        },
        body: JSON.stringify(body),
    }));
    expirySaveBtn.disabled = false;
    if (!isAuthenticated) {
        closeExpiryModal();
        return;
    }

    const failures = files.filter((f, i) => errors[i]);
    if (files.length === 1 && failures.length) {
        showExpiryError('Failed to change expiry: ' + errors[0]);
        return;
    }
    if (files.length > 1) {
        selectedFiles.clear();
        failures.forEach(f => selectedFiles.add(f.hash));
        reportBulk(filesBulkStatus, 'Changed expiry of', 'file', files, errors, f => f.filename);
    }
    closeExpiryModal();
    loadFiles();
});

// Close modals on Escape key
document.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape') return;
    if (!fileViewerModal.classList.contains('hidden')) closeFileViewer();
    if (!expiryModal.classList.contains('hidden')) closeExpiryModal();
    if (!qrModal.classList.contains('hidden')) closeQrModal();
});

// Delegated API keys
const keyForm = document.getElementById('keyForm');
const keyNameInput = document.getElementById('keyName');
const keyScopeSelect = document.getElementById('keyScope');
const keyTtlSelect = document.getElementById('keyTtl');
const keyCreateBtn = document.getElementById('keyCreateBtn');
const keyError = document.getElementById('keyError');
const keyReveal = document.getElementById('keyReveal');
const keysList = document.getElementById('keysList');
const keysCount = document.getElementById('keysCount');

function showKeyError(message) {
    keyError.textContent = message;
    keyError.classList.toggle('hidden', !message);
}

function hideKeyReveal() {
    keyReveal.classList.add('hidden');
    document.getElementById('keyRevealToken').textContent = '';
    document.getElementById('keyRevealCopy').innerHTML = '';
}

async function loadKeys() {
    try {
        const response = await fetch('/api/keys');
        if (response.status === 401) {
            isAuthenticated = false;
            updateUI();
            return;
        }
        const data = await response.json();
        if (!data.success) throw new Error(data.error || 'Failed to load keys');
        renderKeys(data.keys || []);
    } catch (err) {
        console.error('Error loading keys:', err);
        keysList.innerHTML = `<div class="px-4 py-8 text-center text-destructive text-sm">Error loading keys</div>`;
    }
}

function renderKeys(keys) {
    keysCount.textContent = keys.length;
    if (keys.length === 0) {
        keysList.innerHTML = `<div class="px-4 py-8 text-center text-muted-foreground text-sm">No API keys yet</div>`;
        return;
    }
    const now = Date.now();
    keysList.innerHTML = keys.map(key => {
        const remaining = key.expires_at ? Math.max(0, Math.round((new Date(key.expires_at) - now) / 1000)) : null;
        return `
            <div class="px-4 py-2.5 grid grid-cols-12 gap-2 sm:gap-4 items-center hover:bg-accent/50 transition-colors">
                <div class="col-span-5 sm:col-span-3 text-sm min-w-0">
                    <div class="truncate" title="${escapeHtml(key.name)}">${escapeHtml(key.name)}</div>
                    <div class="text-xs text-muted-foreground font-mono truncate">${escapeHtml(key.prefix)}_…</div>
                </div>
                <div class="col-span-3 sm:col-span-2 text-sm">
                    ${key.scope === 'full' ? badge('Full', BADGE.rose) : badge('Upload', BADGE.emerald)}
                </div>
                <div class="hidden sm:block col-span-2 text-sm text-muted-foreground">${formatDate(key.created_time)}</div>
                <div class="hidden sm:block col-span-2 text-sm text-muted-foreground">${key.last_used ? formatDate(key.last_used) : 'Never'}</div>
                <div class="col-span-3 sm:col-span-2 text-sm">${remaining === null ? badge('Never', BADGE.slate) : expiryBadge(remaining, 'Never')}</div>
                <div class="col-span-1 flex justify-end">
                    <button type="button" data-revoke-key="${escapeHtml(key.id)}" data-key-name="${escapeHtml(key.name)}" class="${DELETE_BUTTON}" title="Revoke" aria-label="Revoke ${escapeHtml(key.name)}">${TRASH_ICON}</button>
                </div>
            </div>
        `;
    }).join('');
}

keyForm.addEventListener('submit', async (e) => {
    e.preventDefault();
    showKeyError('');
    keyCreateBtn.disabled = true;
    try {
        const body = { name: keyNameInput.value.trim(), scope: keyScopeSelect.value };
        if (keyTtlSelect.value) body.ttl_seconds = Number(keyTtlSelect.value);
        const response = await fetch('/api/keys', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok || !data.success) {
            showKeyError(data.error || `Failed to create key (HTTP ${response.status})`);
            return;
        }
        document.getElementById('keyRevealName').textContent = data.key.name;
        document.getElementById('keyRevealToken').textContent = data.token;
        document.getElementById('keyRevealCopy').innerHTML = copyButton(data.token, 'Copy key');
        keyReveal.classList.remove('hidden');
        keyForm.reset();
        loadKeys();
    } catch (err) {
        console.error('Error creating key:', err);
        showKeyError('Failed to create key');
    } finally {
        keyCreateBtn.disabled = false;
    }
});

document.getElementById('keyRevealClose').addEventListener('click', hideKeyReveal);
document.getElementById('refreshKeysBtn').addEventListener('click', loadKeys);

keysList.addEventListener('click', async (e) => {
    const btn = e.target.closest('[data-revoke-key]');
    if (!btn) return;
    if (!confirm(`Revoke the key "${btn.dataset.keyName}"? Apps using it will stop working.`)) return;
    btn.disabled = true;
    try {
        const response = await fetch('/api/keys/' + encodeURIComponent(btn.dataset.revokeKey), { method: 'DELETE' });
        const data = await response.json().catch(() => ({}));
        if (!response.ok || !data.success) {
            showKeyError(data.error || 'Failed to revoke key');
            btn.disabled = false;
            return;
        }
        loadKeys();
    } catch (err) {
        console.error('Error revoking key:', err);
        showKeyError('Failed to revoke key');
        btn.disabled = false;
    }
});

// Admin tab switching
const adminTabs = [[filesTab, filesTabContent], [urlsTab, urlsTabContent], [keysTab, keysTabContent]];
for (const [tab, content] of adminTabs) {
    tab.addEventListener('click', () => {
        for (const [other, otherContent] of adminTabs) {
            const active = other === tab;
            otherContent.classList.toggle('hidden', !active);
            other.classList.toggle('border-primary', active);
            other.classList.toggle('text-primary', active);
            other.classList.toggle('border-transparent', !active);
            other.classList.toggle('text-muted-foreground', !active);
            other.classList.toggle('hover:text-foreground', !active);
        }
        if (tab === keysTab) loadKeys();
    });
}

refreshFilesBtn.addEventListener('click', loadFiles);
refreshUrlsBtn.addEventListener('click', loadURLs);
filesSearch.addEventListener('input', renderFiles);
urlsSearch.addEventListener('input', renderURLs);

// Row checkboxes, select-all (only the rows the search shows) and bulk actions
filesList.addEventListener('change', (e) => {
    const box = e.target.closest('[data-select]');
    if (!box) return;
    if (box.checked) selectedFiles.add(box.dataset.select);
    else selectedFiles.delete(box.dataset.select);
    syncFileSelection();
});
urlsList.addEventListener('change', (e) => {
    const box = e.target.closest('[data-select]');
    if (!box) return;
    if (box.checked) selectedUrls.add(box.dataset.select);
    else selectedUrls.delete(box.dataset.select);
    syncUrlSelection();
});
filesSelectAll.addEventListener('change', () => {
    selectedFiles.clear();
    if (filesSelectAll.checked) shownFiles().forEach(f => selectedFiles.add(f.hash));
    renderFiles();
});
urlsSelectAll.addEventListener('change', () => {
    selectedUrls.clear();
    if (urlsSelectAll.checked) shownUrls().forEach(u => selectedUrls.add(u.short_code));
    renderURLs();
});
document.getElementById('filesBulkDeleteBtn').addEventListener('click', bulkDeleteFiles);
document.getElementById('urlsBulkDeleteBtn').addEventListener('click', bulkDeleteUrls);
document.getElementById('filesBulkExpiryBtn').addEventListener('click', () => {
    const files = shownFiles().filter(f => selectedFiles.has(f.hash));
    if (files.length) openExpiryModal(files);
});
document.getElementById('filesBulkClearBtn').addEventListener('click', () => {
    selectedFiles.clear();
    renderFiles();
});
document.getElementById('urlsBulkClearBtn').addEventListener('click', () => {
    selectedUrls.clear();
    renderURLs();
});

// Row actions (rows are re-rendered, so listen on the lists)
filesList.addEventListener('click', (e) => {
    const btn = e.target.closest('[data-action]');
    if (!btn) return;
    const file = adminFiles.find(f => f.hash === btn.dataset.hash);
    if (!file) return;
    if (btn.dataset.action === 'view') viewFile(file);
    if (btn.dataset.action === 'expiry') openExpiryModal([file]);
    if (btn.dataset.action === 'delete') deleteFile(file.hash);
});
urlsList.addEventListener('click', (e) => {
    const btn = e.target.closest('[data-action="delete"]');
    if (btn) deleteURL(btn.dataset.code);
});

document.querySelectorAll('[data-close-viewer]').forEach(btn => btn.addEventListener('click', closeFileViewer));

// Initialize on page load
if (restoreDraft()) setUploadMode('text');
updatePasteStats();
loadConfig();
checkAuth();

if ('serviceWorker' in navigator) navigator.serviceWorker.register('/sw.js').catch(() => {});
