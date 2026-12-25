// The expiry and view-limit pickers: a row of radio chips with a custom entry.
import { config, escapeHtml, formatDuration } from './util.js';

const PRESETS = [600, 3600, 86400, 604800];
const UNITS = { minutes: 60, hours: 3600, days: 86400 };

// 600 -> "10m", 604800 -> "1w"
function shortLabel(seconds) {
    return seconds % 604800 === 0 ? `${seconds / 604800}w` : formatDuration(seconds);
}
function longLabel(seconds) {
    const [n, unit] = seconds % 604800 === 0 ? [seconds / 604800, 'week']
        : seconds % 86400 === 0 ? [seconds / 86400, 'day']
        : seconds % 3600 === 0 ? [seconds / 3600, 'hour']
        : [Math.round(seconds / 60), 'minute'];
    return `${n} ${unit}${n === 1 ? '' : 's'}`;
}

// root becomes a labelled radio group. A value is { choice, n, unit }.
function chipPicker(root, { label, fields, onChange }) {
    const id = root.id;
    root.innerHTML = `
        <div class="flex flex-wrap items-center gap-2">
            <span id="${id}Label" class="w-14 text-sm text-muted-foreground">${label}</span>
            <div role="radiogroup" aria-labelledby="${id}Label" class="flex flex-wrap gap-1.5" data-chips></div>
            <div class="hidden items-center gap-1.5" data-custom>${fields}</div>
        </div>
        <p role="alert" class="mt-1.5 hidden text-sm text-red-700 dark:text-red-300" data-error></p>
    `;
    const chips = root.querySelector('[data-chips]');
    const custom = root.querySelector('[data-custom]');
    const error = root.querySelector('[data-error]');
    const number = custom.querySelector('input');
    const unit = custom.querySelector('select');
    const picker = {
        get value() {
            const choice = chips.querySelector(':checked')?.value;
            return { choice, n: number.value, ...(unit && { unit: unit.value }) };
        },
        // choices: [value, label, spoken label]
        show(choices, value) {
            chips.innerHTML = [...choices, ['custom', 'Custom…', 'Custom']].map(([v, text, spoken]) => `
                <label class="chip"><input type="radio" name="${id}" value="${v}" aria-label="${escapeHtml(spoken)}"${v === value.choice ? ' checked' : ''}><span aria-hidden="true">${escapeHtml(text)}</span></label>
            `).join('');
            if (value.n) number.value = value.n;
            if (unit && value.unit in UNITS) unit.value = value.unit;
            sync();
        },
        fail(message) {
            error.textContent = message;
            error.classList.toggle('hidden', !message);
            number.setAttribute('aria-invalid', String(Boolean(message)));
            if (message) number.focus();
        },
        number,
    };
    function sync() {
        const on = picker.value.choice === 'custom';
        custom.classList.toggle('hidden', !on);
        custom.classList.toggle('flex', on);
        picker.fail('');
        return on;
    }
    // "input" would also fire while arrowing through chips; both are cheap
    root.addEventListener('change', e => {
        if (sync() && e.target.type === 'radio' && e.target.value === 'custom' && !picker.byKeyboard) number.select();
        onChange?.();
    });
    root.addEventListener('keydown', () => { picker.byKeyboard = true; });
    root.addEventListener('pointerdown', () => { picker.byKeyboard = false; });
    return picker;
}

export function expiryPicker(root, { label = 'Expires', onChange } = {}) {
    const picker = chipPicker(root, {
        label,
        onChange,
        fields: `
            <input type="number" min="1" step="1" value="12" inputmode="numeric" aria-label="Custom expiry" class="field w-20">
            <select aria-label="Time unit" class="field"><option value="minutes">minutes</option><option value="hours" selected>hours</option><option value="days">days</option></select>
        `,
    });
    let limited = true;
    return {
        get value() { return picker.value; },
        // Links ignore the server's limits and by default never expire
        show(saved, { links = false } = {}) {
            limited = !links;
            const max = limited && config.maxTtl ? config.maxTtl : Infinity;
            const seconds = [...new Set(links ? PRESETS : [...PRESETS, config.defaultTtl])].filter(s => s <= max).sort((a, b) => a - b);
            const choices = seconds.map(s => [String(s), shortLabel(s), longLabel(s)]);
            if (links || config.permanentAllowed) choices.push(['forever', 'Forever', 'Forever']);
            const known = saved?.choice === 'custom' || choices.some(([value]) => value === saved?.choice);
            picker.show(choices, known ? saved : { ...saved, choice: links ? 'forever' : String(config.defaultTtl) });
        },
        // { forever } or { seconds }; null after pointing out an invalid custom time
        read() {
            const { choice, n, unit } = picker.value;
            if (choice === 'forever') return { forever: true };
            if (choice !== 'custom') return { seconds: Number(choice) };
            const count = Number(n);
            const seconds = count * UNITS[unit];
            if (!Number.isInteger(count) || count < 1) {
                picker.fail('Enter a whole number of at least 1.');
                return null;
            }
            if (limited && config.maxTtl && seconds > config.maxTtl) {
                picker.fail(`This server keeps files for at most ${longLabel(config.maxTtl)}.`);
                return null;
            }
            return { seconds };
        },
    };
}

export function viewsPicker(root, { onChange } = {}) {
    const picker = chipPicker(root, {
        label: 'Views',
        onChange,
        fields: '<input type="number" min="1" step="1" value="3" inputmode="numeric" aria-label="Custom number of views" class="field w-20">',
    });
    const choices = [['0', 'Unlimited', 'Unlimited'], ['1', '1 (burn)', '1, burn after reading'], ['5', '5', '5']];
    return {
        get value() { return picker.value; },
        show(saved) {
            picker.number.max = config.maxViews;
            const known = saved?.choice === 'custom' || choices.some(([value]) => value === saved?.choice);
            picker.show(choices, known ? saved : { ...saved, choice: '0' });
        },
        // Number of views, 0 for unlimited; null after pointing out an invalid one
        read() {
            const { choice, n } = picker.value;
            if (choice !== 'custom') return Number(choice);
            const views = Number(n);
            if (Number.isInteger(views) && views >= 1 && views <= config.maxViews) return views;
            picker.fail(`Enter a whole number from 1 to ${config.maxViews}.`);
            return null;
        },
    };
}
