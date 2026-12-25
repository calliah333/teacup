// Colors are CSS variables (see app.css) so dark mode only swaps values
const tokenColor = name => `hsl(var(--${name}) / <alpha-value>)`;
module.exports = {
    content: [`${__dirname}/../src/index.html`, `${__dirname}/../src/static/*.js`, `!${__dirname}/../src/static/qrcode.min.js`],
    darkMode: 'class',
    theme: {
        extend: {
            colors: {
                border: tokenColor('border'),
                input: tokenColor('input'),
                ring: tokenColor('ring'),
                background: tokenColor('background'),
                foreground: tokenColor('foreground'),
                page: tokenColor('page'),
                primary: {
                    DEFAULT: tokenColor('primary'),
                    foreground: tokenColor('primary-foreground'),
                },
                secondary: {
                    DEFAULT: tokenColor('secondary'),
                    foreground: tokenColor('secondary-foreground'),
                },
                destructive: {
                    DEFAULT: tokenColor('destructive'),
                    foreground: tokenColor('destructive-foreground'),
                },
                muted: {
                    DEFAULT: tokenColor('muted'),
                    foreground: tokenColor('muted-foreground'),
                },
                accent: {
                    DEFAULT: tokenColor('accent'),
                    foreground: tokenColor('accent-foreground'),
                },
                popover: {
                    DEFAULT: tokenColor('popover'),
                    foreground: tokenColor('popover-foreground'),
                },
                card: {
                    DEFAULT: tokenColor('card'),
                    foreground: tokenColor('card-foreground'),
                },
            },
            ringOffsetColor: {
                DEFAULT: 'hsl(var(--background))',
            },
            borderRadius: {
                lg: "0.5rem",
                md: "calc(0.5rem - 2px)",
                sm: "calc(0.5rem - 4px)",
            },
        },
    },
};
