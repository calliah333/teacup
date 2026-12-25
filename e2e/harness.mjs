// Shared setup for browser tests. Starts a throwaway server (unless
// TEACUP_URL is set), opens the system Chrome through playwright-core and
// returns a page that is already signed in.
//
// Rules that keep these tests fast:
// - Wait for conditions (locator assertions, waitForResponse), never sleeps.
// - Timeouts are short, so a broken step fails in seconds, not 30s.
// - The delete-undo window is cut to UNDO_MS via window.TEACUP_UNDO_MS.
import { execFileSync } from 'node:child_process';
import { rmSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright-core';

export const UNDO_MS = 200;
const TIMEOUT_MS = 3000;
const ROOT = fileURLToPath(new URL('..', import.meta.url));

// Runs scripts/dev-server.sh and returns { url, stop }
export function startServer() {
    if (process.env.TEACUP_URL) return { url: process.env.TEACUP_URL, stop() {} };
    const out = execFileSync(`${ROOT}scripts/dev-server.sh`, { encoding: 'utf8' });
    const env = Object.fromEntries(out.split('\n').filter(l => l.startsWith('TEACUP_')).map(l => l.split('=')));
    return {
        url: env.TEACUP_URL,
        stop() {
            try { process.kill(Number(env.TEACUP_PID)); } catch {}
            rmSync(env.TEACUP_DIR, { recursive: true, force: true });
        },
    };
}

// Returns { server, browser, page, close }. HEADED=1 shows the window.
export async function open({ signIn = true } = {}) {
    const server = startServer();
    let browser;
    try {
        browser = await chromium.launch({ channel: 'chrome', headless: !process.env.HEADED });
    } catch (err) {
        server.stop();
        throw err;
    }
    const context = await browser.newContext({ baseURL: server.url });
    // Without this a failed clipboard write opens a dialog that blocks clicks
    await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: server.url });
    await context.addInitScript(ms => { window.TEACUP_UNDO_MS = ms; }, UNDO_MS);
    context.setDefaultTimeout(TIMEOUT_MS);
    context.setDefaultNavigationTimeout(TIMEOUT_MS * 2);
    const page = await context.newPage();
    page.on('pageerror', err => console.error('page error:', err.message));
    if (signIn) await login(page);
    return {
        server, browser, page,
        async close() {
            await browser.close();
            server.stop();
        },
    };
}

export async function login(page, username = 'test', password = 'test') {
    await page.goto('/');
    await page.locator('#username').fill(username);
    await page.locator('#password').fill(password);
    await page.locator('#loginBtn').click();
    await page.locator('#sharePage').waitFor({ state: 'visible' });
}
