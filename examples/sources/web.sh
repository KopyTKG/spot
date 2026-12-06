#!/bin/sh
# web.sh <query> — a launcher source: one row per search engine for what you typed.
#
#   [[sources]]
#   name     = "web"
#   prefix   = "@"
#   exec     = "/usr/lib/spot/sources/web.sh {query}"
#   activate = "xdg-open {value}"
#
# Row: label = the engine, value = the search URL, comment = what is searched. Needs jq.
# The engines are lines of "Name | URL" (%s is the URL-encoded query; # starts a comment)
# in $SPOT_WEBSEARCH, else $XDG_CONFIG_HOME/spot/websearch.conf (~/.config), else the
# list below when neither is a file with something in it.
q=$*
[ -n "$q" ] || exit 0
command -v jq >/dev/null 2>&1 || { echo "jq is not installed"; exit 0; }
enc=$(jq -rn --arg q "$q" '$q|@uri')
conf=${SPOT_WEBSEARCH:-${XDG_CONFIG_HOME:-$HOME/.config}/spot/websearch.conf}
engines() {
  # The file, and a newline: a last line without one is still read.
  if [ -f "$conf" ] && [ -r "$conf" ] && [ -s "$conf" ]; then cat -- "$conf"; echo; else cat <<'ENGINES'
DuckDuckGo | https://duckduckgo.com/?q=%s
Google     | https://www.google.com/search?q=%s
Arch Wiki  | https://wiki.archlinux.org/index.php?search=%s
Wikipedia  | https://en.wikipedia.org/w/index.php?search=%s
GitHub     | https://github.com/search?q=%s
YouTube    | https://www.youtube.com/results?search_query=%s
ENGINES
  fi
}
engines | while IFS='|' read -r name url; do
  name=$(printf '%s' "$name" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')
  url=$(printf '%s' "$url" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')
  case $name in ''|'#'*) continue ;; esac
  [ -n "$url" ] || continue
  printf '%s\t%s\t%s\n' "$name" "$(printf '%s' "$url" | sed "s|%s|$enc|g")" "search for: $q"   # @uri left no | & or \ in $enc
done
