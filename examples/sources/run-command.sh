#!/bin/bash
# run-command.sh <command line> — what a run source does with a row: start it like an app,
# and when it fails straight away, run it again in a terminal.
#
#   [[sources]]
#   name     = "run"
#   prefix   = ">"
#   exec     = "/usr/lib/spot/sources/run.sh {query}"
#   activate = "/usr/lib/spot/sources/run-command.sh {value}"
#
# The command starts without a terminal (through uwsm-app when it is installed, so it gets
# a scope of its own like any app). A command that fails within 2 s is almost always a
# terminal program (htop, nvim) or a typo: it runs again in a terminal (xdg-terminal-exec,
# else $TERMINAL -e) that stays open until Enter, so you see the program or the error. A
# command that fails later is said in a notification (notify-send, when installed).
cmd=$*
[[ -n $cmd ]] || exit 0

if command -v uwsm-app >/dev/null 2>&1; then app=(uwsm-app --); else app=(); fi
if command -v xdg-terminal-exec >/dev/null 2>&1; then term=(xdg-terminal-exec)
elif [[ -n $TERMINAL ]]; then read -ra term <<<"$TERMINAL"; term+=(-e)   # it may carry arguments
else term=(); fi

t0=$SECONDS
err=$("${app[@]}" sh -c "$cmd" 2>&1 >/dev/null)
rc=$?
(( rc == 0 )) && exit 0

if (( SECONDS - t0 <= 2 )) && (( ${#term[@]} )) && command -v "${term[0]}" >/dev/null 2>&1; then
  exec "${app[@]}" "${term[@]}" sh -c "$cmd"'
rc=$?
[ $rc -eq 0 ] || { echo; echo "[exit $rc] press Enter to close"; read -r _; }'
fi
command -v notify-send >/dev/null 2>&1 &&
  notify-send -u normal -a spot "Command failed (exit $rc)" "$cmd${err:+
$err}" 2>/dev/null
exit "$rc"
