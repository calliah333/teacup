#!/bin/sh
# Regenerates src/static/app.css. Run after changing Tailwind classes in
# src/index.html or src/static/*.js; the output is committed so building
# teacup needs only Go. Pass --watch to rebuild on change.
#
# Tailwind is pinned in package-lock.json and installed into web/node_modules
# on first run, so later runs skip npx's package resolution.
set -e
cd "$(dirname "$0")"
[ -x node_modules/.bin/tailwindcss ] || npm ci --prefer-offline --no-audit --no-fund --loglevel=error
# Tailwind bundles its own caniuse-lite, so the "outdated" warning can't be
# fixed by updating it here, and the bundled data is what the output relies on.
export BROWSERSLIST_IGNORE_OLD_DATA=1
exec node_modules/.bin/tailwindcss -c tailwind.config.js -i app.css -o ../src/static/app.css --minify "$@"
