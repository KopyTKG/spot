package root

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/mod"
)

// ss is a mod with an entry that hands its output to the mod, and one that
// does not.
func ss(t *testing.T, prog string) action.Asker {
	out := entry(t, mod.RootEntry{"name": "sockets", "reason": "show every socket's process", "command": []any{prog, "-H", "-tunap"}, "output": true})
	quiet := entry(t, mod.RootEntry{"name": "quiet", "reason": "r", "command": []any{prog}})
	return action.Asker{Mod: "sockets", Grants: map[string]map[string]string{"root": {out: "show every socket's process", quiet: "r"}}}
}

// ran runs entry name and waits for it to end: its id.
func ran(t *testing.T, a action.Asker, name string, ended chan End) int64 {
	t.Helper()
	id, err := action.Do(context.Background(), action.Request{Do: "root.run", Args: map[string]any{"name": name}}, a)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("it did not end")
	}
	return id.(int64)
}

func read(a action.Asker, name string, id int64) (any, error) {
	return action.Do(context.Background(), action.Request{Do: "root.output", Args: map[string]any{"name": name, "id": id}}, a)
}

// What a command whose entry says output = true prints is kept once it has
// ended, text only, at most MaxOutput, cut at a whole line, for the mod that
// ran it to read once, for Keep; what it writes to its error output is not
// (#67).
func TestARootCommandsOutputIsHandedToTheMod(t *testing.T) {
	d, _ := fakeRoot(t, "#!/bin/sh\nprintf 'tcp LISTEN 0 0 *:22 users:((\"sshd\",pid=1,fd=3))\\n'\necho secret >&2\n")
	var mu sync.Mutex
	var audit []string
	Audit = func(mod, kind, what string) {
		mu.Lock()
		audit = append(audit, mod+" "+kind+" "+what)
		mu.Unlock()
	}
	ended := make(chan End, 4)
	Ended = func(_ string, e End) { ended <- e }
	a := ss(t, d+"/ufw")
	id := ran(t, a, "sockets", ended)
	v, err := read(a, "sockets", id)
	want := map[string]any{"text": "tcp LISTEN 0 0 *:22 users:((\"sshd\",pid=1,fd=3))\n", "cut": false}
	if err != nil || v.(map[string]any)["text"] != want["text"] || v.(map[string]any)["cut"] != false {
		t.Errorf("%v %v", v, err)
	}
	mu.Lock()
	if len(audit) != 3 || audit[2] != "sockets root output ("+strconv.FormatInt(id, 10)+"): 48 bytes, kept for the mod" {
		t.Errorf("%q", audit)
	}
	mu.Unlock()
	// Once.
	if _, err := read(a, "sockets", id); err == nil || !strings.Contains(err.Error(), "read already") {
		t.Errorf("read twice: %v", err)
	}
	// Not by another mod, nor by another entry's name, nor of an entry that
	// does not say output = true; never by a config.
	id = ran(t, a, "sockets", ended)
	other := ss(t, d+"/ufw")
	other.Mod = "other"
	for _, c := range []struct {
		from action.Asker
		name string
		want string
	}{
		{other, "sockets", "no output of command"},
		{a, "quiet", "does not say output = true"},
		{a, "nothing", "entries named"},
	} {
		if _, err := read(c.from, c.name, id); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s: %v, want %q", c.from.Mod, c.name, err, c.want)
		}
	}
	if _, err := action.Check(action.Request{Do: "root.output", Args: map[string]any{"name": "sockets", "id": 1}}, action.Asker{Config: true}); err == nil {
		t.Error("a config read it")
	}
	if _, err := read(a, "sockets", id); err != nil {
		t.Errorf("after those: %v", err)
	}
	// An entry without output = true keeps nothing.
	qid := ran(t, a, "quiet", ended)
	keptMu.Lock()
	_, there := outputs["sockets"][qid]
	keptMu.Unlock()
	if there {
		t.Error("the output of quiet is kept")
	}

	// Past MaxOutput: cut at the last whole line, and said to be.
	os.WriteFile(d+"/escalate", []byte("#!/bin/sh\nyes 0123456789 | head -c 1100000\n"), 0o755)
	id = ran(t, a, "sockets", ended)
	v, err = read(a, "sockets", id)
	if text, _ := v.(map[string]any)["text"].(string); err != nil || v.(map[string]any)["cut"] != true || len(text) > MaxOutput ||
		len(text) < MaxOutput-11 || !strings.HasSuffix(text, "0123456789\n") {
		t.Errorf("cut: %d %v %v", len(text), v.(map[string]any)["cut"], err)
	}
	// What is no text is not handed on.
	for _, script := range []string{"printf 'a\\000b'", "printf 'a\\377b'"} {
		os.WriteFile(d+"/escalate", []byte("#!/bin/sh\n"+script+"\n"), 0o755)
		id = ran(t, a, "sockets", ended)
		if v, err := read(a, "sockets", id); err == nil || !strings.Contains(err.Error(), "not text") {
			t.Errorf("%s: %v %v", script, v, err)
		}
	}
	// While it runs, it is not there yet.
	gate := t.TempDir() + "/go"
	os.WriteFile(d+"/escalate", []byte("#!/bin/sh\nwhile [ ! -e "+gate+" ]; do sleep 0.01; done\necho done\n"), 0o755)
	v, err = action.Do(context.Background(), action.Request{Do: "root.run", Args: map[string]any{"name": "sockets"}}, a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := read(a, "sockets", v.(int64)); err == nil || !strings.Contains(err.Error(), "still running") {
		t.Errorf("running: %v", err)
	}
	os.WriteFile(gate, nil, 0o600)
	<-ended
	// Past Keep, it is gone.
	was := Keep
	Keep = 50 * time.Millisecond
	t.Cleanup(func() { Keep = was })
	id = ran(t, a, "sockets", ended)
	time.Sleep(100 * time.Millisecond)
	if _, err := read(a, "sockets", id); err == nil || !strings.Contains(err.Error(), "kept no longer") {
		t.Errorf("past Keep: %v", err)
	}
	// At most maxKept of one mod at once: the oldest go.
	Keep = time.Minute
	os.WriteFile(d+"/escalate", []byte("#!/bin/sh\necho x\n"), 0o755)
	var all []int64
	for range maxKept + 2 {
		all = append(all, ran(t, a, "sockets", ended))
	}
	if _, err := read(a, "sockets", all[0]); err == nil {
		t.Error("the oldest is kept")
	}
	if _, err := read(a, "sockets", all[len(all)-1]); err != nil {
		t.Errorf("the newest: %v", err)
	}
	// Past Keep it is dropped whoever asks next, not held until the same mod
	// runs another command; Forget drops a mod's at once.
	Keep = 50 * time.Millisecond
	gone := ran(t, a, "sockets", ended)
	time.Sleep(100 * time.Millisecond)
	keptMu.Lock()
	sweep()
	_, left := outputs["sockets"][gone]
	keptMu.Unlock()
	if left {
		t.Error("an output past Keep is still held")
	}
	Keep = time.Minute
	id = ran(t, a, "sockets", ended)
	Forget("sockets")
	if _, err := read(a, "sockets", id); err == nil {
		t.Error("read after Forget")
	}
}
