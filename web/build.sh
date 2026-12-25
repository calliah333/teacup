#!/bin/sh
# Regenerates src/static/app.css. Run after changing Tailwind classes in
# src/index.html or src/static/*.js; the output is committed so building
# teacup needs only Go. Pass --watch to rebuild on change.
set -e
cd "$(dirname "$0")"
exec npx --yes tailwindcss@3.4.19 -c tailwind.config.js -i app.css -o ../src/static/app.css --minify "$@"
