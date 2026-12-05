package provider

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/mod"
	"gitlab.com/KopyTKG/spot/internal/modhost/channel"
)

// spot.act passes the arguments on as JSON, faithfully and bounded, and gives
// back the answer as Lua values, or raises the refusal.
func TestSpotAct(t *testing.T) {
	var asked []string
	act := func(_ context.Context, do string, args json.RawMessage) (json.RawMessage, error) {
		asked = append(asked, do+" "+string(args))
		switch do {
		case "x.read":
			return json.RawMessage(`[{"title":"a","at":[1,2]}]`), nil
		case "x.refused":
			return nil, errors.New("x.refused: mod t has no permissions.x refused")
		}
		return nil, nil
	}
	src := `
spot.on("go", function()
  local r = spot.act("x.read", { set = { 5, 10 }, on = true, name = "DP-1", n = 1.5, toggle = { { 1, 2 }, { 3, 4 } } })
  assert(r[1].title == "a" and r[1].at[2] == 2)
  assert(spot.act("x.none") == nil)
  assert(spot.act("x.none", {}) == nil)
  local ok, err = pcall(spot.act, "x.refused", { a = 1 })
  assert(not ok and err:find("no permissions"), err)
  return "ok"
end)
spot.on("bad", function(a)
  local t = {}
  local cases = {
    fn = function() return spot.act("x.y", { f = spot.time }) end,
    list = function() return spot.act("x.y", { 1, 2 }) end,
    text = function() return spot.act("x.y", "set=5") end,
    cycle = function() t.me = t return spot.act("x.y", t) end,
    deep = function() local d = {} for i = 1, 10 do d = { d = d } end return spot.act("x.y", d) end,
    big = function() return spot.act("x.y", { s = ("x"):rep(100000) }) end,
    mixed = function() return spot.act("x.y", { 1, a = 2 }) end,
  }
  local ok, err = pcall(cases[a[1]])
  return ok and "passed" or err
end)`
	r, reply := Open(channel.Load{Mod: mod.Mod{Name: "t", Source: []byte(src)}}, act)
	if reply.Error != "" {
		t.Fatal(reply.Error)
	}
	if out := r.Call("go", nil); out.Error != "" || string(out.Result) != `"ok"` {
		t.Fatalf("%s %s", out.Error, out.Result)
	}
	want := []string{`x.read {"n":1.5,"name":"DP-1","on":true,"set":[5,10],"toggle":[[1,2],[3,4]]}`, "x.none ", "x.none ", `x.refused {"a":1}`}
	if strings.Join(asked, "\n") != strings.Join(want, "\n") {
		t.Errorf("asked:\n%s", strings.Join(asked, "\n"))
	}
	asked = nil
	for _, c := range []string{"fn", "list", "text", "cycle", "deep", "big", "mixed"} {
		out := r.Call("bad", []string{c})
		if out.Error != "" || string(out.Result) == `"passed"` {
			t.Errorf("%s: %s %s", c, out.Error, out.Result)
		}
	}
	if len(asked) > 0 {
		t.Errorf("passed on: %q", asked)
	}

	// Without a daemon to ask, nothing.
	r, _ = Open(channel.Load{Mod: mod.Mod{Name: "t", Source: []byte(`spot.on("go", function() return spot.act("x.y") end)`)}}, nil)
	if out := r.Call("go", nil); !strings.Contains(out.Error, "no action can be asked for") {
		t.Errorf("%s", out.Error)
	}
}
