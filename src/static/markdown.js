// A small Markdown renderer for pastes, which may be hostile. It builds DOM
// nodes and never parses HTML: raw HTML stays text, only http, https and
// mailto links become links, and images become links instead of loading.
//
// It must stay linear-time. Regular expressions are anchored (^ or sticky)
// and unambiguous or bounded, containers and emphasis nest to a fixed depth,
// and lookups that would rescan the text are bounded or precomputed.
globalThis.TeacupMarkdown = (() => {
    const MAX_DEPTH = 16; // nested lists and quotes
    const MAX_INLINE_DEPTH = 16; // nested emphasis and links
    const MAX_URL = 2048;
    const MAX_LABEL = 200;

    const el = (tag, ...children) => {
        const node = document.createElement(tag);
        node.append(...children);
        return node;
    };

    // safeURL returns dest normalized, or null unless it is an absolute URL
    // with an allowed scheme. URL ignores the control characters that hide
    // schemes like "java\nscript:", so the check sees what a browser would.
    const safeURL = (dest) => {
        try {
            const url = new URL(dest);
            return ['http:', 'https:', 'mailto:'].includes(url.protocol) ? url.href : null;
        } catch (err) {
            return null;
        }
    };
    const link = (href) => {
        const a = document.createElement('a');
        a.href = href;
        a.rel = 'noopener noreferrer nofollow';
        a.target = '_blank';
        return a;
    };

    // Blocks

    const FENCE = /^ {0,3}(`{3,}|~{3,})(.*)$/;
    const HEADING = /^ {0,3}(#{1,6})(?:[ \t]|$)/;
    const ITEM = /^( {0,3})([-+*]|\d{1,9}[.)])(?=[ \t]|$)/;
    const DEFINITION = /^ {0,3}\[([^\[\]^][^\[\]]{0,199})\]:[ \t]*(\S{1,2048})(?:[ \t]+["'(].*)?$/;
    const blank = (line) => !/\S/.test(line);
    const fenceAt = (line) => {
        const m = FENCE.exec(line);
        return m && !(m[1][0] === '`' && m[2].includes('`')) ? m : null;
    };
    const isRule = (line) => {
        if (!/^ {0,3}[-*_]/.test(line)) return false;
        const marks = line.replace(/[ \t]/g, '');
        return marks.length >= 3 && /^(?:-+|\*+|_+)$/.test(marks);
    };
    // Whether line ends a paragraph above it.
    const interrupts = (line) => {
        if (fenceAt(line) || HEADING.test(line) || /^ {0,3}>/.test(line) || isRule(line)) return true;
        const m = ITEM.exec(line);
        return Boolean(m) && line.length > m[0].length && (m[2].length === 1 || /^1[.)]$/.test(m[2]));
    };
    // Cells of a table row, split at unescaped pipes.
    const cells = (line) => {
        line = line.trim();
        const out = [];
        let cell = '';
        for (let i = line[0] === '|' ? 1 : 0; i < line.length; i++) {
            if (line[i] === '\\' && line[i + 1] === '|') cell += line[++i];
            else if (line[i] === '|') { out.push(cell.trim()); cell = ''; } else cell += line[i];
        }
        if (cell.trim()) out.push(cell.trim());
        return out;
    };
    // Column alignments if lines[i] starts a table, else null.
    const tableAt = (lines, i) => {
        if (i + 1 >= lines.length || !lines[i].includes('|') || !/^ {0,3}[|:-]/.test(lines[i + 1])) return null;
        const marks = cells(lines[i + 1]);
        if (!marks.length || !marks.every((c) => /^:?-+:?$/.test(c)) || cells(lines[i]).length !== marks.length) return null;
        return marks.map((c) => (c.endsWith(':') ? (c.startsWith(':') ? 'center' : 'right') : c.startsWith(':') ? 'left' : ''));
    };

    const render = (text) => {
        const definitions = new Map();
        const pending = []; // [element, inline text], done once definitions are known
        const later = (node, source) => { pending.push([node, source]); return node; };

        const blocks = (lines, parent, depth, tight) => {
            let i = 0;
            while (i < lines.length) {
                const line = lines[i];
                let m;
                if (blank(line)) { i++; continue; }
                if (line.startsWith('    ')) {
                    const code = [];
                    while (i < lines.length && (lines[i].startsWith('    ') || blank(lines[i]))) code.push(lines[i++].slice(4));
                    while (blank(code[code.length - 1])) code.pop();
                    parent.append(el('pre', el('code', code.join('\n'))));
                    continue;
                }
                if ((m = fenceAt(line))) {
                    const indent = line.length - line.trimStart().length;
                    const code = [];
                    for (i++; i < lines.length; i++) {
                        const close = FENCE.exec(lines[i]);
                        if (close && close[1][0] === m[1][0] && close[1].length >= m[1].length && blank(close[2])) { i++; break; }
                        const lead = lines[i].length - lines[i].trimStart().length;
                        code.push(lines[i].slice(Math.min(indent, lead)));
                    }
                    parent.append(el('pre', el('code', code.join('\n'))));
                    continue;
                }
                if ((m = HEADING.exec(line))) {
                    let title = line.slice(m[0].length).trim();
                    let end = title.length;
                    while (end > 0 && title[end - 1] === '#') end--;
                    if (end === 0 || title[end - 1] === ' ' || title[end - 1] === '\t') title = title.slice(0, end).trimEnd();
                    parent.append(later(el('h' + m[1].length), title));
                    i++;
                    continue;
                }
                if (isRule(line)) { parent.append(el('hr')); i++; continue; }
                if (depth < MAX_DEPTH && /^ {0,3}>/.test(line)) {
                    const inner = [];
                    for (; i < lines.length; i++) {
                        m = /^ {0,3}> ?/.exec(lines[i]);
                        if (m) inner.push(lines[i].slice(m[0].length));
                        else if (!blank(lines[i]) && !blank(inner[inner.length - 1]) && !interrupts(lines[i])) inner.push(lines[i]);
                        else break;
                    }
                    const quote = el('blockquote');
                    blocks(inner, quote, depth + 1, false);
                    parent.append(quote);
                    continue;
                }
                if (depth < MAX_DEPTH && ITEM.test(line)) { i = list(lines, i, parent, depth); continue; }
                if ((m = DEFINITION.exec(line))) {
                    const label = normalize(m[1]);
                    if (!definitions.has(label)) definitions.set(label, m[2].replace(/^<|>$/g, ''));
                    i++;
                    continue;
                }
                const aligns = tableAt(lines, i);
                if (aligns) { i = table(lines, i, parent, aligns); continue; }

                // A paragraph. "\n\n" marks a hard line break for inline().
                let source = '', tag = 'p';
                for (let first = true; i < lines.length; i++, first = false) {
                    const next = lines[i];
                    if (blank(next)) break;
                    if (!first) {
                        if (/^ {0,3}(?:=+|-+)[ \t]*$/.test(next)) {
                            tag = next.includes('=') ? 'h1' : 'h2';
                            i++;
                            break;
                        }
                        if (interrupts(next) || tableAt(lines, i)) break;
                    }
                    source += next.trim() + (next.endsWith('  ') ? '\n\n' : '\n');
                }
                source = source.trimEnd();
                if (tag === 'p' && tight) {
                    const span = later(el('span'), source);
                    parent.append(span);
                } else parent.append(later(el(tag), source));
            }
        };

        const list = (lines, i, parent, depth) => {
            const first = ITEM.exec(lines[i]);
            const kind = first[2].slice(-1); // "-", "+", "*", "." or ")"
            const ordered = kind === '.' || kind === ')';
            const items = [];
            let loose = false;
            while (i < lines.length) {
                const m = ITEM.exec(lines[i]);
                if (!m || m[2].slice(-1) !== kind || isRule(lines[i])) break;
                const rest = lines[i].slice(m[0].length).replace(/^\t/, '   ');
                const text = rest.trimStart();
                const gap = rest.length - text.length;
                const width = m[0].length + (text && gap <= 4 ? gap : 1);
                const inner = [text && gap > 4 ? rest.slice(1) : text];
                let sawBlank = false;
                for (i++; i < lines.length; i++) {
                    const line = lines[i];
                    if (blank(line)) { inner.push(''); sawBlank = true; continue; }
                    if (line.length - line.trimStart().length >= width) {
                        if (sawBlank) loose = true;
                        inner.push(line.slice(width));
                    } else if (!sawBlank && !ITEM.test(line) && !interrupts(line)) inner.push(line.trimStart());
                    else break;
                    sawBlank = false;
                }
                const next = i < lines.length && ITEM.exec(lines[i]);
                if (sawBlank && next && next[2].slice(-1) === kind) loose = true;
                items.push(inner);
            }
            const node = el(ordered ? 'ol' : 'ul');
            if (ordered && parseInt(first[2], 10) !== 1) node.start = parseInt(first[2], 10);
            for (const inner of items) {
                const li = el('li');
                const task = /^\[([ xX])\][ \t]/.exec(inner[0]);
                if (task) {
                    const box = el('input');
                    box.type = 'checkbox';
                    box.disabled = true;
                    box.checked = task[1] !== ' ';
                    box.setAttribute('aria-label', box.checked ? 'Done' : 'Not done');
                    li.className = 'task';
                    li.append(box);
                    inner[0] = inner[0].slice(4);
                }
                blocks(inner, li, depth + 1, !loose);
                node.append(li);
            }
            parent.append(node);
            return i;
        };

        const table = (lines, i, parent, aligns) => {
            const row = (tag, line) => {
                const tr = el('tr');
                // Short rows aren't padded cell by cell: with many columns
                // and rows that would grow quadratically.
                const values = cells(line).slice(0, aligns.length);
                values.forEach((value, c) => {
                    const cell = later(el(tag), value);
                    if (aligns[c]) cell.style.textAlign = aligns[c];
                    tr.append(cell);
                });
                if (values.length < aligns.length) {
                    const rest = el(tag);
                    rest.colSpan = aligns.length - values.length;
                    tr.append(rest);
                }
                return tr;
            };
            const body = el('tbody');
            const node = el('table', el('thead', row('th', lines[i])), body);
            for (i += 2; i < lines.length && !blank(lines[i]) && !interrupts(lines[i]); i++) body.append(row('td', lines[i]));
            const scroller = el('div', node);
            scroller.className = 'table';
            parent.append(scroller);
            return i;
        };

        const lines = text.replace(/\r\n?/g, '\n').split('\n')
            .map((line) => (/^ *\t/.test(line) ? line.replace(/^[ \t]+/, (space) => {
                let width = 0;
                for (const c of space) width += c === '\t' ? 4 - width % 4 : 1;
                return ' '.repeat(width);
            }) : line));
        const out = document.createDocumentFragment();
        blocks(lines, out, 0, false);
        for (const [node, source] of pending) inline(source, node, definitions);
        return out;
    };

    // Inlines, after CommonMark's delimiter stack algorithm

    const normalize = (label) => label.trim().replace(/\s+/g, ' ').toLowerCase();
    const PLAIN = /[^\\`*_~\[\]!<&\nh]+/y;
    const ESCAPABLE = /[!-/:-@[-`{-~]/;
    const ENTITY = /&(?:amp|lt|gt|quot|#39|nbsp);/y;
    const ENTITIES = { '&amp;': '&', '&lt;': '<', '&gt;': '>', '&quot;': '"', '&#39;': "'", '&nbsp;': '\u00a0' };
    const AUTOLINK = /<((?:https?:\/\/|mailto:)[^\s<>]{1,2048})>/iy;
    const BARE_URL = /https?:\/\/[^\s<>[\]`"]{1,2048}/y;
    const SPACE = /\s/;
    const PUNCTUATION = /[\p{P}\p{S}]/u;

    // target parses "(dest "title")" at i. Returns {dest, title, end} or null.
    const target = (s, i) => {
        const skip = () => { while (i < s.length && (s[i] === ' ' || s[i] === '\t' || s[i] === '\n')) i++; };
        i++;
        skip();
        let dest = '';
        if (s[i] === '<') {
            for (i++; s[i] !== '>'; i++) {
                if (i >= s.length || s[i] === '\n' || s[i] === '<' || dest.length > MAX_URL) return null;
                dest += s[i];
            }
            i++;
        } else {
            for (let depth = 0; i < s.length && !SPACE.test(s[i]); i++) {
                if (s[i] === '\\' && ESCAPABLE.test(s[i + 1] || '')) i++;
                else if (s[i] === '(' && ++depth > 8) return null;
                else if (s[i] === ')' && --depth < 0) break;
                if (dest.length > MAX_URL) return null;
                dest += s[i];
            }
        }
        skip();
        let title = '';
        if (s[i] === '"' || s[i] === "'") {
            const quote = s[i++];
            for (; s[i] !== quote; i++) {
                if (i >= s.length || title.length > 500) return null;
                if (s[i] === '\\' && s[i + 1] === quote) i++;
                title += s[i];
            }
            i++;
            skip();
        }
        return s[i] === ')' ? { dest, title, end: i + 1 } : null;
    };

    function inline(s, parent, definitions) {
        const depths = new Map(); // element -> nesting depth of its content
        let buffer = '';
        const flush = () => {
            if (buffer) parent.append(buffer);
            buffer = '';
        };
        // wrap moves the nodes between from and to (exclusive; null means the
        // end) into node. It declines when that would nest too deeply.
        const wrap = (node, from, to) => {
            let depth = 1;
            for (let n = from.nextSibling; n !== to; n = n.nextSibling) depth = Math.max(depth, (depths.get(n) || 0) + 1);
            if (depth > MAX_INLINE_DEPTH) return false;
            while (from.nextSibling !== to) node.append(from.nextSibling);
            from.after(node);
            depths.set(node, depth);
            return true;
        };

        // Code spans close at the next backtick run of the same length. Runs
        // are indexed up front so unclosed ones don't rescan the text.
        const runs = new Map();
        for (const m of s.matchAll(/`+/g)) {
            if (!runs.has(m[0].length)) runs.set(m[0].length, { at: [], next: 0 });
            runs.get(m[0].length).at.push(m.index);
        }
        const closingRun = (length, after) => {
            const run = runs.get(length);
            while (run.next < run.at.length && run.at[run.next] < after) run.next++;
            return run.next < run.at.length ? run.at[run.next] : -1;
        };

        // Emphasis delimiters, a doubly linked list
        let last = null;
        const drop = (d) => {
            if (d.prev) d.prev.next = d.next;
            if (d.next) d.next.prev = d.prev; else last = d.prev;
        };
        const emphasis = (bottom) => {
            const floors = new Map(); // where the search for each kind of closer failed
            let closer = last;
            if (closer === bottom) return;
            while (closer.prev !== bottom) closer = closer.prev;
            while (closer) {
                if (!closer.canClose) { closer = closer.next; continue; }
                const kind = closer.char + closer.canOpen + closer.original % 3;
                const floor = floors.get(kind) ?? -1;
                let opener = closer.prev;
                while (opener !== bottom && opener.position > floor) {
                    const odd = (closer.canOpen || opener.canClose) && closer.original % 3 !== 0 && (opener.original + closer.original) % 3 === 0;
                    if (opener.char === closer.char && opener.canOpen && !odd) break;
                    opener = opener.prev;
                }
                if (opener === bottom || opener.position <= floor) {
                    const next = closer.next;
                    floors.set(kind, closer.position - 1);
                    if (!closer.canOpen) drop(closer);
                    closer = next;
                    continue;
                }
                while (opener.next !== closer) drop(opener.next);
                const strong = opener.count >= 2 && closer.count >= 2;
                const used = strong ? 2 : 1;
                const tag = closer.char === '~' ? 'del' : strong ? 'strong' : 'em';
                if (!wrap(document.createElement(tag), opener.node, closer.node)) {
                    // Too deep, and so is everything around it: it all stays
                    // as text.
                    const next = closer.next;
                    while (closer.prev !== bottom) drop(closer.prev);
                    drop(closer);
                    closer = next;
                    continue;
                }
                for (const d of [opener, closer]) {
                    d.count -= used;
                    d.node.data = d.char.repeat(d.count);
                }
                if (!opener.count) drop(opener);
                if (!closer.count) {
                    const next = closer.next;
                    drop(closer);
                    closer = next;
                }
            }
            while (last !== bottom) drop(last);
        };

        let brackets = [];
        const closeBracket = (i) => {
            const open = brackets.pop();
            if (!open) return 0;
            let found = s[i + 1] === '(' ? target(s, i + 1) : null;
            if (!found) {
                // [text][label], [label][] or [label]
                const full = s[i + 1] === '[' ? s.indexOf(']', i + 2) : -1;
                const text = i - open.at <= MAX_LABEL ? s.slice(open.at, i) : '';
                let label = text, end = i + 1;
                if (full > 0 && full - i <= MAX_LABEL) {
                    label = s.slice(i + 2, full) || text;
                    end = full + 1;
                }
                const dest = definitions.size ? definitions.get(normalize(label)) : undefined;
                if (dest === undefined) return 0;
                found = { dest, title: '', end };
            }
            flush();
            emphasis(open.delimiter);
            const href = safeURL(found.dest);
            const node = href ? link(href) : document.createElement('span');
            node.title = found.title || (href ? '' : found.dest);
            if (!node.title) node.removeAttribute('title');
            if (!wrap(node, open.node, null)) {
                brackets = []; // the ones around it are too deep too
                return 0;
            }
            open.node.remove();
            // Links don't nest: an image or bare URL in a link is its text.
            for (const nested of node.querySelectorAll('a')) {
                while (nested.firstChild) nested.before(nested.firstChild);
                nested.remove();
            }
            if (open.image) {
                node.classList.add('image');
                if (!node.textContent) node.textContent = 'image';
            } else brackets = [];
            return found.end;
        };

        let i = 0;
        while (i < s.length) {
            PLAIN.lastIndex = i;
            const plain = PLAIN.exec(s);
            if (plain) {
                buffer += plain[0];
                i = PLAIN.lastIndex;
                continue;
            }
            const c = s[i];
            let m;
            if (c === '\\') {
                if (s[i + 1] === '\n') {
                    flush();
                    parent.append(el('br'));
                    i += 2;
                } else if (ESCAPABLE.test(s[i + 1] || '')) {
                    buffer += s[i + 1];
                    i += 2;
                } else {
                    buffer += c;
                    i++;
                }
            } else if (c === '\n') {
                if (s[i + 1] === '\n') {
                    flush();
                    parent.append(el('br'));
                    i += 2;
                } else {
                    buffer += c;
                    i++;
                }
            } else if (c === '`') {
                let end = i;
                while (s[end] === '`') end++;
                const close = closingRun(end - i, end);
                if (close < 0) {
                    buffer += s.slice(i, end);
                    i = end;
                } else {
                    let code = s.slice(end, close).replace(/\n+/g, ' ');
                    if (code.length > 2 && code[0] === ' ' && code.endsWith(' ') && !blank(code)) code = code.slice(1, -1);
                    flush();
                    parent.append(el('code', code));
                    i = close + (end - i);
                }
            } else if (c === '*' || c === '_' || c === '~') {
                let end = i;
                while (s[end] === c) end++;
                const count = end - i;
                if (c === '~' && count !== 2) {
                    buffer += s.slice(i, end);
                    i = end;
                    continue;
                }
                const before = s[i - 1] || ' ', after = s[end] || ' ';
                const spaceBefore = SPACE.test(before), spaceAfter = SPACE.test(after);
                const markBefore = PUNCTUATION.test(before), markAfter = PUNCTUATION.test(after);
                const left = !spaceAfter && (!markAfter || spaceBefore || markBefore);
                const right = !spaceBefore && (!markBefore || spaceAfter || markAfter);
                flush();
                const node = document.createTextNode(s.slice(i, end));
                parent.append(node);
                const d = {
                    char: c, count, original: count, node, position: i, prev: last, next: null,
                    canOpen: left && (c !== '_' || !right || markBefore),
                    canClose: right && (c !== '_' || !left || markAfter),
                };
                if (d.canOpen || d.canClose) {
                    if (last) last.next = d;
                    last = d;
                }
                i = end;
            } else if (c === '[' || (c === '!' && s[i + 1] === '[')) {
                const image = c === '!';
                flush();
                const node = document.createTextNode(image ? '![' : '[');
                parent.append(node);
                i += image ? 2 : 1;
                brackets.push({ node, image, at: i, delimiter: last });
            } else if (c === ']') {
                const end = closeBracket(i);
                if (!end) buffer += c;
                i = end || i + 1;
            } else if (c === '<' && ((AUTOLINK.lastIndex = i), (m = AUTOLINK.exec(s))) && safeURL(m[1])) {
                flush();
                const a = link(safeURL(m[1]));
                a.textContent = m[1].replace(/^mailto:/i, '');
                parent.append(a);
                i = AUTOLINK.lastIndex;
            } else if (c === '&' && ((ENTITY.lastIndex = i), (m = ENTITY.exec(s)))) {
                buffer += ENTITIES[m[0]];
                i = ENTITY.lastIndex;
            } else if (c === 'h' && !/\w/.test(s[i - 1] || ' ') && ((BARE_URL.lastIndex = i), (m = BARE_URL.exec(s)))) {
                // Punctuation after a URL, or a bracket around it, isn't part of it.
                let end = m[0].length;
                let open = 0;
                for (const ch of m[0]) open += ch === '(' ? 1 : ch === ')' ? -1 : 0;
                for (; end > 0; end--) {
                    if (m[0][end - 1] === ')' && open < 0) open++;
                    else if (!/[.,:;!?'*_~]/.test(m[0][end - 1])) break;
                }
                const text = m[0].slice(0, end);
                const href = safeURL(text);
                if (href) {
                    flush();
                    const a = link(href);
                    a.textContent = text;
                    parent.append(a);
                } else buffer += text;
                i += Math.max(end, 1);
            } else {
                buffer += c;
                i++;
            }
        }
        flush();
        emphasis(null);
    }

    return { render };
})();
