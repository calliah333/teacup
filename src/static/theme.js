// Theme: "light", "dark" or "system" in localStorage; absent means light.
// Runs in <head>, so the saved theme applies before first paint. Each page's
// own script passes the theme button to themeButton once it exists.
(() => {
    const KEY = 'teacup-theme';
    const ICONS = {
        light: '<circle cx="12" cy="12" r="4"/><path d="M12 3v1m0 16v1m9-9h-1M4 12H3m15.4 6.4-.7-.7M6.3 6.3l-.7-.7m12.8 0-.7.7M6.3 17.7l-.7.7"/>',
        dark: '<path d="M20.4 15.4A9 9 0 0 1 8.6 3.6 9 9 0 1 0 20.4 15.4z"/>',
        system: '<path d="M9.8 17 9 20l-1 1h8l-1-1-.8-3M3 13h18M5 17h14a2 2 0 0 0 2-2V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2z"/>',
    };
    const THEMES = Object.keys(ICONS);
    const systemDark = matchMedia('(prefers-color-scheme: dark)');
    const stored = () => {
        let theme = null;
        try { theme = localStorage.getItem(KEY); } catch (err) {}
        return THEMES.includes(theme) ? theme : 'light';
    };
    // Held in memory too so the button still works when storage is blocked
    let theme = stored();
    let button = null;
    const apply = () => {
        document.documentElement.classList.toggle('dark', theme === 'dark' || (theme === 'system' && systemDark.matches));
        if (!button) return;
        button.innerHTML = `<svg width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" viewBox="0 0 24 24" aria-hidden="true">${ICONS[theme]}</svg>`;
        button.title = `Theme: ${theme} (click to change)`;
        button.setAttribute('aria-label', button.title);
        button.hidden = false;
    };
    apply();
    systemDark.addEventListener('change', apply);
    // Keep other open tabs in sync
    addEventListener('storage', (e) => {
        if (e.key !== KEY && e.key !== null) return;
        theme = stored();
        apply();
    });
    globalThis.themeButton = (el) => {
        button = el;
        button.addEventListener('click', () => {
            theme = THEMES[(THEMES.indexOf(theme) + 1) % THEMES.length];
            try { localStorage.setItem(KEY, theme); } catch (err) {}
            apply();
        });
        apply();
    };
})();
