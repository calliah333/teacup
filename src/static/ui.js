// Toasts, dialogs, the row menu, QR codes and the theme button.
import { $, copyText, escapeHtml } from './util.js';
import { ICONS } from './icons.js';

// Toasts. Plain ones replace each other; ones with keep: true (Undo) stack.
let current = null;
export function toast(message, { actions = [], duration = 6000, error = false, keep = false } = {}) {
    if (!keep) current?.close();
    const el = document.createElement('div');
    el.className = 'pointer-events-auto flex w-full items-center gap-1 rounded-md border border-border bg-popover py-1 pl-4 pr-1 text-sm text-popover-foreground shadow-lg sm:w-auto sm:max-w-md';
    if (error) el.setAttribute('role', 'alert');
    el.innerHTML = `<span class="min-w-0 flex-1 break-words py-2 pr-2 ${error ? 'text-red-700 dark:text-red-300' : ''}">${escapeHtml(message)}</span>`;
    let timer = 0;
    const handle = {
        close() {
            clearTimeout(timer);
            el.remove();
            if (current === handle) current = null;
        },
    };
    for (const { label, run } of actions) {
        const button = document.createElement('button');
        button.type = 'button';
        button.className = 'btn btn-ghost font-semibold text-blue-700 hover:text-blue-700 dark:text-blue-400 dark:hover:text-blue-400';
        button.textContent = label;
        button.addEventListener('click', () => {
            handle.close();
            run();
        });
        el.append(button);
    }
    if (!keep) {
        const close = document.createElement('button');
        close.type = 'button';
        close.className = 'icon-btn';
        close.setAttribute('aria-label', 'Dismiss');
        close.innerHTML = ICONS.close;
        close.addEventListener('click', handle.close);
        el.append(close);
        current = handle;
    }
    $('toasts').append(el);
    if (Number.isFinite(duration)) timer = setTimeout(handle.close, duration);
    return handle;
}

export function clearToasts() {
    current?.close();
}

// Dialogs are native <dialog>s: showModal traps focus, closes on Escape and
// returns focus. This adds closing from the backdrop and [data-close] buttons.
for (const dialog of document.querySelectorAll('dialog')) {
    let pressedBackdrop = false;
    dialog.addEventListener('pointerdown', e => { pressedBackdrop = e.target === dialog; });
    dialog.addEventListener('click', e => {
        if ((e.target === dialog && pressedBackdrop) || e.target.closest('[data-close]')) dialog.close();
    });
}
export const dialogOpen = () => document.querySelector('dialog[open]') !== null;

// Asks before something irreversible; resolves to whether it was confirmed
export function confirmDialog({ title, message, action }) {
    const dialog = $('confirmDialog');
    $('confirmTitle').textContent = title;
    $('confirmMessage').textContent = message;
    $('confirmAction').textContent = action;
    dialog.returnValue = '';
    dialog.showModal();
    return new Promise(resolve => {
        dialog.addEventListener('close', () => resolve(dialog.returnValue === 'confirm'), { once: true });
    });
}

// Copies after a click. When the browser refuses, shows the text to copy by hand.
export async function copyOrShow(text, message = 'Link copied') {
    if (await copyText(text)) {
        toast(message, { duration: 2500 });
        return true;
    }
    $('copyText').value = text;
    $('copyDialog').showModal();
    $('copyText').select();
    return false;
}

// Any [data-copy] button copies its value and briefly shows a check mark
document.addEventListener('click', async e => {
    const button = e.target.closest('[data-copy]');
    if (!button || !await copyOrShow(button.dataset.copy, button.dataset.copied)) return;
    flashCheck(button);
});
export function flashCheck(button) {
    const svg = button.querySelector('svg');
    if (!svg || button.dataset.flash) return;
    button.dataset.flash = '1';
    svg.insertAdjacentHTML('afterend', ICONS.check);
    // Green doesn't show on a filled button
    if (button.matches('.btn-primary')) svg.nextElementSibling.setAttribute('class', svg.getAttribute('class'));
    svg.style.display = 'none';
    setTimeout(() => {
        svg.nextElementSibling.remove();
        svg.style.display = '';
        delete button.dataset.flash;
    }, 1200);
}

// Menu button pattern. items: { label, icon, href | run, note, disabled }
let menu = null;
export function closeMenu(returnFocus = false) {
    if (!menu) return;
    const { el, trigger } = menu;
    menu = null;
    el.remove();
    trigger.setAttribute('aria-expanded', 'false');
    if (returnFocus) trigger.focus();
}

export function openMenu(trigger, items) {
    const reopen = menu?.trigger !== trigger;
    closeMenu();
    if (!reopen) return;
    const el = document.createElement('div');
    el.setAttribute('role', 'menu');
    el.setAttribute('aria-label', trigger.getAttribute('aria-label'));
    el.className = 'fixed z-40 w-60 max-w-[calc(100vw-1rem)] rounded-md border border-border bg-popover p-1 text-sm text-popover-foreground shadow-lg';
    for (const item of items) {
        const row = document.createElement(item.href ? 'a' : 'button');
        row.setAttribute('role', 'menuitem');
        row.tabIndex = -1;
        row.className = 'flex min-h-10 w-full items-center gap-3 rounded px-3 py-1.5 text-left hover:bg-accent focus:bg-accent focus:outline-none md:min-h-9 aria-disabled:cursor-default aria-disabled:text-muted-foreground';
        row.innerHTML = `${item.icon}<span class="min-w-0">${escapeHtml(item.label)}${item.note ? `<span class="hint block">${escapeHtml(item.note)}</span>` : ''}</span>`;
        if (item.href) {
            row.href = item.href;
            if (item.download) {
                row.setAttribute('download', '');
            } else {
                row.target = '_blank';
                row.rel = 'noopener noreferrer';
            }
        } else {
            row.type = 'button';
        }
        if (item.disabled) row.setAttribute('aria-disabled', 'true');
        row.addEventListener('click', () => {
            if (item.disabled) return;
            closeMenu(true);
            item.run?.();
        });
        el.append(row);
    }
    document.body.append(el);
    const at = trigger.getBoundingClientRect();
    const { offsetWidth: width, offsetHeight: height } = el;
    const below = at.bottom + 4 + height <= innerHeight - 8;
    el.style.top = `${Math.max(8, below ? at.bottom + 4 : at.top - height - 4)}px`;
    el.style.left = `${Math.max(8, Math.min(at.right - width, document.documentElement.clientWidth - width - 8))}px`;
    trigger.setAttribute('aria-expanded', 'true');
    menu = { el, trigger, top: at.top };
    el.firstElementChild.focus({ preventScroll: true });
    el.addEventListener('keydown', e => {
        const rows = [...el.children];
        const at = rows.indexOf(document.activeElement);
        const move = { ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: rows.length - 1 }[e.key];
        if (move !== undefined) {
            e.preventDefault();
            rows[(move + rows.length) % rows.length].focus();
        } else if (e.key === 'Escape' || e.key === 'Tab') {
            e.preventDefault();
            closeMenu(true);
        } else if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey && e.key !== ' ') {
            const key = e.key.toLowerCase();
            const order = [...rows.slice(at + 1), ...rows.slice(0, at + 1)];
            order.find(row => row.textContent.trim().toLowerCase().startsWith(key))?.focus();
        }
        // The page's shortcuts don't apply inside a menu
        e.stopPropagation();
    });
}
document.addEventListener('pointerdown', e => {
    if (menu && !menu.el.contains(e.target) && !menu.trigger.contains(e.target)) closeMenu();
});
// The scroll event of a movement that ended before the menu opened comes late
window.addEventListener('scroll', () => {
    if (menu && menu.trigger.getBoundingClientRect().top !== menu.top) closeMenu();
}, { passive: true });
window.addEventListener('resize', () => closeMenu());

// Draws text as a QR code: black on white with the standard 4-module quiet zone
function drawQr(text) {
    const canvas = $('qrCanvas');
    if (typeof qrcode !== 'function') throw new Error('the QR code library failed to load');
    qrcode.stringToBytes = qrcode.stringToBytesFuncs['UTF-8'];
    const qr = qrcode(0, 'M');
    qr.addData(text);
    qr.make();
    const margin = 4;
    const modules = qr.getModuleCount();
    const scale = Math.max(4, Math.floor(288 / (modules + 2 * margin)));
    const size = (modules + 2 * margin) * scale;
    canvas.width = size;
    canvas.height = size;
    const ctx = canvas.getContext('2d');
    ctx.fillStyle = '#fff';
    ctx.fillRect(0, 0, size, size);
    ctx.fillStyle = '#000';
    for (let row = 0; row < modules; row++) {
        for (let col = 0; col < modules; col++) {
            if (qr.isDark(row, col)) ctx.fillRect((col + margin) * scale, (row + margin) * scale, scale, scale);
        }
    }
}

// note explains caveats such as a missing decryption key
export function showQr(url, note = '') {
    $('qrUrl').textContent = url;
    $('qrNote').textContent = note;
    $('qrNote').classList.toggle('hidden', !note);
    const slug = new URL(url).pathname.split('/').filter(Boolean).pop() || 'link';
    $('qrDownload').dataset.filename = `teacup-${slug.replace(/[^\w.-]/g, '_')}-qr.png`;
    let error = '';
    try {
        drawQr(url);
    } catch (err) {
        error = `Couldn't draw the QR code: ${err.message || err}`;
    }
    $('qrError').textContent = error;
    $('qrError').classList.toggle('hidden', !error);
    $('qrCanvas').classList.toggle('hidden', Boolean(error));
    $('qrDownload').disabled = Boolean(error);
    $('qrDialog').showModal();
}
$('qrDownload').addEventListener('click', () => {
    $('qrCanvas').toBlob(blob => {
        const link = document.createElement('a');
        link.href = URL.createObjectURL(blob);
        link.download = $('qrDownload').dataset.filename;
        link.click();
        setTimeout(() => URL.revokeObjectURL(link.href), 1000);
    }, 'image/png');
});
document.addEventListener('click', e => {
    const button = e.target.closest('[data-qr]');
    if (button) showQr(button.dataset.qr, button.dataset.qrNote);
});

// Theme: "light", "dark" or "system" in localStorage; absent means light.
// theme.js applies it before first paint.
const THEME_KEY = 'teacup-theme';
const THEMES = { light: ICONS.themeLight, dark: ICONS.themeDark, system: ICONS.themeSystem };
const systemDark = matchMedia('(prefers-color-scheme: dark)');

function storedTheme() {
    try {
        const theme = localStorage.getItem(THEME_KEY);
        return theme in THEMES ? theme : 'light';
    } catch (err) {
        return 'light';
    }
}

// Held in memory too so the button still works when storage is blocked
let theme = storedTheme();
function applyTheme() {
    document.documentElement.classList.toggle('dark', theme === 'dark' || (theme === 'system' && systemDark.matches));
    const button = $('themeBtn');
    button.innerHTML = THEMES[theme];
    button.title = `Theme: ${theme} (click to change)`;
    button.setAttribute('aria-label', button.title);
}
$('themeBtn').addEventListener('click', () => {
    const names = Object.keys(THEMES);
    theme = names[(names.indexOf(theme) + 1) % names.length];
    try {
        localStorage.setItem(THEME_KEY, theme);
    } catch (err) {
        // Lasts for this page only
    }
    applyTheme();
});
systemDark.addEventListener('change', applyTheme);
// Keep other open tabs in sync
window.addEventListener('storage', e => {
    if (e.key !== THEME_KEY && e.key !== null) return;
    theme = storedTheme();
    applyTheme();
});
applyTheme();
