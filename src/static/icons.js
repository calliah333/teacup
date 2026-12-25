// Stroke icons on a 24px grid
const icon = (path, size = 'h-4 w-4') => `<svg class="${size} shrink-0" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" viewBox="0 0 24 24" aria-hidden="true">${path}</svg>`;

const SHEET = '<path d="M14 3H6a1 1 0 0 0-1 1v16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8z"/><path d="M14 3v5h5"/>';

export const ICONS = {
    copy: icon('<rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1"/>'),
    check: icon('<path d="M5 13l4 4L19 7"/>', 'h-4 w-4 text-green-700 dark:text-green-400'),
    trash: icon('<path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3"/>'),
    more: icon('<path d="M5 12h.01M12 12h.01M19 12h.01" stroke-width="3"/>'),
    close: icon('<path d="M6 6l12 12M18 6L6 18"/>'),
    eye: icon('<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>'),
    clock: icon('<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>'),
    qr: icon('<path d="M4 4h6v6H4zM14 4h6v6h-6zM4 14h6v6H4zM14 14h2v2h-2zM18 18h2v2h-2zM18 14h2M14 20h2"/>'),
    open: icon('<path d="M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5"/>'),
    download: icon('<path d="M12 4v11M7 11l5 5 5-5M5 20h14"/>'),
    lock: icon('<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>', 'h-3 w-3'),
    spinner: icon('<path d="M12 3a9 9 0 1 0 9 9"/>', 'h-4 w-4 animate-spin'),
    // The public pages' theme icons (pageHeader in pages.go)
    themeLight: icon('<circle cx="12" cy="12" r="4"/><path d="M12 3v1m0 16v1m9-9h-1M4 12H3m15.4 6.4-.7-.7M6.3 6.3l-.7-.7m12.8 0-.7.7M6.3 17.7l-.7.7"/>', 'h-[1.125rem] w-[1.125rem]'),
    themeDark: icon('<path d="M20.4 15.4A9 9 0 0 1 8.6 3.6 9 9 0 1 0 20.4 15.4z"/>', 'h-[1.125rem] w-[1.125rem]'),
    themeSystem: icon('<path d="M9.8 17 9 20l-1 1h8l-1-1-.8-3M3 13h18M5 17h14a2 2 0 0 0 2-2V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2z"/>', 'h-[1.125rem] w-[1.125rem]'),
};

const TYPE_ICONS = {
    image: icon('<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="9" cy="10" r="1.5"/><path d="M4 18l5-4 3 2 4-4 5 5"/>', 'h-5 w-5'),
    video: icon('<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M10 9l5 3-5 3z"/>', 'h-5 w-5'),
    audio: icon('<path d="M9 18V6l10-2v12"/><circle cx="6.5" cy="18" r="2.5"/><circle cx="16.5" cy="16" r="2.5"/>', 'h-5 w-5'),
    archive: icon('<rect x="3" y="4" width="18" height="5" rx="1"/><path d="M5 9v11h14V9M10 13h4"/>', 'h-5 w-5'),
    document: icon(`${SHEET}<path d="M9 13h6M9 17h4"/>`, 'h-5 w-5'),
    code: icon('<path d="M8 7l-5 5 5 5M16 7l5 5-5 5"/>', 'h-5 w-5'),
    file: icon(SHEET, 'h-5 w-5'),
    locked: icon('<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>', 'h-5 w-5'),
    paste: icon('<path d="M4 6h16M4 11h16M4 16h10"/>', 'h-5 w-5'),
    link: icon('<path d="M10 14a4 4 0 0 0 6 0l3-3a4 4 0 0 0-6-6l-1 1M14 10a4 4 0 0 0-6 0l-3 3a4 4 0 0 0 6 6l1-1"/>', 'h-5 w-5'),
    bundle: icon('<path d="M12 3l9 5-9 5-9-5zM3 12l9 5 9-5M3 16l9 5 9-5"/>', 'h-5 w-5'),
};

const EXTENSIONS = {
    image: 'png jpg jpeg gif webp avif svg bmp ico heic tif tiff',
    video: 'mp4 webm mkv mov avi m4v',
    audio: 'mp3 wav flac m4a aac ogg opus',
    archive: 'zip tar gz tgz bz2 xz zst 7z rar jar dmg iso',
    document: 'pdf doc docx odt rtf txt md csv xls xlsx ods ppt pptx odp log',
    code: 'js mjs ts tsx jsx go py rb rs c h cc cpp hpp cs java kt swift php lua pl r sh bash zsh sql html htm css scss json yaml yml toml xml ini diff patch graphql',
};
const TYPE_OF = new Map(Object.entries(EXTENSIONS).flatMap(([type, exts]) => exts.split(' ').map(ext => [ext, type])));

// image, video, audio, archive, document, code or file, from an extension like ".png"
export function fileType(extension) {
    return TYPE_OF.get((extension || '').replace(/^\./, '').toLowerCase()) || 'file';
}

export function typeIcon(type) {
    return TYPE_ICONS[type] || TYPE_ICONS.file;
}
