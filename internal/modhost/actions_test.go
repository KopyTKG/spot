package modhost

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/modhost/channel"
)

func init() {
	action.Register(action.Spec{Do: "fakehost.say", Kind: "fakehost", Grant: "say", Params: []action.Param{
		{Name: "text", Type: action.Text},
		{Name: "level", Type: action.Int, Min: 0, Max: 9, Optional: true},
	}}, func(_ context.Context, c action.Checked) (any, error) {
		return map[string]any{"said": len(c.Values["text"].(string))}, nil
	})
	action.Register(action.Spec{Do: "fakehost.fail", Kind: "fakehost", Grant: "say"},
		func(context.Context, action.Checked) (any, error) { return nil, fmt.Errorf("it did not work") })
	action.Register(action.Spec{Do: "fakehost.boom", Kind: "fakehost", Grant: "say"},
		func(context.Context, action.Checked) (any, error) { panic("a bug") })
}

// An action that panics fails its request; the daemon goes on.
func TestAPanickingActionFailsOnlyItsRequest(t *testing.T) {
	log.SetOutput(io.Discard)
	defer log.SetOutput(os.Stderr)
	r, answers, ev, err := fakeHost(t, granted, ask(1, "fakehost.boom", `{}`))
	if err != nil || !r.Ready || len(answers) != 1 || answers[0].Error != "fakehost.boom: failed" || !strings.Contains(ev.all(), "failed action fakehost.boom") {
		t.Errorf("%v %+v %s", err, answers, ev.all())
	}
}

var granted = action.Asker{Mod: "m", Grants: map[string]map[string]string{"fakehost": {"say": "why"}}}

type events struct {
	mu   sync.Mutex
	list []channel.Event
}

func (e *events) add(ev channel.Event) { e.mu.Lock(); e.list = append(e.list, ev); e.mu.Unlock() }
func (e *events) all() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var b strings.Builder
	for _, ev := range e.list {
		fmt.Fprintf(&b, "%s %s\n", ev.Kind, ev.What)
	}
	return b.String()
}

// fakeHost is a host that, given a message, says each of lines in turn,
// reading the daemon's answer after each one that asks, then a final reply.
// It returns the answers it was given.
func fakeHost(t *testing.T, asker action.Asker, lines ...string) (channel.Reply, []channel.Answer, *events, error) {
	t.Helper()
	ours, theirs := net.Pipe()
	defer ours.Close()
	ev := &events{}
	h := &Host{conn: ours, in: bufio.NewReader(ours), asker: asker, audit: ev.add}
	var answers []channel.Answer
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer theirs.Close()
		in := bufio.NewReader(theirs)
		if _, err := in.ReadString('\n'); err != nil {
			return
		}
		for _, l := range lines {
			if _, err := theirs.Write([]byte(l + "\n")); err != nil {
				return
			}
			s, err := in.ReadString('\n')
			if err != nil {
				return
			}
			var m channel.Message
			if json.Unmarshal([]byte(s), &m) != nil || m.Op != channel.OpAnswer || m.Answer == nil {
				t.Errorf("not an answer: %s", s)
				return
			}
			answers = append(answers, *m.Answer)
		}
		theirs.Write([]byte(`{"ready":true,"result":"done"}` + "\n"))
	}()
	r, err := h.exchange(channel.Message{Op: channel.OpGet, Name: "x"}, 5*time.Second)
	ours.Close() // a host the daemon stopped may be in the middle of a line
	<-done
	return r, answers, ev, err
}

func ask(id int, do, args string) string {
	return fmt.Sprintf(`{"ask":{"id":%d,"do":%q,"args":%s}}`, id, do, args)
}

// The daemon does what a mod's approval grants, whatever the host claims
// beside its ask (F1), and every ask is in the audit log (F9).
func TestAnAskIsCheckedAsTheDaemonsAsker(t *testing.T) {
	claims := `{"ask":{"id":2,"do":"fakehost.say","args":{"text":"hi"},"grants":{"fakehost":{"say":"x"}},"config":true,"parser":false},"ready":true,"grants":{"fakehost":{"say":"x"}}}`
	r, answers, ev, err := fakeHost(t, action.Asker{Mod: "m", Grants: map[string]map[string]string{}},
		ask(1, "fakehost.say", `{"text":"secret words","level":3}`), claims)
	if err != nil || string(r.Result) != `"done"` {
		t.Fatalf("%v %s", err, r.Result)
	}
	for i, a := range answers {
		if a.ID != int64(i+1) || !strings.Contains(a.Error, "has no permissions.fakehost say") || a.Result != nil {
			t.Errorf("not granted, and answered %+v", a)
		}
	}
	if got := ev.all(); strings.Count(got, "refused action fakehost.say") != 2 {
		t.Errorf("audit:\n%s", got)
	}

	_, answers, ev, err = fakeHost(t, granted, ask(7, "fakehost.say", `{"text":"secret words","level":3}`))
	if err != nil || len(answers) != 1 || answers[0].ID != 7 || answers[0].Error != "" || string(answers[0].Result) != `{"said":12}` {
		t.Fatalf("granted: %v %+v", err, answers)
	}
	got := ev.all()
	if got != "action action fakehost.say level=3\n" {
		t.Errorf("audit: %q", got)
	}
	if strings.Contains(got, "secret") {
		t.Error("the audit log holds the text")
	}
}

// A parser's host can do nothing, granted or not (F7).
func TestAParserHostIsRefused(t *testing.T) {
	asker := granted
	asker.Parser = true
	_, answers, ev, err := fakeHost(t, asker, ask(1, "fakehost.say", `{"text":"x"}`))
	if err != nil || len(answers) != 1 || !strings.Contains(answers[0].Error, "a parser can do no action") {
		t.Errorf("%v %+v", err, answers)
	}
	if !strings.Contains(ev.all(), "refused action fakehost.say") {
		t.Errorf("audit: %q", ev.all())
	}
}

// What is wrong with an ask is answered as an error; the host is not
// stopped, and its reply still comes.
func TestAMalformedAskIsRefusedNotFatal(t *testing.T) {
	_, answers, ev, err := fakeHost(t, granted,
		ask(1, "fakehost.say", `[1,2]`),
		ask(2, "fakehost.say", `"text"`),
		ask(3, "fakehost.say", `{"text":"x","exec":"rm -rf ~"}`),
		ask(4, "fakehost.nothing", `{}`),
		ask(5, "fakehost.say", `{"text":"two\nlines"}`),
		ask(6, "fakehost.say", `null`),
		ask(7, "fakehost.fail", `{}`),
		ask(8, strings.Repeat("x", 1000), `{}`),
	)
	if err != nil || len(answers) != 8 {
		t.Fatalf("%v, %d answers", err, len(answers))
	}
	for i, a := range answers {
		if a.Error == "" || a.ID != int64(i+1) {
			t.Errorf("ask %d answered %+v", i+1, a)
		}
	}
	got := ev.all()
	if strings.Count(got, "refused ") != 7 || !strings.Contains(got, "failed action fakehost.fail") || strings.Contains(got, "rm -rf") || strings.Contains(got, strings.Repeat("x", 100)) {
		t.Errorf("audit:\n%s", got)
	}
}

// Asks are bounded per message: past MaxAsks the host is stopped, with one
// line in the audit log, not one per refusal (#36 review).
func TestAsksAreBounded(t *testing.T) {
	var lines []string
	for i := range channel.MaxAsks + 50 {
		lines = append(lines, ask(i+1, "fakehost.say", `{"text":"x"}`))
	}
	_, answers, ev, err := fakeHost(t, granted, lines...)
	if err == nil || !strings.Contains(err.Error(), "more than") || len(answers) != channel.MaxAsks {
		t.Fatalf("%v, %d answers", err, len(answers))
	}
	if got := ev.all(); strings.Count(got, "more than") != 1 {
		t.Errorf("audit:\n%s", got)
	}
}

// Before a host is ready it may ask for nothing: its asker is not yet set.
func TestTheZeroAskerDoesNothing(t *testing.T) {
	_, answers, _, err := fakeHost(t, action.Asker{}, ask(1, "fakehost.say", `{"text":"x"}`))
	if err != nil || len(answers) != 1 || answers[0].Error == "" {
		t.Errorf("%v %+v", err, answers)
	}
}
