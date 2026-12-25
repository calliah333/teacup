// Password encryption for files, shared by the upload form and the /f/ page.
//
// Format: "TCF1" | 16-byte salt | 12-byte IV | AES-256-GCM ciphertext.
// The key is PBKDF2-SHA256(password, salt, 600000 rounds). The plaintext is a
// big-endian uint32 length, that many bytes of JSON {name, type}, then the
// file, so the server never sees the real filename.
globalThis.TeacupCrypto = (() => {
    const MAGIC = new TextEncoder().encode('TCF1');
    const ROUNDS = 600000;
    const HEADER = 4 + 16 + 12;

    async function deriveKey(password, salt, usage) {
        const base = await crypto.subtle.importKey('raw', new TextEncoder().encode(password), 'PBKDF2', false, ['deriveKey']);
        return crypto.subtle.deriveKey({ name: 'PBKDF2', hash: 'SHA-256', salt, iterations: ROUNDS }, base, { name: 'AES-GCM', length: 256 }, false, [usage]);
    }

    // Size on the server of file once encrypted, to check against limits.
    function encryptedSize(file) {
        return HEADER + 16 + 4 + new TextEncoder().encode(JSON.stringify({ name: file.name, type: file.type })).length + file.size;
    }

    async function encryptFile(file, password) {
        const salt = crypto.getRandomValues(new Uint8Array(16));
        const iv = crypto.getRandomValues(new Uint8Array(12));
        const meta = new TextEncoder().encode(JSON.stringify({ name: file.name, type: file.type }));
        const length = new Uint8Array(4);
        new DataView(length.buffer).setUint32(0, meta.length);
        const plain = await new Blob([length, meta, file]).arrayBuffer();
        const key = await deriveKey(password, salt, 'encrypt');
        const sealed = await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, key, plain);
        return new Blob([MAGIC, salt, iv, sealed], { type: 'application/octet-stream' });
    }

    // Resolves to {name, type, blob}. Rejects with an Error whose code is
    // 'format' (not an encrypted file) or 'password' (wrong or corrupted).
    // type comes from the uploader: only render it when it is known to be safe.
    async function decryptFile(buffer, password) {
        const data = new Uint8Array(buffer);
        if (data.length < HEADER + 20 || MAGIC.some((b, i) => data[i] !== b)) {
            throw Object.assign(new Error('Not an encrypted file'), { code: 'format' });
        }
        const key = await deriveKey(password, data.subarray(4, 20), 'decrypt');
        let plain;
        try {
            plain = await crypto.subtle.decrypt({ name: 'AES-GCM', iv: data.subarray(20, 32) }, key, data.subarray(32));
        } catch (err) {
            throw Object.assign(new Error('Wrong password'), { code: 'password' });
        }
        const metaLength = new DataView(plain).getUint32(0);
        const meta = JSON.parse(new TextDecoder().decode(new Uint8Array(plain, 4, metaLength)));
        const type = String(meta.type || 'application/octet-stream');
        return { name: String(meta.name || 'file'), type, blob: new Blob([new Uint8Array(plain, 4 + metaLength)], { type }) };
    }

    return { encryptFile, decryptFile, encryptedSize };
})();
