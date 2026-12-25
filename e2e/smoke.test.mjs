// Paste text, find it in the library, delete it, and check it is gone for good.
import { after, before, test } from 'node:test';
import assert from 'node:assert/strict';
import { open } from './harness.mjs';

let t;
before(async () => { t = await open(); });
after(async () => { await t?.close(); });

test('paste, list, delete', async () => {
    const { page } = t;
    const name = `smoke-${Date.now()}.txt`;

    await page.locator('#textTab').click();
    await page.locator('#pasteContent').fill('hello from the smoke test\n');
    await page.locator('#pasteFilename').fill(name);
    const [created] = await Promise.all([
        page.waitForResponse(r => r.url().endsWith('/paste') && r.request().method() === 'POST'),
        page.locator('#pasteBtn').click(),
    ]);
    assert.equal(created.status(), 200);

    const row = page.locator('#libraryList [role=row]', { hasText: name });
    await row.waitFor();

    // The row goes at once; the DELETE is sent when the (shortened) undo window ends
    const deleted = page.waitForResponse(r => r.request().method() === 'DELETE' && r.url().includes('/api/files/'));
    await page.getByRole('button', { name: `Delete ${name}` }).click();
    await row.waitFor({ state: 'detached' });
    assert.equal((await deleted).status(), 200);

    // Still gone after a reload, and on the server
    await page.reload();
    await page.locator('#libraryLoading').waitFor({ state: 'hidden' });
    assert.equal(await row.count(), 0);
    const { files } = await (await page.request.get('/api/files')).json();
    assert.ok(!files.some(f => f.filename === name), `${name} is still listed by /api/files`);
});
