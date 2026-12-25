// Shared by the public pages (viewer, landing, confirmations): the theme
// button, live expiry and views left, and copying.
globalThis.Teacup = (() => {
    const root = document.documentElement;

    // Theme: "light", "dark" or "system" in localStorage; absent means light.
    // theme.js applied it before first paint.
    const THEME_KEY = 'teacup-theme';
    const THEMES = ['light', 'dark', 'system'];
    const button = document.getElementById('theme');
    const systemDark = matchMedia('(prefers-color-scheme: dark)');
    const storedTheme = () => {
        let theme = null;
        try { theme = localStorage.getItem(THEME_KEY); } catch (err) {}
        return THEMES.includes(theme) ? theme : 'light';
    };
    let theme = storedTheme();
    const applyTheme = () => {
        root.classList.toggle('dark', theme === 'dark' || (theme === 'system' && systemDark.matches));
        if (!button) return;
        for (const icon of button.querySelectorAll('svg')) icon.toggleAttribute('hidden', icon.dataset.theme !== theme);
        button.title = `Theme: ${theme} (click to change)`;
        button.setAttribute('aria-label', button.title);
        button.hidden = false;
    };
    applyTheme();
    button?.addEventListener('click', () => {
        theme = THEMES[(THEMES.indexOf(theme) + 1) % THEMES.length];
        try { localStorage.setItem(THEME_KEY, theme); } catch (err) {}
        applyTheme();
    });
    systemDark.addEventListener('change', applyTheme);
    addEventListener('storage', (e) => {
        if (e.key !== THEME_KEY && e.key !== null) return;
        theme = storedTheme();
        applyTheme();
    });

    // Clipboard access needs https; the textarea works without.
    const copy = async (text) => {
        try {
            await navigator.clipboard.writeText(text);
            return true;
        } catch (err) {
            const focused = document.activeElement;
            const area = document.createElement('textarea');
            area.value = text;
            area.setAttribute('readonly', '');
            area.style.cssText = 'position:fixed;top:0;opacity:0';
            document.body.append(area);
            area.select();
            let ok = false;
            try { ok = document.execCommand('copy'); } catch (err) {}
            area.remove();
            focused?.focus({ preventScroll: true });
            return ok;
        }
    };
    const copyFrom = async (btn, text) => {
        btn.dataset.label ??= btn.textContent;
        btn.textContent = await copy(text) ? 'Copied' : 'Copy failed';
        clearTimeout(btn.copyTimer);
        btn.copyTimer = setTimeout(() => { btn.textContent = btn.dataset.label; }, 1500);
    };

    // Live status. Times come as seconds left, so a wrong clock on this
    // device doesn't matter.
    const status = document.getElementById('status-line');
    const expires = document.getElementById('expires');
    const views = document.getElementById('views');
    let deadline = null; // null means never
    let watching = Boolean(status?.dataset.status);
    let tick;

    const expiresIn = (secs) => {
        if (secs <= 0) return 'expired';
        if (secs <= 60) return `expires in ${Math.ceil(secs)}s`;
        const mins = Math.ceil(secs / 60);
        const pair = (a, unitA, b, unitB) => `expires in ${a}${unitA}${b ? ` ${b}${unitB}` : ''}`;
        if (mins < 60) return pair(mins, 'm');
        if (mins < 1440) return pair(Math.floor(mins / 60), 'h', mins % 60, 'm');
        return pair(Math.floor(mins / 1440), 'd', Math.floor(mins / 60) % 24, 'h');
    };
    const showExpiry = () => {
        clearTimeout(tick);
        if (!expires?.isConnected) return;
        if (deadline === null) {
            expires.textContent = 'never expires';
            return;
        }
        const left = (deadline - Date.now()) / 1000;
        expires.textContent = expiresIn(left);
        if (left > 0) tick = setTimeout(showExpiry, left <= 61 ? 1000 : 10000);
        else refresh();
    };
    const setExpiry = (at, secs) => {
        deadline = at ? Date.now() + secs * 1000 : null;
        if (at) {
            expires.dateTime = at;
            expires.title = new Date(at).toLocaleString(undefined, { dateStyle: 'full', timeStyle: 'short' });
        } else {
            expires.removeAttribute('datetime');
            expires.removeAttribute('title');
        }
        showExpiry();
    };
    // end stops the updates and leaves text in their place.
    const end = (text) => {
        watching = false;
        clearTimeout(tick);
        if (status) status.textContent = text;
    };
    const setViews = (left) => {
        if (left <= 0) end('deleted from the server');
        else if (views) views.textContent = left === 1 ? '1 view left' : `${left} views left`;
    };
    async function refresh() {
        if (!watching || document.hidden) return;
        try {
            const res = await fetch(status.dataset.status, { cache: 'no-store' });
            if (!watching) return;
            if (res.status === 404) {
                end('no longer available');
                document.dispatchEvent(new CustomEvent('teacup:gone'));
                return;
            }
            if (!res.ok) return;
            const now = await res.json();
            if (!watching) return;
            setExpiry(now.expires_at, now.expires_in);
            if (now.views_left !== null) setViews(now.views_left);
        } catch (err) {
            // Offline: the next round tries again.
        }
    }
    if (expires) setExpiry(expires.getAttribute('datetime'), Number(expires.dataset.left));
    if (watching) {
        setInterval(refresh, 30000);
        document.addEventListener('visibilitychange', refresh);
    }

    // Confirming a view-limited paste keeps the lines its link points at.
    for (const form of document.forms) {
        if (location.hash && new URL(form.action).pathname === location.pathname) form.action += location.hash;
    }

    return { copyFrom, setViews, refresh };
})();
