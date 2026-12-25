// The paste viewer: numbered lines with links to them, highlighting, rendered
// Markdown, and decrypting end-to-end encrypted pastes.
(() => {
const cfg = JSON.parse(document.getElementById('config').textContent);
const C = cfg.chunkLines;
const $ = (id) => document.getElementById(id);
const root = document.documentElement;
const linesEl = $('lines');
const chunks = linesEl.children;
const chunkText = []; // each chunk's text, read from the page or set when decrypted
const textOf = (k) => chunkText[k] ?? (chunkText[k] = chunks[k].textContent);
let total = cfg.lines; // line count
let hl = null; // highlighted HTML per line, spans balanced
let key = ''; // encrypted pastes: base64url AES key from the fragment
let filename = cfg.filename;

const getText = () => {
	const parts = [];
	for (let k = 0; k < chunks.length; k++) parts.push(textOf(k));
	return parts.join('');
};
const formatBytes = (n) => n < 1024 ? n + ' B' : n < 1048576 ? (n / 1024).toFixed(1) + ' KB' : (n / 1048576).toFixed(1) + ' MB';

const wrapBtn = $('wrap');
const syncWrap = () => wrapBtn.setAttribute('aria-pressed', root.classList.contains('wrap'));
syncWrap();
wrapBtn.addEventListener('click', () => {
	const on = root.classList.toggle('wrap');
	try { localStorage.setItem('teacup-wrap', on ? '1' : '0'); } catch {}
	syncWrap();
	keepInView();
});

$('copy').addEventListener('click', (e) => Teacup.copyFrom(e.currentTarget, getText()));

// Pastes that can't be fetched again (gone, view-limited, encrypted) are
// downloaded from the text already in the page.
const dl = $('download');
if (dl.tagName === 'BUTTON') dl.addEventListener('click', () => {
	const a = document.createElement('a');
	a.href = URL.createObjectURL(new Blob([getText()], {type: 'text/plain;charset=utf-8'}));
	a.download = filename || 'paste.txt';
	document.body.append(a);
	a.click();
	a.remove();
	setTimeout(() => URL.revokeObjectURL(a.href), 10000);
});

// Line selection lives in the fragment: #L12 or #L12-L20 (#L12-20 works
// too). Encrypted pastes already use the fragment for the key, so theirs is
// #<key>&L12-L20.
const lineHref = (n) => '#' + (key ? key + '&' : '') + 'L' + n;
let sel = null, anchor = 0;

// expand turns chunk k into one row per line: the number links to the line
// and stays beside it however the line wraps.
const proto = document.createElement('div');
proto.append(document.createElement('a'), document.createElement('code'));
const expand = (k) => {
	const chunk = chunks[k];
	if (chunk.classList.contains('rows')) return;
	const src = textOf(k);
	const lines = src.split('\n');
	const endsNL = lines.length > 1 && lines[lines.length - 1] === '';
	if (endsNL) lines.pop();
	const frag = document.createDocumentFragment();
	for (let j = 0; j < lines.length; j++) {
		const n = k * C + j + 1;
		const row = proto.cloneNode(true);
		row.firstChild.setAttribute('href', lineHref(n));
		row.firstChild.dataset.n = n;
		row.firstChild.setAttribute('aria-label', 'Line ' + n);
		const nl = endsNL || j < lines.length - 1 ? '\n' : '';
		if (hl) row.lastChild.innerHTML = hl[n - 1] + nl; else row.lastChild.textContent = lines[j] + nl;
		if (sel && n >= sel[0] && n <= sel[1]) row.classList.add('sel');
		frag.append(row);
	}
	chunk.textContent = '';
	chunk.append(frag);
	chunk.classList.add('rows');
};
// collapse turns a chunk far off screen back into text so long pastes don't
// accumulate rows, unless the reader has text selected in it.
const collapse = (k) => {
	const chunk = chunks[k];
	if (!chunk.classList.contains('rows') || getSelection().containsNode(chunk, true)) return;
	chunk.classList.remove('rows');
	chunk.textContent = textOf(k);
};
const rowOf = (n) => {
	const k = Math.floor((n - 1) / C);
	expand(k);
	return chunks[k].children[(n - 1) % C];
};
const markRows = (range, on) => {
	for (let k = Math.floor((range[0] - 1) / C); k <= Math.floor((range[1] - 1) / C); k++) {
		if (!chunks[k].classList.contains('rows')) continue;
		const rows = chunks[k].children;
		for (let n = Math.max(range[0], k * C + 1); n <= Math.min(range[1], (k + 1) * C); n++) rows[(n - 1) % C].classList.toggle('sel', on);
	}
};
// While the first selected line is on screen it stays there when wrapping
// or resizing moves the text around it.
let selInView = false;
const inView = () => {
	if (!sel || $('code').hidden) return false;
	const k = Math.floor((sel[0] - 1) / C);
	if (!chunks[k].classList.contains('rows')) return false;
	const box = chunks[k].children[(sel[0] - 1) % C].getBoundingClientRect();
	return box.bottom > 0 && box.top < innerHeight;
};
const keepInView = () => {
	if (selInView && !inView()) rowOf(sel[0]).scrollIntoView({block: 'center'});
};
addEventListener('scroll', () => { selInView = inView(); }, {passive: true});
addEventListener('resize', keepInView);

const select = (a, b, scroll) => {
	if (sel) markRows(sel, false);
	sel = null;
	selInView = false;
	if (!a || !chunks.length) return;
	a = Math.min(a, total);
	b = Math.min(b, total);
	if (a > b) [a, b] = [b, a];
	sel = [a, b];
	markRows(sel, true);
	if (scroll) rowOf(a).scrollIntoView({block: 'center'});
	selInView = inView();
};
const lineFragment = () => {
	const h = location.hash.slice(1);
	if (!cfg.encrypted) return h;
	const i = h.indexOf('&');
	return i < 0 ? '' : h.slice(i + 1);
};
const parseLines = () => {
	const m = /^L(\d+)(?:-L?(\d+))?$/.exec(lineFragment());
	return m && +m[1] >= 1 ? m : null;
};
const selectFromHash = () => {
	const m = parseLines();
	if (!m) return select(0);
	anchor = +m[1];
	select(anchor, Math.max(+(m[2] || m[1]), 1), true);
};
linesEl.addEventListener('click', (e) => {
	const a = e.target.closest('a');
	if (!a || e.button !== 0 || e.metaKey || e.ctrlKey || e.altKey) return;
	e.preventDefault();
	const n = +a.dataset.n;
	if (e.shiftKey && anchor) {
		getSelection().removeAllRanges();
		select(anchor, n);
	} else {
		anchor = n;
		select(n, n);
	}
	history.replaceState(null, '', lineHref(sel[0]) + (sel[1] > sel[0] ? '-L' + sel[1] : ''));
});
addEventListener('hashchange', () => {
	// A different key in the fragment means a different paste: start over.
	if (cfg.encrypted && location.hash.slice(1).split('&')[0] !== key) return location.reload();
	if (parseLines() && $('code').hidden) setMode('source');
	else selectFromHash();
});

// show builds rows for the chunks on and near the screen now, so the first
// paint already has line numbers, then leaves the rest to scrolling.
const show = () => {
	const ks = new Map();
	for (let k = 0; k < chunks.length; k++) ks.set(chunks[k], k);
	for (let k = 0; k < chunks.length && chunks[k].getBoundingClientRect().top < innerHeight * 2; k++) expand(k);
	const io = new IntersectionObserver((entries) => {
		for (const e of entries) (e.isIntersecting ? expand : collapse)(ks.get(e.target));
	}, {rootMargin: '100% 0px'});
	for (const chunk of chunks) io.observe(chunk);
	selectFromHash();
};

let shown = false; // rows were set up; they need the code to be visible
const setMode = (mode) => {
	const rendered = mode === 'rendered';
	if (rendered && !$('md').hasChildNodes()) $('md').append(TeacupMarkdown.render(getText()));
	$('md').hidden = !rendered;
	$('code').hidden = rendered;
	$('wrap').hidden = rendered;
	$('lang').hidden = rendered;
	$('rendered').setAttribute('aria-pressed', rendered);
	$('source').setAttribute('aria-pressed', !rendered);
	if (rendered) return;
	if (shown) return selectFromHash();
	shown = true;
	show();
};
$('rendered').addEventListener('click', () => setMode('rendered'));
$('source').addEventListener('click', () => setMode('source'));

// start shows the paste once its chunks are in the page. Markdown opens
// rendered unless the link points at lines.
const start = () => {
	const markdown = /\.(?:md|markdown)$/i.test(filename);
	$('modes').hidden = !markdown;
	if (markdown && getSize() > MAX_MARKDOWN) {
		$('rendered').disabled = true;
		$('rendered').title = 'Too large to render';
		return setMode('source');
	}
	setMode(markdown && !parseLines() ? 'rendered' : 'source');
};
// Rendering builds every element at once, so huge files stay source only.
const MAX_MARKDOWN = 512 * 1024;
const getSize = () => {
	let size = 0;
	for (let k = 0; k < chunks.length; k++) size += textOf(k).length;
	return size;
};

// highlight sets hl for text, unless highlighting doesn't apply. lang is a
// highlight.js name or alias; empty means auto-detect.
const highlight = (src, lang) => {
	if (!window.hljs || src.length > cfg.maxHighlight || new TextEncoder().encode(src).length > cfg.maxHighlight) return;
	let language = lang, detected = false;
	if (!language) {
		// Detection runs every grammar, so a prefix is enough and much cheaper.
		const cut = src.length > 32768 ? src.lastIndexOf('\n', 32768) + 1 || 32768 : src.length;
		const guess = hljs.highlightAuto(src.slice(0, cut));
		if (!guess.language || guess.relevance < 5) return;
		language = guess.language;
		detected = true;
	}
	const def = hljs.getLanguage(language);
	if (!def) return;
	$('lang').textContent = ' · ' + def.name + (detected ? ' (detected)' : '');
	// innerHTML would turn a CR (from CRLF text) into a line break.
	hl = splitLines(hljs.highlight(src, {language, ignoreIllegals: true}).value.replace(/\r/g, '&#13;'));
	for (let k = 0; k < chunks.length; k++) {
		if (!chunks[k].classList.contains('rows')) continue;
		chunks[k].classList.remove('rows');
		expand(k);
	}
};
// highlight.js is the last deferred script, so it has loaded, or failed to,
// when the document is done. The text is shown without waiting for it.
const whenLoaded = new Promise((done) => {
	if (document.readyState === 'complete') done();
	else document.addEventListener('DOMContentLoaded', done, {once: true});
});

// splitLines cuts highlight.js HTML at newlines, closing the spans open at
// each break and reopening them on the next line so every line is balanced.
// highlight.js escapes the text; the only tags it emits are these spans.
const splitLines = (html) => {
	const out = [], open = [];
	const re = /<span[^>]*>|<\/span>|\n/g;
	let line = '', last = 0, m;
	while ((m = re.exec(html))) {
		line += html.slice(last, m.index);
		last = re.lastIndex;
		if (m[0] === '\n') {
			out.push(line + '</span>'.repeat(open.length));
			line = open.join('');
		} else {
			if (m[0] === '</span>') open.pop(); else open.push(m[0]);
			line += m[0];
		}
	}
	out.push(line + html.slice(last));
	return out;
};

if (!cfg.encrypted) {
	start();
	whenLoaded.then(() => { if (window.hljs) highlight(getText(), cfg.language); });
	return;
}

// chunk splits decrypted text into chunks of C lines, like the server does.
const chunk = (src) => {
	const frag = document.createDocumentFragment();
	let start = 0;
	do {
		let end = start;
		for (let j = 0; j < C && end < src.length; j++) {
			const i = src.indexOf('\n', end);
			end = i < 0 ? src.length : i + 1;
		}
		const div = document.createElement('div');
		div.className = 'chunk';
		div.textContent = chunkText[chunkText.length] = src.slice(start, end);
		frag.append(div);
		start = end;
	} while (start < src.length);
	const last = chunkText[chunkText.length - 1];
	total = (chunkText.length - 1) * C + last.split('\n').length - (last.endsWith('\n') ? 1 : 0);
	linesEl.style.setProperty('--d', String(total).length);
	linesEl.append(frag);
};

const fail = (msg) => {
	$('reveal-box').hidden = true;
	$('error').textContent = msg;
	$('error').hidden = false;
};
const b64urlDecode = (s) => {
	const bin = atob(s.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - s.length % 4) % 4));
	const out = new Uint8Array(bin.length);
	for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
	return out;
};

// open fetches the ciphertext (a POST spends one view of a limited paste),
// decrypts iv || ciphertext with AES-GCM and renders the JSON payload.
const open = async (cryptoKey, method) => {
	let res;
	try {
		res = await fetch(cfg.raw, {method, cache: 'no-store'});
	} catch {
		return fail("Couldn't load the paste. Check your connection and try again.");
	}
	if (res.status === 404 || res.status === 410) return fail('This paste no longer exists.');
	if (!res.ok) return fail("Couldn't load the paste (HTTP " + res.status + ').');
	let payload;
	try {
		const body = (await res.text()).trim();
		if (!/^[A-Za-z0-9_-]+$/.test(body)) throw new Error('not base64url');
		const data = b64urlDecode(body);
		if (data.length < 28) throw new Error('too short');
		const plain = await crypto.subtle.decrypt({name: 'AES-GCM', iv: data.subarray(0, 12)}, cryptoKey, data.subarray(12));
		payload = JSON.parse(new TextDecoder().decode(plain));
		if (typeof payload.content !== 'string') throw new Error('no content');
	} catch {
		return fail("Couldn't decrypt this paste. The key in the link is wrong or the paste is damaged.");
	}
	let notice = cfg.afterReveal;
	if (cfg.limited) {
		const leftHdr = res.headers.get('X-Views-Left');
		if (leftHdr !== null && /^\d+$/.test(leftHdr)) {
			const left = parseInt(leftHdr, 10);
			Teacup.setViews(left);
			if (left === 0) notice = 'This paste has been deleted from the server. Copy it now if you need it.';
			else if (left === 1) notice = 'This paste can be opened 1 more time before it is deleted.';
			else notice = 'This paste can be opened ' + left + ' more times before it is deleted.';
		}
	}
	if (notice) {
		$('status').textContent = notice;
		$('status').hidden = false;
	}
	filename = typeof payload.filename === 'string' ? payload.filename.trim() : '';
	const title = filename || 'Untitled paste';
	$('name').textContent = title;
	$('name').title = title;
	document.title = title + ' · teacup';
	const dot = filename.lastIndexOf('.');
	let ext = dot < 0 ? '' : filename.slice(dot + 1).toLowerCase();
	if (ext === 'txt' || ext === 'text') ext = '';
	const text = payload.content;
	chunk(text);
	$('meta').textContent = 'Encrypted · ' + total + (total === 1 ? ' line · ' : ' lines · ') + formatBytes(new TextEncoder().encode(text).length);
	$('actions').hidden = false;
	start();
	whenLoaded.then(() => highlight(text, ext));
};

(async () => {
	const k = location.hash.slice(1).split('&')[0];
	if (!k) return fail('This link is missing its decryption key. Encrypted pastes open only with the full link, including the part after #.');
	if (!/^[A-Za-z0-9_-]{43}$/.test(k)) return fail('The decryption key in this link is invalid. Check that you copied the whole link.');
	if (!window.crypto || !crypto.subtle) return fail("This browser can't decrypt pastes on this page: WebCrypto needs a secure (https://) connection.");
	let cryptoKey;
	try {
		cryptoKey = await crypto.subtle.importKey('raw', b64urlDecode(k), 'AES-GCM', false, ['decrypt']);
	} catch {
		return fail('The decryption key in this link is invalid. Check that you copied the whole link.');
	}
	key = k;
	if (!cfg.limited) return open(cryptoKey, 'GET');
	$('reveal-box').hidden = false;
	$('reveal').addEventListener('click', (e) => {
		e.currentTarget.disabled = true;
		$('reveal-box').hidden = true;
		open(cryptoKey, 'POST');
	}, {once: true});
})();
})();
