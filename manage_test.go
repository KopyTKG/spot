package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/escalate"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

// fakeWriterRun stands in for /etc/spot/escalate and the writer: nothing here
// gets root.
func fakeWriterRun(t *testing.T, script string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	os.Chmod(dir, 0o700)
	for name, text := range map[string]string{"escalate": "#!/bin/sh\n" + script, "spot-approve": "#!/bin/sh\n"} {
		if err := os.WriteFile(dir+"/"+name, []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	e, by, w := escalate.Escalator, escalate.By, writer
	escalate.Escalator, escalate.By, writer = dir+"/escalate", rootonly.Check{Owner: os.Getuid(), Top: dir}, dir+"/spot-approve"
	t.Cleanup(func() { escalate.Escalator, escalate.By, writer = e, by, w })
	return dir
}

func TestManageStartsTheWriterWithNoTerminal(t *testing.T) {
	d := fakeWriterRun(t, `dir=$(dirname "$0"); printf '%s\n' "$@" > "$dir/args"; [ -t 0 ] && exit 9; echo "sudo: wrong" >&2; exit ${FAIL:-0}`)
	sum := strings.Repeat("ab", 32)
	do := managerActions(approval.Store{})
	run, err := do.Approve([]approval.Listed{{Kind: "setup", Name: "/h/dots", Hash: sum}})
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Wait(); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(d + "/args")
	want := "spot\napprove setup /h/dots\n--\n" + writer + "\nlisted\nsetup\n/h/dots\n" + sum + "\n"
	if string(args) != want {
		t.Errorf("%q, want %q", args, want)
	}

	t.Setenv("FAIL", "1")
	run, err = do.Revoke("setup", "/h/dots")
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Wait(); err == nil || !strings.Contains(err.Error(), "sudo: wrong") {
		t.Error(err)
	}
}

func TestManageCancelsTheAsking(t *testing.T) {
	fakeWriterRun(t, "sleep 60 & wait\n")
	run, err := managerActions(approval.Store{}).Revoke("setup", "/h/dots")
	if err != nil {
		t.Fatal(err)
	}
	run.Cancel()
	if err := run.Wait(); err == nil || err.Error() != "cancelled" {
		t.Fatal(err)
	}
}

// The asking for a password ends with the process that asked, also when that one
// could say nothing: its pipe closes.
func TestAGroupEndsWithItsCaller(t *testing.T) {
	for said, ends := range map[string]bool{"": true, "over\n": false} {
		group := exec.Command("sleep", "30")
		group.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := group.Start(); err != nil {
			t.Fatal(err)
		}
		w := exec.Command("/proc/self/exe", endWithArg, strconv.Itoa(group.Process.Pid))
		w.Stdin = strings.NewReader(said)
		if err := w.Run(); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { group.Wait(); close(done) }()
		select {
		case <-done:
			if !ends {
				t.Errorf("%q: the group was ended", said)
			}
		case <-time.After(time.Second):
			if ends {
				t.Errorf("%q: the group goes on", said)
			}
			group.Process.Kill()
			<-done
		}
	}
}
