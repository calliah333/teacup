// UI bugs that were fixed once and shouldn't come back.
import { afterEach, beforeEach, test } from 'node:test';
import assert from 'node:assert/strict';
import { login, open } from './harness.mjs';

let t, page, errors;
beforeEach(async () => {
    t = await open();
    page = t.page;
    errors = [];
    page.on('pageerror', err => errors.push(err.message));
});
afterEach(async () => {
    await t?.close();
    assert.deepEqual(errors, []);
});

const api = async (method, path, options) => (await page.request.fetch(path, { method, ...options })).json();
const paste = form => api('POST', '/paste', { form });
const upload = name => api('POST', '/upload', { multipart: { file: { name, mimeType: 'text/plain', buffer: Buffer.from('x') } } });
// Holds every DELETE back until the returned function is called
async function holdDeletes() {
    let release;
    const held = new Promise(resolve => { release = resolve; });
    await page.route('**/api/**', async route => {
        if (route.request().method() === 'DELETE') await held;
        await route.continue();
    });
    return release;
}

test('signing out clears the draft', async () => {
    await page.locator('#textTab').click();
    await page.locator('#pasteContent').fill('secret');
    await page.locator('#pasteFilename').fill('secret.txt');
    await page.waitForFunction(() => localStorage.getItem('teacup-paste-draft'));
    await page.locator('#logoutBtn').click();
    await page.locator('#loginPage').waitFor();
    await login(page); // also leaves the page, which saves pending drafts
    await page.locator('#textTab').click();
    assert.equal(await page.locator('#pasteContent').inputValue(), '');
    assert.equal(await page.evaluate(() => localStorage.getItem('teacup-paste-draft')), null);
});

test('signing out waits for a bulk deletion', async () => {
    for (let i = 0; i < 12; i++) await upload(`f${i}.txt`);
    await page.reload();
    const release = await holdDeletes();
    await page.locator('#libraryList [role=row]').nth(11).waitFor();
    for (const box of await page.locator('#libraryList [data-do=select]').all()) await box.check();
    await page.locator('#bulkDelete').click();
    await page.locator('dialog[open]').getByRole('button', { name: 'Delete' }).click();
    await page.getByText('Deleting 12').waitFor();
    let signedOut = false;
    page.on('request', r => { signedOut ||= r.url().endsWith('/logout'); });
    await page.locator('#logoutBtn').click();
    assert.equal(signedOut, false);
    release();
    await page.locator('#loginPage').waitFor();
    await login(page);
    assert.equal((await api('GET', '/api/files')).files.length, 0);
});

test('a code being deleted can be used again', async () => {
    await api('POST', '/shorten', { data: { url: 'https://example.com/old', custom_code: 'again' } });
    await page.reload();
    const release = await holdDeletes();
    const sent = page.waitForRequest(r => r.method() === 'DELETE');
    await page.getByRole('button', { name: 'Delete again' }).click();
    await sent;
    await page.locator('#linkTab').click();
    await page.locator('#urlInput').fill('https://example.com/new');
    await page.locator('#customCode').fill('again');
    await page.locator('#shortenBtn').click();
    release();
    await page.getByText('Link shortened').first().waitFor();
    const { urls } = await api('GET', '/api/urls');
    assert.deepEqual(urls.map(u => u.original_url), ['https://example.com/new']);
});

test('an expired session on the Developer page returns to sign-in', async () => {
    await page.goto('/#developer');
    await page.locator('#developerPage').waitFor();
    await page.waitForLoadState('networkidle');
    await page.clock.install({ time: Date.now() + 10 * 60 * 1000 });
    await page.context().clearCookies();
    await page.locator('[data-curl=upload]').click();
    await page.locator('#loginPage').waitFor();
});

test('an encrypted file stays usable after it expires', async () => {
    const body = await page.evaluate(async () => {
        await new Promise((resolve, reject) => {
            const script = Object.assign(document.createElement('script'), { src: '/static/filecrypt.js', onload: resolve, onerror: reject });
            document.head.append(script);
        });
        const form = new FormData();
        form.append('encrypted', 'true');
        form.append('file', await TeacupCrypto.encryptFile(new File(['hello'], 'hello.txt', { type: 'text/plain' }), 'pw'));
        return (await fetch('/upload', { method: 'POST', body: form })).json();
    });
    const [file] = body.files;
    await page.goto(`/f/${file.hash}`);
    await page.locator('#password').fill('pw');
    await page.locator('#decrypt').click();
    await page.locator('#result').waitFor();
    await api('DELETE', `/api/files/${file.hash}`);
    await page.evaluate(() => {
        const gone = new Promise(resolve => document.addEventListener('teacup:gone', resolve, { once: true }));
        Teacup.refresh();
        return gone;
    });
    assert.equal(await page.locator('#error').isVisible(), false);
    assert.equal(await page.locator('#preview pre').textContent(), 'hello');
});

test('line links added before revealing an encrypted paste', async () => {
    await page.locator('#textTab').click();
    await page.locator('#pasteContent').fill(Array.from({ length: 9 }, (_, i) => `line ${i + 1}`).join('\n'));
    await page.locator('#pasteEncrypt').check();
    await page.locator('#viewOptions input[type=radio][value="1"]').check({ force: true });
    const [response] = await Promise.all([
        page.waitForResponse(r => r.url().endsWith('/paste')),
        page.locator('#pasteBtn').click(),
    ]);
    const { hash } = await response.json();
    const link = page.locator(`a[href*="/p/${hash}#"]`).first();
    await page.goto(await link.getAttribute('href'));
    await page.locator('#reveal').waitFor();
    await page.evaluate(() => new Promise(done => {
        addEventListener('hashchange', () => setTimeout(done), { once: true });
        location.hash += '&L5';
    }));
    assert.equal(await page.locator('#code').isVisible(), false);
    await page.locator('#reveal').click();
    await page.locator('#lines .sel').waitFor();
    assert.equal(await page.locator('#lines .sel code').textContent(), 'line 5\n');
    assert.equal(await page.locator('#lines .rows a').count(), 9);
});

test('blank Markdown labels are not links', async () => {
    const { hash } = await paste({ filename: 'a.md', content: '[ ]: https://example.com\n\n- [ ] todo [] and [x]\n\n[x]: https://example.org\n' });
    await page.goto(`/p/${hash}`);
    await page.locator('#md li').waitFor();
    assert.deepEqual(await page.locator('#md a').evaluateAll(links => links.map(a => a.href)), ['https://example.org/']);
});

test('the theme button works on every kind of page', async () => {
    const { files: [file] } = await upload('a.txt');
    const { hash } = await paste({ content: 'x' });
    const { bundle } = await api('POST', '/api/bundles', { data: { hashes: [file.hash] } });
    for (const [path, button] of [['/', '#themeBtn'], [`/f/${file.hash}`, '#theme'], [`/p/${hash}`, '#theme'], [`/b/${bundle.id}`, '#theme'], ['/p/missing', '#theme']]) {
        await page.goto(path);
        await page.evaluate(() => localStorage.setItem('teacup-theme', 'constructor'));
        await page.reload();
        assert.match(await page.locator(button).getAttribute('title'), /^Theme: light/);
        await page.locator(button).click();
        assert.ok(await page.evaluate(() => document.documentElement.classList.contains('dark')), path);
        await page.reload();
        assert.ok(await page.evaluate(() => document.documentElement.classList.contains('dark')), path);
    }
});
