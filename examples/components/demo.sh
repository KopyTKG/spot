#!/bin/bash
# The pretend settings behind the component demos. Nothing real is changed: each
# setting is a small file under $XDG_RUNTIME_DIR/spot-demo.
#
#   demo.sh get <name> [default]    print it
#   demo.sh set <name> <value>      change it
#   demo.sh add <name> <step> [default]   move a number, kept between 0 and 100
#   demo.sh spaces                  five pretend workspaces as tiles, the active one on
#   demo.sh windows                 four pretend windows and the space of each
#   demo.sh move <window> <space>   put one on another space
#   demo.sh cpu | memory | network  real readings, for the graphs: % in use, % in use, KB/s coming in
#   demo.sh busy                    your busiest programs: pid, name, processor, memory
#   demo.sh broken                  always fails, to show an unknown state

[[ -n ${XDG_RUNTIME_DIR:-} ]] || { echo "demo.sh: XDG_RUNTIME_DIR is not set" >&2; exit 1; }
dir=$XDG_RUNTIME_DIR/spot-demo
mkdir -p -m 700 "$dir" || exit 1
name=${2:-}; name=${name,,}
[[ $name =~ ^[a-z0-9-]*$ ]] || { echo "demo.sh: bad name" >&2; exit 2; }
get() { if [[ -f $dir/$name ]]; then cat "$dir/$name"; else echo "$1"; fi; }
windows() {
  local w i=1
  for w in Terminal Browser Notes Music; do name=at-${w,,}; printf '%s\t%s\n' "$w" "$(get $i)"; i=$(( i % 3 + 1 )); done
}

case ${1:-} in
  get)    get "${3:-off}" ;;
  set)    printf '%s\n' "${3:-}" > "$dir/$name" ;;
  add)    now=$(get "${4:-50}"); now=$(( now + ${3:-10} )); (( now > 100 )) && now=0; (( now < 0 )) && now=100
          echo "$now" > "$dir/$name" ;;
  spaces) name=space; now=$(get 1); all=$(windows)
          for i in 1 2 3 4 5; do
            [[ $i == "$now" ]] && s=on || s=off
            printf 'Space %s\t%s\t%s\t' "$i" "$i" "$s"
            while IFS=$'\t' read -r w at; do [[ $at == "$i" ]] && printf '\t%s' "$w"; done <<< "$all"
            echo
          done ;;
  windows) windows ;;
  move)   name=at-$name; printf '%s\n' "${3:-1}" > "$dir/$name" ;;
  cpu)    { grep '^cpu ' /proc/stat; sleep 0.3; grep '^cpu ' /proc/stat; } |
          awk '{ idle = $5 + $6; all = 0; for (i = 2; i <= 9; i++) all += $i; if (NR == 2) { d = all - a; printf "%.0f\n", (d > 0 ? 100 * (1 - (idle - b) / d) : 0) }; a = all; b = idle }' ;;
  memory) awk '$1 == "MemTotal:" { t = $2 } $1 == "MemAvailable:" { a = $2 } END { if (!t) exit 1; printf "%.0f\n", 100 * (t - a) / t }' /proc/meminfo ;;
  network) got() { awk -F: 'NR > 2 && $1 !~ /^ *lo$/ { split($2, f, " "); n += f[1] } END { printf "%.0f\n", n }' /proc/net/dev; }
          a=$(got); sleep 0.5; b=$(got); echo $(( (b - a) / 512 )) ;;
  busy)   ps -eo pid=,comm=,pcpu=,pmem= --sort=-pcpu | head -n 40 | awk '{ name = $2; for (i = 3; i <= NF - 2; i++) name = name " " $i; printf "%s\t%s\t%s\t%s\n", $1, name, $(NF-1), $NF }' ;;
  broken) echo "demo.sh: this one cannot be read, on purpose" >&2; exit 1 ;;
  *)      echo "usage: demo.sh get|set|add|spaces|windows|move|cpu|memory|network|busy|broken" >&2; exit 2 ;;
esac
