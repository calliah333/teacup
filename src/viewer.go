package main

import (
	"bufio"
	"bytes"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

// pasteState describes the view limit around one paste render.
type pasteState struct {
	Limited   bool // the paste has a view limit (max_views)
	ViewsLeft int  // views remaining after this render; limited pastes only
	Deleted   bool // this render used the last view and the paste is gone
}

const (
	hljsVersion      = "11.11.1"
	hljsScriptSRI    = "sha384-RH2xi4eIQ/gjtbs9fUXM68sLSi99C7ZWBRX1vDrVv6GQXRibxXLbwO2NGZB74MbU"
	hljsStyleSRI     = "sha384-eFTL69TLRZTkNfYZOLM+G04821K1qZao/4QLJbet1pP4tcF+fdXq/9CdqAbWRl/L"
	hljsDarkStyleSRI = "sha384-wH75j6z1lH97ZOpMOInqhgKzFkAInZPPSPlZpYKYTOqsaizPvhQZmAtLcPKXpLyH"
	hljsBase         = "https://cdnjs.cloudflare.com/ajax/libs/highlight.js/" + hljsVersion + "/"
	// Highlighting larger pastes would stall the browser.
	maxHighlightBytes = 256 << 10
	// pasteChunkLines is how many lines the page turns into numbered rows
	// at a time. A row per line is what keeps numbers aligned with wrapped
	// lines, but a million rows take Chrome minutes to parse and lay out, so
	// the server sends plain text in chunks and the script builds rows only
	// for chunks near the viewport.
	pasteChunkLines = 500

	deletedNotice = "This paste has been deleted from the server. Copy it now if you need it."
)

// pasteCSP allows highlight.js from cdnjs and the page's own nonce'd script.
func pasteCSP(nonce string) string {
	return "default-src 'none'; script-src 'nonce-" + nonce + "' https://cdnjs.cloudflare.com; style-src 'unsafe-inline' https://cdnjs.cloudflare.com; img-src data:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
}

// The page is split around the paste text ("head" and "tail") so
// renderPaste can stream the text straight from the file bytes instead of
// building one huge string; pastes can be up to MAX_FILE_SIZE.
var pasteTmpl = template.Must(template.New("paste").Parse(`{{define "head"}}<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex"><title>{{.Title}} · teacup</title>
{{if .Highlight}}<link rel="stylesheet" id="hl-light" media="(prefers-color-scheme: light)" href="` + hljsBase + `styles/github.min.css" integrity="` + hljsStyleSRI + `" crossorigin="anonymous">
<link rel="stylesheet" id="hl-dark" media="(prefers-color-scheme: dark)" href="` + hljsBase + `styles/github-dark.min.css" integrity="` + hljsDarkStyleSRI + `" crossorigin="anonymous">{{end}}
<script nonce="{{.Nonce}}">
(() => {
	// Runs before first paint so a stored theme or wrap choice doesn't flash.
	const root = document.documentElement;
	const get = (k) => { try { return localStorage.getItem(k); } catch { return null; } };
	const applyTheme = (t) => {
		// Absent means light; "system" follows prefers-color-scheme.
		if (t !== 'dark' && t !== 'system') t = 'light';
		if (t === 'system') t = '';
		if (t) root.dataset.theme = t; else delete root.dataset.theme;
		const light = document.getElementById('hl-light'), dark = document.getElementById('hl-dark');
		if (light && dark) {
			light.media = t ? (t === 'light' ? 'all' : 'not all') : '(prefers-color-scheme: light)';
			dark.media = t ? (t === 'dark' ? 'all' : 'not all') : '(prefers-color-scheme: dark)';
		}
	};
	applyTheme(get('teacup-theme'));
	root.classList.toggle('wrap', get('teacup-wrap') === '1');
	addEventListener('storage', (e) => { if (e.key === 'teacup-theme') applyTheme(e.newValue); });
})();
</script>
<style>
:root { --bg: #f8fafc; --panel: #fff; --fg: #0f172a; --muted: #64748b; --border: #e2e8f0; --gutter: #94a3b8; --sel: #fff8c5; --warn-bg: #fef3c7; --warn-fg: #78350f; --err-bg: #fee2e2; --err-fg: #991b1b; color-scheme: light; }
@media (prefers-color-scheme: dark) {
	:root:not([data-theme=light]) { --bg: #020617; --panel: #0f172a; --fg: #e2e8f0; --muted: #94a3b8; --border: #1e293b; --gutter: #475569; --sel: #3a3212; --warn-bg: #422006; --warn-fg: #fde68a; --err-bg: #450a0a; --err-fg: #fecaca; color-scheme: dark; }
}
:root[data-theme=dark] { --bg: #020617; --panel: #0f172a; --fg: #e2e8f0; --muted: #94a3b8; --border: #1e293b; --gutter: #475569; --sel: #3a3212; --warn-bg: #422006; --warn-fg: #fde68a; --err-bg: #450a0a; --err-fg: #fecaca; color-scheme: dark; }
[hidden] { display: none !important; }
body { font: 14px/1.5 system-ui, sans-serif; margin: 0; background: var(--bg); color: var(--fg); }
header { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem .75rem; padding: .75rem 1rem; background: var(--panel); border-bottom: 1px solid var(--border); position: sticky; top: 0; z-index: 1; }
header h1 { font-size: 1rem; margin: 0; flex: 1; min-width: 8rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.meta { color: var(--muted); font-size: .8rem; }
.actions { display: flex; flex-wrap: wrap; gap: .5rem; }
.btn { font: inherit; font-size: .8rem; padding: .3rem .7rem; border: 1px solid var(--border); border-radius: .375rem; background: var(--panel); color: inherit; text-decoration: none; cursor: pointer; }
.btn:hover { background: var(--bg); }
.btn[aria-pressed=true] { background: var(--fg); border-color: var(--fg); color: var(--panel); }
.notice { margin: 1rem; padding: .75rem 1rem; background: var(--warn-bg); border-radius: .375rem; color: var(--warn-fg); }
.notice.error { background: var(--err-bg); color: var(--err-fg); }
.notice .btn { margin-left: .5rem; }
.code { margin: 1rem; background: var(--panel); border: 1px solid var(--border); border-radius: .5rem; overflow: auto; }
.lines { padding: .75rem 0; min-width: max-content; font: 13px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace; tab-size: 4; }
.lines.hljs { background: transparent; color: var(--fg); }
.wrap .lines { min-width: 0; }
/* A chunk not turned into rows yet is plain text indented to where the
   rows' code column starts, so building its rows doesn't move anything. */
.chunk { white-space: pre; padding: 0 1rem 0 calc(var(--d, 1) * 1ch + 2.75rem + 1px); }
.wrap .chunk { white-space: pre-wrap; overflow-wrap: anywhere; }
.chunk.rows { padding: 0; }
.rows > div { display: flex; scroll-margin-top: 5rem; }
.rows > div > a { flex: none; width: calc(var(--d, 1) * 1ch); padding: 0 .75rem 0 1rem; border-right: 1px solid var(--border); text-align: right; color: var(--gutter); text-decoration: none; user-select: none; }
.rows > div > a::before { content: attr(data-n); }
.rows > div > a:hover, .rows > div.sel > a { color: var(--fg); }
.rows > div > code { flex: 1; padding: 0 1rem; font: inherit; white-space: pre; }
.wrap .rows > div > code { min-width: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
.rows > div.sel { background: var(--sel); }
</style></head>
<body>
<header><h1 id="name">{{.Title}}</h1><span class="meta"><span id="meta">{{.Meta}}</span><span id="lang"></span></span>
<div class="actions" id="actions"{{if .Encrypted}} hidden{{end}}>
<button type="button" class="btn" id="wrap" aria-pressed="false">Wrap</button>
<button type="button" class="btn" id="copy">Copy</button>
{{if .DownloadURL}}<a class="btn" id="download" href="{{.DownloadURL}}">Download</a>{{else}}<button type="button" class="btn" id="download">Download</button>{{end}}
{{if .RawURL}}<a class="btn" href="{{.RawURL}}">Raw</a>{{end}}
</div></header>
{{with .Notice}}<div class="notice">{{.}}</div>{{end}}
{{if .Encrypted}}<div class="notice" id="reveal-box" hidden>{{.RevealNotice}}<button type="button" class="btn" id="reveal">{{.RevealLabel}}</button></div>
<div class="notice" id="status" hidden></div>
<div class="notice error" id="error" hidden></div>
<noscript><div class="notice error">This paste is end-to-end encrypted. Enable JavaScript to decrypt it.</div></noscript>
{{end}}<div class="code" id="code"{{if .Encrypted}} hidden{{end}}><div id="lines" class="lines" style="--d: {{.Digits}}">{{end}}

{{define "tail"}}</div></div>
{{if .Highlight}}<script src="` + hljsBase + `highlight.min.js" integrity="` + hljsScriptSRI + `" crossorigin="anonymous"></script>{{end}}
<script nonce="{{.Nonce}}">
(() => {
const cfg = {{.Config}};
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
});

$('copy').addEventListener('click', async (e) => {
	const btn = e.currentTarget;
	try {
		await navigator.clipboard.writeText(getText());
		btn.textContent = 'Copied';
	} catch {
		btn.textContent = 'Copy failed';
	}
	setTimeout(() => btn.textContent = 'Copy', 1500);
});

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

// Line selection lives in the fragment: #L12 or #L12-20. Encrypted pastes
// already use the fragment for the key, so theirs is #<key>&L12-20.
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
const select = (a, b, scroll) => {
	if (sel) markRows(sel, false);
	sel = null;
	if (!a || !chunks.length) return;
	a = Math.min(a, total);
	b = Math.min(b, total);
	if (a > b) [a, b] = [b, a];
	sel = [a, b];
	markRows(sel, true);
	if (scroll) rowOf(a).scrollIntoView({block: 'center'});
};
const lineFragment = () => {
	const h = location.hash.slice(1);
	if (!cfg.encrypted) return h;
	const i = h.indexOf('&');
	return i < 0 ? '' : h.slice(i + 1);
};
const selectFromHash = () => {
	const m = /^L(\d+)(?:-L?(\d+))?$/.exec(lineFragment());
	if (!m || +m[1] < 1) return select(0);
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
	history.replaceState(null, '', lineHref(sel[0]) + (sel[1] > sel[0] ? '-' + sel[1] : ''));
});
addEventListener('hashchange', () => {
	// A different key in the fragment means a different paste: start over.
	if (cfg.encrypted && location.hash.slice(1).split('&')[0] !== key) return location.reload();
	selectFromHash();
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
	linesEl.classList.add('hljs');
	// innerHTML would turn a CR (from CRLF text) into a line break.
	hl = splitLines(hljs.highlight(src, {language, ignoreIllegals: true}).value.replace(/\r/g, '&#13;'));
};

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
	if (window.hljs) highlight(getText(), cfg.language);
	show();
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
	document.title = title + ' · teacup';
	const dot = filename.lastIndexOf('.');
	let ext = dot < 0 ? '' : filename.slice(dot + 1).toLowerCase();
	if (ext === 'txt' || ext === 'text') ext = '';
	const text = payload.content;
	chunk(text);
	highlight(text, ext);
	$('meta').textContent = 'Encrypted · ' + total + (total === 1 ? ' line · ' : ' lines · ') + formatBytes(new TextEncoder().encode(text).length);
	$('actions').hidden = false;
	$('code').hidden = false;
	show();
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
</script>
</body></html>{{end}}`))

type pasteView struct {
	Title, Meta, Notice, RawURL, DownloadURL, Nonce string
	RevealNotice, RevealLabel                       string // encrypted, view-limited pastes
	Digits                                          int    // width of the largest line number
	Highlight, Encrypted                            bool
	Config                                          pasteConfig
}

// pasteConfig is handed to the page script as JSON.
type pasteConfig struct {
	Language     string `json:"language"` // highlight.js name from the extension; empty = auto-detect
	Lines        int    `json:"lines"`    // unknown (0) for encrypted pastes until decrypted
	ChunkLines   int    `json:"chunkLines"`
	MaxHighlight int    `json:"maxHighlight"`
	Encrypted    bool   `json:"encrypted"`
	Raw          string `json:"raw"`
	Filename     string `json:"filename"`
	Limited      bool   `json:"limited"`
	AfterReveal  string `json:"afterReveal"` // notice shown once a limited encrypted paste is revealed
}

func countFileLines(f *os.File) (lines int, size int64, err error) {
	buf := make([]byte, 64<<10)
	var lastByte byte
	for {
		n, readErr := f.Read(buf)
		if n > 0 {
			size += int64(n)
			lines += bytes.Count(buf[:n], []byte{'\n'})
			lastByte = buf[n-1]
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return 0, 0, readErr
		}
	}
	if size == 0 || lastByte != '\n' {
		lines++
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, 0, err
	}
	return lines, size, nil
}

func renderPaste(w http.ResponseWriter, rec FileRecord, f *os.File, st pasteState) {
	lines, size, err := countFileLines(f)
	if err != nil {
		log.Printf("Error reading paste %s: %v", rec.FilePath, err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	language := strings.ToLower(strings.TrimPrefix(rec.ext(), "."))
	if language == "txt" || language == "text" {
		language = ""
	}

	nonce := randomID(26)
	raw := "/" + rec.Hash + rec.ext()
	view := pasteView{
		Title:     rec.Filename,
		Meta:      countLines(lines) + " · " + formatBytes(size),
		Nonce:     nonce,
		Digits:    len(strconv.Itoa(lines)),
		Highlight: size <= maxHighlightBytes,
		Config: pasteConfig{
			Language:     language,
			Lines:        lines,
			ChunkLines:   pasteChunkLines,
			MaxHighlight: maxHighlightBytes,
			Raw:          raw,
			Filename:     rec.Filename,
			Limited:      st.Limited,
		},
	}
	switch {
	case st.Deleted:
		view.Notice = deletedNotice
	case st.Limited:
		view.Notice = viewsLeftNotice(st.ViewsLeft)
	default:
		// Only unlimited pastes can be fetched again without the
		// confirmation page or spending a view.
		view.RawURL = raw
		view.DownloadURL = raw + "?dl=1"
	}

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", pasteCSP(nonce))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	if st.Limited {
		h.Set("Cache-Control", "no-store")
	}
	if err := pasteTmpl.ExecuteTemplate(w, "head", view); err != nil {
		log.Printf("Error rendering paste %s: %v", rec.Hash, err)
		return
	}
	if err := writeChunksStream(w, f); err != nil {
		log.Printf("Error rendering paste %s: %v", rec.Hash, err)
		return
	}
	if err := pasteTmpl.ExecuteTemplate(w, "tail", view); err != nil {
		log.Printf("Error rendering paste %s: %v", rec.Hash, err)
	}
}

// writeChunksStream streams r as escaped text in chunks of pasteChunkLines
// lines without buffering the entire file in memory. An empty paste still
// gets one (empty) chunk.
func writeChunksStream(w io.Writer, r io.Reader) error {
	br := bufio.NewReaderSize(r, 64<<10)
	bw := bufio.NewWriterSize(w, 64<<10)
	inChunk := false
	chunkLines := 0
	wroteAny := false

	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			wroteAny = true
			if !inChunk {
				bw.WriteString(`<div class="chunk">`)
				inChunk = true
			}
			if !utf8.Valid(line) {
				line = bytes.ToValidUTF8(line, []byte("\uFFFD"))
			}
			writeEscaped(bw, line)
			if line[len(line)-1] == '\n' {
				chunkLines++
				if chunkLines >= pasteChunkLines {
					bw.WriteString(`</div>`)
					inChunk = false
					chunkLines = 0
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if !wroteAny {
		bw.WriteString(`<div class="chunk"></div>`)
	} else if inChunk {
		bw.WriteString(`</div>`)
	}
	return bw.Flush()
}

// writeEscaped escapes b for HTML element content. CR is written as a
// character reference because the HTML parser would otherwise turn a lone
// CR into a line break, shifting every line number after it, and drop the
// CR of CRLF.
func writeEscaped(bw *bufio.Writer, b []byte) {
	start := 0
	for i, c := range b {
		var esc string
		switch c {
		case '&':
			esc = "&amp;"
		case '<':
			esc = "&lt;"
		case '>':
			esc = "&gt;"
		case '\r':
			esc = "&#13;"
		case 0:
			esc = "\uFFFD"
		default:
			continue
		}
		bw.Write(b[start:i])
		bw.WriteString(esc)
		start = i + 1
	}
	bw.Write(b[start:])
}

func countLines(n int) string {
	if n == 1 {
		return "1 line"
	}
	return strconv.Itoa(n) + " lines"
}

func viewsLeftNotice(n int) string {
	if n == 1 {
		return "This paste can be opened 1 more time before it is deleted."
	}
	return fmt.Sprintf("This paste can be opened %d more times before it is deleted.", n)
}

func formatBytes(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
}

// renderEncryptedPaste renders the shell page for an end-to-end encrypted
// paste. The browser fetches the ciphertext from the raw URL and decrypts it
// with the key in the URL fragment; st.ViewsLeft counts views before reveal.
// The server never sees the plaintext, so the shell carries no content and
// isn't counted as a view itself.
func renderEncryptedPaste(w http.ResponseWriter, rec FileRecord, st pasteState) {
	nonce := randomID(26)
	view := pasteView{
		Title:     "Encrypted paste",
		Meta:      "End-to-end encrypted",
		Nonce:     nonce,
		Digits:    1,
		Highlight: true, // the size is unknown until decrypted
		Encrypted: true,
		Config: pasteConfig{
			ChunkLines:   pasteChunkLines,
			MaxHighlight: maxHighlightBytes,
			Encrypted:    true,
			Raw:          "/" + rec.Hash + rec.ext(),
			Limited:      st.Limited,
		},
	}
	if st.Limited {
		left := max(st.ViewsLeft, 1)
		if left == 1 {
			view.RevealNotice = "This paste is deleted as soon as it is revealed."
			view.RevealLabel = "Reveal (1 view left)"
			view.Config.AfterReveal = deletedNotice
		} else {
			view.RevealNotice = fmt.Sprintf("This paste can be opened %d more times. Revealing it uses one view.", left)
			view.RevealLabel = fmt.Sprintf("Reveal (%d views left)", left)
			view.Config.AfterReveal = viewsLeftNotice(left - 1)
		}
	}

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	// connect-src lets the script fetch the ciphertext from the raw URL.
	h.Set("Content-Security-Policy", pasteCSP(nonce)+"; connect-src 'self'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	if err := pasteTmpl.ExecuteTemplate(w, "head", view); err != nil {
		log.Printf("Error rendering encrypted paste %s: %v", rec.Hash, err)
		return
	}
	if err := pasteTmpl.ExecuteTemplate(w, "tail", view); err != nil {
		log.Printf("Error rendering encrypted paste %s: %v", rec.Hash, err)
	}
}
