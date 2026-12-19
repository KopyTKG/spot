// Package protocol is what a client and the daemon say to each other over the
// socket. No GTK.
package protocol

import (
	"encoding/json"
	"fmt"
	"net"
)

// Exit statuses, documented in the README.
const (
	ExitSubmitted = 0
	ExitCancelled = 1
	ExitUsage     = 2
	ExitError     = 3
	ExitBack      = 4 // the Back control was used
)

// Version is the build of this binary, set by main: a daemon and a client that
// differ do not talk.
var Version = "dev"

// The daemon and its clients talk over a Unix socket. One connection carries
// one request and one response, each a single JSON value.
//
//	client                            daemon
//	  | -- request{op:"show",...} -->   |   queued / stacked behind what is showing
//	  |            (blocks)             |   ... the user answers ...
//	  | <-- response{code,stdout,...} -- |

// Operations a request can ask for.
const (
	OpShow    = "show"    // display a dialog and wait for the answer
	OpDismiss = "dismiss" // cancel everything that is showing or waiting
	OpQuit    = "quit"    // exit once idle
	OpPing    = "ping"    // liveness + version
	OpGet     = "get"     // a value of a mod
	OpCall    = "call"    // run a request of a mod
	OpWatch   = "watch"   // a value of a mod, again on every change
	OpReload  = "reload"  // start mods anew; Name is one, "" all
	OpMods    = "mods"    // how the mods are doing
	OpParse   = "parse"   // run a parser on Stdin; Name is the parser
)

type Request struct {
	Op      string `json:"op"`
	Version string `json:"version"`

	// opShow: the caller's view of the world. The config is re-read by the
	// daemon on every request, so edits apply immediately; env and dir are
	// what submit.exec / submit.spawn commands run with.
	Config string   `json:"config,omitempty"` // absolute path
	Env    []string `json:"env,omitempty"`    // KEY=VALUE, the caller's environment
	Dir    string   `json:"dir,omitempty"`
	Stdin  string   `json:"stdin,omitempty"` // for list items with stdin = true
	Page   string   `json:"page,omitempty"`  // a menu: the page to open on

	// How this dialog relates to the ones around it.
	Chain bool `json:"chain,omitempty"` // another dialog follows: keep the window up for it
	Last  bool `json:"last,omitempty"`  // nothing follows: release the window at once
	Sub   bool `json:"sub,omitempty"`   // open on top of the current dialog, which returns when this one closes
	// Replace: take the place of the dialog on screen and those it covers,
	// which are cancelled, instead of waiting for them.
	Replace bool `json:"replace,omitempty"`
	// Window: shown as a normal window by the process that asks, never sent
	// to the daemon.
	Window bool `json:"-"`
	// Own: the process that asks shows the dialog itself.
	Own  bool `json:"-"`
	Back bool `json:"back,omitempty"` // show the Back control (SPOT_BACK in Env asks for it too)
	// Accept: the client reads a Response with Accepted before the
	// dialog's own. Only then is one sent: a client that does not ask would
	// take it for the dialog's answer (two builds of one version string).
	Accept bool `json:"accept,omitempty"`

	// opGet, opCall
	Name string   `json:"name,omitempty"` // mod.value or mod.request
	Args []string `json:"args,omitempty"`
}

type Response struct {
	Code    int    `json:"code"` // the exit status `spot` should end with
	Stdout  string `json:"stdout,omitempty"`
	Stderr  string `json:"stderr,omitempty"`
	Version string `json:"version,omitempty"` // the daemon's build
	Stale   bool   `json:"stale,omitempty"`   // daemon and client builds differ: restart the daemon
	// Accepted: the daemon took a dialog and is about to show it; sent only
	// when the request asks for it (Request.Accept). It comes
	// before the dialog's own response; from here on what the dialog does
	// may have happened, so a caller that loses the daemon must not show the
	// dialog again itself.
	Accepted bool `json:"accepted,omitempty"`
	// Fault: spot itself could not show the dialog (as opposed to a command of
	// the dialog failing). The client tells the user when stderr goes unseen.
	Fault bool `json:"fault,omitempty"`
	// DaemonStopped: the client's own, never sent: the daemon went away
	// after it took the dialog. Said as that, not as a dialog that did not
	// open.
	DaemonStopped bool `json:"-"`
	// Result of opGet and opCall, as the mod gave it.
	Result json.RawMessage `json:"result,omitempty"`
}

// RoundTrip sends req on conn and returns the daemon's answer.
func RoundTrip(conn net.Conn, req Request) (Response, error) {
	var resp Response
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return resp, fmt.Errorf("send: %w", err)
	}
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return resp, fmt.Errorf("receive: %w", err)
	}
	return resp, nil
}

// Show sends an OpShow request and returns the dialog's response. accepted
// is whether the daemon said it took the dialog: an error after that is the
// daemon gone while the dialog was up, not a daemon that never had it.
func Show(conn net.Conn, req Request) (resp Response, accepted bool, err error) {
	req.Accept = true
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return resp, false, fmt.Errorf("send: %w", err)
	}
	in := json.NewDecoder(conn)
	for {
		resp = Response{}
		if err := in.Decode(&resp); err != nil {
			return resp, accepted, fmt.Errorf("receive: %w", err)
		}
		if !resp.Accepted {
			return resp, accepted, nil
		}
		accepted = true
	}
}

// EnvLookup adapts a KEY=VALUE slice to the lookup parseConfig wants.
func EnvLookup(env []string) func(string) (string, bool) {
	m := make(map[string]string, len(env))
	for _, kv := range env {
		for i := 0; i < len(kv); i++ {
			if kv[i] == '=' {
				m[kv[:i]] = kv[i+1:]
				break
			}
		}
	}
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

// MaxStdin is how much a dialog takes on stdin. A request has room for it also
// when every byte needs escaping.
const MaxStdin = 8 << 20
