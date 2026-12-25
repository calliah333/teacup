// Apply the saved theme before first paint to avoid a light flash
(() => {
    let theme = null;
    try { theme = localStorage.getItem('teacup-theme'); } catch (err) {}
    const dark = theme === 'dark' || (theme === 'system' && matchMedia('(prefers-color-scheme: dark)').matches);
    document.documentElement.classList.toggle('dark', dark);
})();
