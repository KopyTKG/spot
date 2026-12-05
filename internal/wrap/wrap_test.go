package wrap

import "testing"

// program is the line from the program on, "" where it is not followed.
func program(line string) (string, bool) {
	_, at, ok := Unwrap(line)
	if !ok {
		return "", false
	}
	return line[at:], true
}

func TestTheProgramBehindAWrapper(t *testing.T) {
	for line, want := range map[string]string{
		// No wrapper: the line is its own program.
		"arch-display x": "arch-display x",
		// A wrapper with nothing after it wraps nothing: it is the program.
		"setsid": "setsid", "env  ": "env  ", "uwsm-app -- xdg-terminal-exec": "xdg-terminal-exec", "setsid setsid setsid setsid": "setsid",
		"  hyprshot":       "  hyprshot",
		"'setsid' x":       "'setsid' x",
		"/usr/bin/env x":   "/usr/bin/env x",
		"setsid>out x":     "setsid>out x",
		"nohup x":          "nohup x",
		"sh -c 'x'":        "sh -c 'x'",
		"sudo x":           "sudo x",
		"timeout 5 x":      "timeout 5 x",
		"exec x":           "exec x",
		"flatpak run x":    "flatpak run x",
		"setsidx --fork y": "setsidx --fork y",

		// uwsm-app: its options, then --.
		"uwsm-app -- arch-floatterm yazi":                   "arch-floatterm yazi",
		"  uwsm-app\t--  x":                                 "x",
		"uwsm-app -s b -- x":                                "x",
		"uwsm-app -sb -- x":                                 "x",
		"uwsm-app -t service -a name -u app-x.service -- x": "x",
		"uwsm-app -d desc -S both -- x":                     "x",
		"uwsm-app -p Type=exec -- x":                        "x",
		"uwsm-app -pType=exec -- x":                         "x",
		"uwsm-app -- $SPOT_CONFIG_DIR/quick.sh state":       "$SPOT_CONFIG_DIR/quick.sh state",
		`uwsm-app -- "$HOME/my scripts/x"`:                  `"$HOME/my scripts/x"`,
		"uwsm-app -- ~/bin/x":                               "~/bin/x",
		"uwsm-app -- /usr/bin/x":                            "/usr/bin/x",

		// setsid
		"setsid x -f":            "x -f",
		"setsid -f x":            "x",
		"setsid -f -w -c x":      "x",
		"setsid -fw x":           "x",
		"setsid --fork --wait x": "x",
		"setsid -- x":            "x",
		"setsid -f -- x":         "x",

		// systemd-run, a user's own
		"systemd-run --user x":                                         "x",
		"systemd-run --user --scope -q --collect -- x":                 "x",
		"systemd-run --scope --user -qG x":                             "x",
		"systemd-run --user -u app.scope --scope x":                    "x",
		"systemd-run --user --unit=app --unit app -uapp x":             "x",
		"systemd-run --user -p Type=exec --property=ExitType=cgroup x": "x",
		"systemd-run --user --property Type=exec x":                    "x",
		"systemd-run --user --description=Mine --slice=app.slice x":    "x",
		"systemd-run --user -E A=1 --setenv=B -EC=2 -d --same-dir x":   "x",

		// env
		"env x":                            "x",
		"env A=1 B= x y":                   "x y",
		"env -i /bin/x":                    "/bin/x",
		"env -i A=1 ~/x":                   "~/x",
		"env --ignore-environment $HOME/x": "$HOME/x",

		// xdg-terminal-exec
		"xdg-terminal-exec /usr/bin/yazi":           "/usr/bin/yazi",
		"xdg-terminal-exec -- ~/bin/x":              "~/bin/x",
		"xdg-terminal-exec $SPOT_CONFIG_DIR/x.sh a": "$SPOT_CONFIG_DIR/x.sh a",

		// Nested, up to three.
		"uwsm-app -t scope -- setsid -f x":           "x",
		"uwsm-app -- setsid -f /usr/bin/x":           "/usr/bin/x",
		"setsid -f uwsm-app -- env A=1 ~/bin/x":      "~/bin/x",
		"uwsm-app -- xdg-terminal-exec ~/bin/arch-x": "~/bin/arch-x",
		"systemd-run --user -- setsid -f /bin/x":     "/bin/x",
		"systemd-run --user --scope -- setsid -f x":  "x",
		"env A=1 systemd-run --user --scope -- x a":  "x a",
	} {
		if got, ok := program(line); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", line, got, ok, want)
		}
	}
}

func TestWhatAWrapperIsNotFollowedThrough(t *testing.T) {
	for _, line := range []string{
		// No program.
		"setsid -f", "uwsm-app --", "systemd-run --user", "env A=1", "env -i",
		// An option not listed.
		"uwsm-app -T -- x", "uwsm-app -h", "uwsm-app --help -- x", "uwsm-app -x -- x", "setsid -V x", "setsid -fx y", "setsid --forkk x",
		"setsid --fo x", "systemd-run --user -t x", "systemd-run --user --wait x", "systemd-run --user -H host x", "systemd-run --user -M m x",
		"systemd-run --user --working-directory=/ x", "systemd-run --user --us x", "env -u A x", "env -C / x", "env -S x", "env - x",
		"env -- x", "env --chdir=/ x", "xdg-terminal-exec -e x", "xdg-terminal-exec --title=x x", "xdg-terminal-exec --hold x",
		// uwsm-app needs --, and takes no Desktop Entry.
		"uwsm-app x", "uwsm-app -s b x", "uwsm-app -- firefox.desktop", "uwsm-app -- firefox.desktop:new-window", "uwsm-app -- ~/a.desktop",
		// A value missing, odd, or itself an option.
		"uwsm-app -s", "uwsm-app -s -- x", "uwsm-app -t other -- x", "uwsm-app -S none -- x", "uwsm-app -p NoEquals -- x",
		"uwsm-app -p RootDirectory=/x -- x", "uwsm-app -d 'a b' -- x", "uwsm-app -a $X -- x",
		"systemd-run --user -u", "systemd-run --user --unit= x", "systemd-run --user --unit", "systemd-run --user --scope=1 x",
		"systemd-run --user -p BindPaths=/a:/b x", "systemd-run --user --property=Environment=PATH=/x x",
		"systemd-run --user -p ExecSearchPath=/x x", "systemd-run --user -E PATH=/x x", "systemd-run --user --setenv=PATH x",
		"systemd-run --user -E 1A=x x", "systemd-run --user --description='a b' x",
		// systemd-run only for the user.
		"systemd-run x", "systemd-run --scope x", "systemd-run --system --user x",
		// env: NAME=value literal, PATH left alone, -i only with a path.
		"env PATH=/x x", "env A=$X x", "env 'A=1' x", `env "A=1" x`, "env A-B=1 x", "env =1 x", "env -i x", "env -i A=1 x",
		// The program: no option once its quotes are gone, nor a path from
		// wherever it is started.
		"setsid -- -f", `setsid "-f" x`, "setsid '-f' x", "setsid bin/x", "setsid ./x", "setsid ../x", "uwsm-app -- x=y",
		// Shell syntax in a wrapper's words.
		"setsid -f;x y", "setsid -f\nx", "uwsm-app -s ${X} -- x", "env A=* x", "env A=~ x", "systemd-run --user -u a\"b\" x",
		"setsid -f|x", "setsid -f# x",
		// Deeper than three.
		"setsid setsid setsid setsid x", "env setsid env setsid x",
		// An inner wrapper whose words are not followed.
		"uwsm-app -- setsid -x y", "setsid env PATH=/x y",
		// Looked for on another PATH than the caller's (#65 review): in a
		// terminal, or by a wrapper inside a user service.
		"xdg-terminal-exec yazi", "xdg-terminal-exec -- x", "uwsm-app -- setsid -f x", "uwsm-app -t service -- env x",
		"systemd-run --user -- setsid x", "uwsm-app -- xdg-terminal-exec arch-x", "uwsm-app -- setsid xdg-terminal-exec /bin/x",
		// What a loader or interpreter loads, or where a terminal's entry is read.
		"env LD_PRELOAD=/x.so y", "env BASH_ENV=/x y", "env XDG_CONFIG_HOME=/x xdg-terminal-exec /bin/y", "env PYTHONPATH=/x y",
		"systemd-run --user -E LD_LIBRARY_PATH=/x -- y", "env NODE_OPTIONS=--require=/x y",
	} {
		if got, ok := program(line); ok {
			t.Errorf("%q: followed to %q", line, got)
		}
	}
}

func TestWhereEachWrapperIs(t *testing.T) {
	line := "  uwsm-app -t scope -- setsid -f x"
	ws, at, ok := Unwrap(line)
	if !ok || len(ws) != 2 || line[ws[0]:ws[0]+8] != "uwsm-app" || line[ws[1]:ws[1]+6] != "setsid" || line[at:] != "x" {
		t.Errorf("%v %d %v", ws, at, ok)
	}
	if ws, _, ok := Unwrap("setsid -x y"); ok || len(ws) != 1 || ws[0] != 0 {
		t.Errorf("not followed: %v %v", ws, ok)
	}
	if ws, at, ok := Unwrap("x y"); !ok || ws != nil || at != 0 {
		t.Errorf("no wrapper: %v %d %v", ws, at, ok)
	}
}
