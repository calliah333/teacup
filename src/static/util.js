// Helpers shared by the web UI's modules: DOM, formatting, API calls and copying.

export const $ = id => document.getElementById(id);

// Escapes text for HTML content and quoted attribute values
export function escapeHtml(text) {
    return String(text ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

export function plural(n, noun) {
    return `${n} ${noun}${n === 1 ? '' : 's'}`;
}

// localStorage that never throws: blocked or full storage only loses convenience
export const stored = {
    get(key) {
        try {
            return JSON.parse(localStorage.getItem(key));
        } catch (err) {
            return null;
        }
    },
    set(key, value) {
        try {
            localStorage.setItem(key, JSON.stringify(value));
        } catch (err) {
            // Not remembered
        }
    },
    remove(key) {
        try {
            localStorage.removeItem(key);
        } catch (err) {
            // Nothing was stored either
        }
    },
};

export function formatBytes(bytes) {
    if (bytes < 1024) return `${bytes} B`;
    const units = ['KB', 'MB', 'GB', 'TB'];
    let value = bytes / 1024;
    let unit = 0;
    while (value >= 1024 && unit < units.length - 1) {
        value /= 1024;
        unit++;
    }
    return `${value < 10 ? value.toFixed(1).replace(/\.0$/, '') : Math.round(value)} ${units[unit]}`;
}

// "2d 4h", "2h 58m", "12m", "42s"
export function formatDuration(seconds) {
    const days = Math.floor(seconds / 86400);
    const hours = Math.floor((seconds % 86400) / 3600);
    const minutes = Math.floor((seconds % 3600) / 60);
    if (days > 0) return hours > 0 ? `${days}d ${hours}h` : `${days}d`;
    if (hours > 0) return minutes > 0 ? `${hours}h ${minutes}m` : `${hours}h`;
    return minutes > 0 ? `${minutes}m` : `${Math.max(1, Math.floor(seconds))}s`;
}

export function formatDate(value) {
    return new Date(value).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

export function formatAgo(time) {
    const seconds = (now() - time) / 1000;
    if (seconds < 60) return 'just now';
    if (seconds < 3600) return `${Math.floor(seconds / 60)}m ago`;
    if (seconds < 86400) return `${Math.floor(seconds / 3600)}h ago`;
    if (seconds < 30 * 86400) return `${Math.floor(seconds / 86400)}d ago`;
    return new Date(time).toLocaleDateString(undefined, { dateStyle: 'medium' });
}

// The server's clock, so countdowns are right when this device's clock is off
let skew = 0;
export function now() {
    return Date.now() + skew;
}
function noteServerTime(response) {
    const date = Date.parse(response.headers.get('Date'));
    if (Number.isNaN(date)) return;
    const diff = date + 500 - Date.now();
    skew = Math.abs(diff) > 2000 ? diff : 0;
}

// A link on this server as the browser reaches it, whatever origin a proxied
// server believes it has
export function ownLink(url) {
    const { pathname, search } = new URL(url, location.origin);
    return location.origin + pathname + search;
}

// Server limits, filled in from /api/capabilities
export const config = {
    maxFileSize: 100 << 20,
    defaultTtl: 3 * 3600,
    maxTtl: 0, // 0 means no maximum
    permanentAllowed: true,
    maxViews: 1000,
};

export async function loadConfig() {
    try {
        const response = await fetch('/api/capabilities');
        const caps = await response.json();
        config.maxFileSize = caps.maxFileSizeBytes ?? config.maxFileSize;
        config.defaultTtl = caps.defaultTtlSeconds ?? config.defaultTtl;
        config.maxTtl = caps.maxTtlSeconds ?? 0;
        config.permanentAllowed = caps.permanentAllowed ?? true;
        config.maxViews = caps.maxViewsLimit ?? config.maxViews;
    } catch (err) {
        console.error('Error loading limits:', err);
    }
}

// Browsers offer crypto.subtle only on secure pages (https or localhost)
export const CAN_ENCRYPT = Boolean(window.isSecureContext && window.crypto?.subtle);

export const STORAGE_FULL = 'The server has reached its storage limit. Delete some files to free space, or ask the admin to raise MAX_STORAGE_MB.';

// "unauthorized" fires when a request finds the session gone
export const session = new EventTarget();

// JSON API call: resolves to the response data; throws an Error carrying the
// server's message and the HTTP status
export async function api(url, { json, ...init } = {}) {
    if (json !== undefined) {
        init.method ??= 'POST';
        init.headers = { 'Content-Type': 'application/json' };
        init.body = JSON.stringify(json);
    }
    const response = await fetch(url, init);
    const fail = message => {
        throw Object.assign(new Error(message), { status: response.status });
    };
    if (response.status === 401) {
        session.dispatchEvent(new Event('unauthorized'));
        fail('Your session expired. Sign in again.');
    }
    noteServerTime(response);
    const data = await response.json().catch(() => null);
    if (response.status === 507) fail(STORAGE_FULL);
    if (!data?.success) fail(data?.error || `Server error (${response.status})`);
    return data;
}

// Runs task for each item, a few at a time; resolves to error messages (null = ok)
export async function runLimited(items, limit, task) {
    const errors = new Array(items.length).fill(null);
    let next = 0;
    async function worker() {
        while (next < items.length) {
            const i = next++;
            try {
                await task(items[i], i);
            } catch (err) {
                errors[i] = err.message;
            }
        }
    }
    await Promise.all(Array.from({ length: Math.min(limit, items.length) }, worker));
    return errors;
}

// Shows message in el, or hides el when there is none
export function showMessage(el, message) {
    el.textContent = message;
    el.classList.toggle('hidden', !message);
}

// The text in bytes, or null when they aren't UTF-8. NUL is valid UTF-8 but a
// sure sign of a binary file.
export function decodeText(bytes, options) {
    try {
        const text = new TextDecoder('utf-8', { fatal: true }).decode(bytes, options);
        return text.includes('\0') ? null : text;
    } catch (err) {
        return null;
    }
}

// The value of the language option in select that a filename's extension
// stands for, like languageFromName in viewer.go; empty means detect.
export function languageFromName(select, name) {
    const dot = name.lastIndexOf('.');
    const ext = dot < 0 ? '' : name.slice(dot + 1).toLowerCase();
    if (!ext || ext === 'txt' || ext === 'text') return '';
    return [...select.options].find(o => o.dataset.exts?.split(' ').includes(ext))?.value ?? 'plaintext';
}

export function saveBlob(blob, name) {
    const link = document.createElement('a');
    link.href = URL.createObjectURL(blob);
    link.download = name;
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 10000);
}

// Resolves to whether text really reached the clipboard
export async function copyText(text) {
    try {
        await navigator.clipboard.writeText(text);
        return true;
    } catch (err) {
        // No clipboard API on plain http, or permission denied: try the old way
    }
    const previous = document.activeElement;
    const area = document.createElement('textarea');
    area.value = text;
    area.readOnly = true;
    area.style.cssText = 'position:fixed;top:0;opacity:0';
    // Everything outside an open modal dialog is inert
    (document.querySelector('dialog[open]') || document.body).append(area);
    area.select();
    let copied = false;
    try {
        copied = document.execCommand('copy');
    } catch (err) {
        // Reported as not copied
    }
    area.remove();
    previous?.focus?.({ preventScroll: true });
    return copied;
}
