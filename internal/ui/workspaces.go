package ui

// A widget limited to some workspaces (#97) needs to know which each monitor
// shows. Hyprland and Sway say, and tell of a change. Elsewhere it is not known
// and the widget is shown on all.

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
)

type spaces struct {
	ask    func() (map[string][]string, error)
	listen func(changed func()) error // returns when the compositor hangs up
	now    map[string][]string        // of each monitor: what it shows, by number and name
}

func (s *spaces) known() bool { return s != nil && s.now != nil }

// shows reports whether the monitor shows one of the workspaces wanted. What is
// not known counts as shown.
func (s *spaces) shows(monitor string, wanted []string) bool {
	if !s.known() {
		return true
	}
	return slices.ContainsFunc(s.now[monitor], func(on string) bool { return slices.Contains(wanted, on) })
}

// read asks again. A failed asking keeps what was known.
func (s *spaces) read() {
	if s.ask == nil {
		return
	}
	now, err := s.ask()
	if err != nil {
		log.Printf("widget: workspaces: %v", err)
		return
	}
	s.now = now
}

// followWorkspaces reads the workspaces shown, and calls changed on the main
// loop as they change.
func followWorkspaces(changed func()) *spaces {
	s := &spaces{}
	runtime, signature := os.Getenv("XDG_RUNTIME_DIR"), os.Getenv("HYPRLAND_INSTANCE_SIGNATURE")
	switch sway := os.Getenv("SWAYSOCK"); {
	case runtime != "" && signature != "":
		dir := filepath.Join(runtime, "hypr", signature)
		s.ask = func() (map[string][]string, error) {
			reply, err := askHyprland(filepath.Join(dir, ".socket.sock"), "j/monitors")
			if err != nil {
				return nil, err
			}
			return hyprlandSpaces(reply)
		}
		s.listen = func(changed func()) error {
			return hyprlandEvents(filepath.Join(dir, ".socket2.sock"), changed)
		}
	case sway != "":
		s.ask = func() (map[string][]string, error) {
			c, err := net.DialTimeout("unix", sway, time.Second)
			if err != nil {
				return nil, err
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(time.Second))
			reply, err := swayAsk(c, swayOutputs, "")
			if err != nil {
				return nil, err
			}
			return swaySpaces(reply)
		}
		s.listen = func(changed func()) error { return swayEvents(sway, changed) }
	default:
		log.Print("widget: workspace needs Hyprland or Sway: it shows on all workspaces")
		return s
	}
	s.read()
	listen := s.listen
	go func() {
		for {
			err := listen(func() {
				coreglib.IdleAdd(func() {
					s.read()
					changed()
				})
			})
			log.Printf("widget: workspaces: %v", err)
			time.Sleep(2 * time.Second)
		}
	}()
	return s
}

func hyprlandSpaces(reply []byte) (map[string][]string, error) {
	type space struct {
		ID   int
		Name string
	}
	var monitors []struct {
		Name             string
		ActiveWorkspace  space
		SpecialWorkspace space
	}
	if err := json.Unmarshal(reply, &monitors); err != nil {
		return nil, err
	}
	now := map[string][]string{}
	for _, m := range monitors {
		for _, w := range []space{m.ActiveWorkspace, m.SpecialWorkspace} {
			if w.Name != "" {
				now[m.Name] = append(now[m.Name], w.Name)
				if w.ID != 0 {
					now[m.Name] = append(now[m.Name], strconv.Itoa(w.ID))
				}
			}
		}
	}
	return now, nil
}

func hyprlandEvents(socket string, changed func()) error {
	c, err := net.Dial("unix", socket)
	if err != nil {
		return err
	}
	defer c.Close()
	lines := bufio.NewScanner(c)
	for lines.Scan() {
		event, _, _ := strings.Cut(lines.Text(), ">>")
		for _, of := range []string{"workspace", "focusedmon", "moveworkspace", "renameworkspace", "activespecial", "monitoradded"} {
			if strings.HasPrefix(event, of) {
				changed()
				break
			}
		}
	}
	return errors.Join(errors.New("Hyprland's events ended"), lines.Err())
}

// Sway's IPC: "i3-ipc", the length and the type, then that many bytes.
const (
	swaySubscribe = 2
	swayOutputs   = 3
	swayMost      = 4 << 20
)

func swayWrite(w io.Writer, kind uint32, payload string) error {
	msg := binary.NativeEndian.AppendUint32([]byte("i3-ipc"), uint32(len(payload)))
	msg = binary.NativeEndian.AppendUint32(msg, kind)
	_, err := w.Write(append(msg, payload...))
	return err
}

func swayRead(r io.Reader) ([]byte, error) {
	head := make([]byte, 14)
	if _, err := io.ReadFull(r, head); err != nil {
		return nil, err
	}
	n := binary.NativeEndian.Uint32(head[6:])
	if string(head[:6]) != "i3-ipc" || n > swayMost {
		return nil, errors.New("not a reply of Sway")
	}
	payload := make([]byte, n)
	_, err := io.ReadFull(r, payload)
	return payload, err
}

func swayAsk(c io.ReadWriter, kind uint32, payload string) ([]byte, error) {
	if err := swayWrite(c, kind, payload); err != nil {
		return nil, err
	}
	return swayRead(c)
}

// swaySpaces reads get_outputs. A workspace named "6:web" is 6 too.
func swaySpaces(reply []byte) (map[string][]string, error) {
	var outputs []struct {
		Name    string
		Current string `json:"current_workspace"`
	}
	if err := json.Unmarshal(reply, &outputs); err != nil {
		return nil, err
	}
	now := map[string][]string{}
	for _, o := range outputs {
		if o.Current == "" {
			continue
		}
		now[o.Name] = []string{o.Current}
		if number, _, named := strings.Cut(o.Current, ":"); named {
			now[o.Name] = append(now[o.Name], number)
		}
	}
	return now, nil
}

func swayEvents(socket string, changed func()) error {
	c, err := net.Dial("unix", socket)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err := swayAsk(c, swaySubscribe, `["workspace"]`); err != nil {
		return err
	}
	changed() // what happened before it listened
	for {
		if _, err := swayRead(c); err != nil {
			return err
		}
		changed()
	}
}
