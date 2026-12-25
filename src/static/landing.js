// The /f/ page: copy link, text preview, and decrypting files in the browser.
(() => {
    const $ = (id) => document.getElementById(id);
    const file = $('file');
    const raw = file.dataset.raw;
    const limited = 'limited' in file.dataset;
    const encrypted = 'encrypted' in file.dataset;
    const preview = $('preview');
    // Same limit as maxTextPreview in landing.go.
    const MAX_TEXT = 128 * 1024;

    const showError = (message) => {
        $('error').textContent = message;
        $('error').hidden = !message;
    };

    for (const btn of document.querySelectorAll('.copy-link')) {
        btn.hidden = false;
        btn.addEventListener('click', () => Teacup.copyFrom(btn, location.origin + location.pathname));
    }

    // A preview the browser can't decode is dropped; the download remains.
    const dropIfBroken = (el) => {
        const drop = () => { preview.hidden = true; };
        el.addEventListener('error', drop);
        if (el.error || (el.tagName === 'IMG' && el.complete && !el.naturalWidth)) drop();
    };

    const showText = (pre, buffer) => {
        let text;
        try {
            text = new TextDecoder('utf-8', { fatal: true }).decode(buffer);
        } catch (err) {
            return; // not text after all
        }
        if (text.includes('\0')) return;
        pre.textContent = text;
        preview.hidden = false;
    };

    if (!encrypted) {
        const media = preview?.querySelector('img, video, audio');
        if (media) dropIfBroken(media);
        if ($('text')) {
            fetch(raw).then(async (res) => { if (res.ok) showText($('text'), await res.arrayBuffer()); }).catch(() => {});
        }
        document.addEventListener('teacup:gone', () => {
            $('actions').hidden = true;
            if ($('limit')) $('limit').hidden = true;
            showError('This file has expired or was deleted.');
        });
        // Opening or downloading used a view; the page may still be here.
        for (const form of document.querySelectorAll('#actions form')) {
            form.addEventListener('submit', () => setTimeout(Teacup.refresh, 1000));
        }
        return;
    }

    // Encrypted files. The uploader chose the name and type inside the
    // ciphertext, so neither is trusted: only these types are shown, each as
    // exactly the type listed, and everything else is only downloaded.
    const MEDIA = {
        img: ['image/png', 'image/jpeg', 'image/gif', 'image/webp', 'image/avif'],
        video: ['video/mp4', 'video/webm', 'video/ogg', 'video/quicktime'],
        audio: ['audio/mpeg', 'audio/mp4', 'audio/ogg', 'audio/wav', 'audio/webm', 'audio/flac', 'audio/aac', 'audio/x-m4a', 'audio/x-wav'],
    };
    const form = $('unlock');
    const input = $('password');
    const button = $('decrypt');
    let ciphertext = null; // kept so a wrong password doesn't cost another view
    let atRisk = false; // the server's copy may be gone and nothing is saved yet

    if (!globalThis.crypto?.subtle) {
        showError('Decryption only works over a secure connection. Open this page with https:// instead of http://.' + (limited ? ' No view has been used.' : ''));
        return;
    }
    form.hidden = false;
    document.addEventListener('teacup:gone', () => {
        if (ciphertext) return;
        form.hidden = true;
        if ($('limit')) $('limit').hidden = true;
        showError('This file has expired or was deleted.');
    });
    addEventListener('beforeunload', (e) => { if (atRisk) e.preventDefault(); });

    const download = async () => {
        let res;
        try {
            res = await fetch(raw, { method: limited ? 'POST' : 'GET', cache: 'no-store' });
        } catch (err) {
            throw new Error("Couldn't download the file. Check your connection and try again.");
        }
        if (res.status === 404) throw new Error('This file has expired or was deleted.');
        if (!res.ok) throw new Error(`Couldn't download the file (HTTP ${res.status}).`);
        const left = res.headers.get('X-Views-Left');
        if (limited && left !== null) Teacup.setViews(Number(left));
        try {
            ciphertext = await res.arrayBuffer();
        } catch (err) {
            throw new Error('The download was interrupted.' + (limited ? ' It used a view; trying again uses another.' : ' Try again.'));
        }
        if (!limited) return;
        atRisk = true;
        button.textContent = 'Decrypt';
        const status = Number(left) === 0 ? 'The file has been deleted from the server and now exists only in this tab. ' : 'The view has been used. ';
        $('limit').textContent = status + 'Trying another password here uses no more views.';
    };

    const show = ({ name, blob, type }) => {
        // Control and direction-override characters can disguise an extension.
        name = name.replace(/[\u0000-\u001f\u007f\u200e\u200f\u202a-\u202e\u2066-\u2069]/g, '').trim() || 'file';
        type = type.split(';')[0].trim().toLowerCase();
        form.remove();
        $('about').hidden = true;
        $('name').textContent = name;
        document.title = `${name} · teacup`;
        $('kind').textContent = 'Decrypted';
        $('kind').title = type;
        $('size').textContent = formatBytes(blob.size);
        if ($('limit') && atRisk) {
            $('limit').textContent = $('views') ? 'The view has been used. Download the file if you want to keep it.'
                : 'The file has been deleted from the server. Download it now if you want to keep it.';
        }

        const save = $('save');
        const url = URL.createObjectURL(new Blob([blob], { type: 'application/octet-stream' }));
        save.addEventListener('click', () => {
            const a = document.createElement('a');
            a.href = url;
            a.download = name;
            a.click();
            atRisk = false;
        });
        $('result').hidden = false;
        save.focus();

        const tag = Object.keys(MEDIA).find((t) => MEDIA[t].includes(type));
        if (tag) {
            const el = document.createElement(tag);
            if (tag === 'img') el.alt = name; else el.controls = true;
            preview.append(el);
            preview.hidden = false;
            dropIfBroken(el);
            el.src = URL.createObjectURL(new Blob([blob], { type }));
        } else if (blob.size > 0 && blob.size <= MAX_TEXT && (type === 'text/plain' || /\.(txt|text|md|markdown|log|csv|json|ya?ml|toml|ini)$/i.test(name))) {
            const pre = document.createElement('pre');
            pre.tabIndex = 0;
            pre.setAttribute('aria-label', 'File contents');
            preview.append(pre);
            blob.arrayBuffer().then((buffer) => showText(pre, buffer));
        }
    };
    // Matches formatBytes in viewer.go.
    const formatBytes = (n) => n < 1024 ? `${n} B` : n < 1048576 ? `${(n / 1024).toFixed(1)} KB` : `${(n / 1048576).toFixed(1)} MB`;

    form.addEventListener('submit', async (e) => {
        e.preventDefault();
        const progress = $('progress');
        showError('');
        button.disabled = true;
        try {
            if (!ciphertext) {
                progress.textContent = 'Downloading…';
                await download();
            }
            progress.textContent = 'Decrypting…';
            show(await TeacupCrypto.decryptFile(ciphertext, input.value));
            ciphertext = null;
        } catch (err) {
            if (err.code === 'password') {
                showError('Wrong password. Try again.');
                input.select();
                input.focus();
            } else if (err.code === 'format' || ciphertext) {
                showError("This file is damaged and can't be decrypted.");
            } else {
                showError(err.message);
            }
        } finally {
            progress.textContent = '';
            button.disabled = false;
        }
    });
})();
