package system

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// audio: PipeWire's outputs (its sinks), and which one is the default. What
// there is, is read from `pw-dump`, PipeWire's own JSON of its objects; the
// default is set with `wpctl set-default <id>`, an id pw-dump just said is a
// sink. A name is only ever matched against what pw-dump said, never passed
// on.
func init() {
	action.Register(action.Spec{
		Do: "audio.read.outputs", Kind: "audio", Grant: "read", Read: true,
		About: "every audio output (a PipeWire sink): id, name, description, and whether it is the default",
	}, func(ctx context.Context, _ action.Checked) (any, error) {
		ctx, cancel := context.WithTimeout(ctx, audioTimeout)
		defer cancel()
		sinks, def, err := outputs(ctx)
		if err != nil {
			return nil, err
		}
		out := []any{}
		for _, s := range sinks {
			out = append(out, s.value(s.Name == def))
		}
		return out, nil
	})
	action.Register(action.Spec{
		Do: "audio.output.default", Kind: "audio", Grant: "output",
		OneOf: [][]string{{"id", "name", "step"}}, Params: []action.Param{
			{Name: "id", Type: action.Int, Min: 0, Max: 1<<32 - 1, Optional: true, About: "an output's id, as audio.read.outputs says it"},
			{Name: "name", Type: action.Name, Optional: true, About: "an output's name, as audio.read.outputs says it"},
			{Name: "step", Type: action.Choice, Choices: []string{"next", "prev"}, Optional: true, About: "the output after the default one, or before it, in the order of their ids"},
		},
		About: "make an output the default: by its id or name, or the next or previous one; the output it made the default",
	}, func(ctx context.Context, c action.Checked) (any, error) {
		return setOutput(ctx, c.Values)
	})
}

const audioTimeout = 3 * time.Second

// audioLock makes a step one read and one change.
var audioLock sync.Mutex

type sink struct {
	ID                int64
	Name, Description string
}

func (s sink) value(def bool) map[string]any {
	return map[string]any{"id": s.ID, "name": s.Name, "description": s.Description, "default": def}
}

// pwObject is an object of pw-dump, as far as it is read.
type pwObject struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
	Info *struct {
		Props map[string]any `json:"props"`
	} `json:"info"`
	Props    map[string]any `json:"props"`
	Metadata []struct {
		Subject int64           `json:"subject"`
		Key     string          `json:"key"`
		Value   json.RawMessage `json:"value"`
	} `json:"metadata"`
}

// outputs are the sinks PipeWire has, by id, and the name of the default one
// ("" when none is).
func outputs(ctx context.Context) ([]sink, string, error) {
	out, errOut := bounded{max: 32 << 20}, bounded{max: 4 << 10}
	c := command(ctx, pwDump)
	c.Stdout, c.Stderr = &out, &errOut
	if err := c.Run(); err != nil {
		if missing(err) {
			return nil, "", notInstalled(err, pwDump, "pipewire")
		}
		return nil, "", fmt.Errorf("PipeWire does not answer (pw-dump: %v)%s", err, said(errOut.b))
	}
	if out.over {
		return nil, "", errors.New("pw-dump: said too much")
	}
	var objects []pwObject
	if err := json.Unmarshal(out.b, &objects); err != nil {
		return nil, "", fmt.Errorf("pw-dump: %w", err)
	}
	var sinks []sink
	def := ""
	for _, o := range objects {
		switch o.Type {
		case "PipeWire:Interface:Node":
			if o.Info == nil || o.Info.Props["media.class"] != "Audio/Sink" {
				continue
			}
			name, _ := o.Info.Props["node.name"].(string)
			desc, _ := o.Info.Props["node.description"].(string)
			if desc == "" {
				desc, _ = o.Info.Props["node.nick"].(string)
			}
			if desc == "" {
				desc = name
			}
			sinks = append(sinks, sink{ID: o.ID, Name: name, Description: desc})
		case "PipeWire:Interface:Metadata":
			if o.Props["metadata.name"] != "default" {
				continue
			}
			for _, m := range o.Metadata {
				if m.Subject == 0 && m.Key == "default.audio.sink" {
					def = metadataName(m.Value)
				}
			}
		}
	}
	slices.SortFunc(sinks, func(a, b sink) int { return cmp.Compare(a.ID, b.ID) })
	return sinks, def, nil
}

// metadataName is the name a metadata value holds: {"name": "..."}, or the
// same as a string of JSON.
func metadataName(raw json.RawMessage) string {
	var v struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &v) == nil && v.Name != "" {
		return v.Name
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && json.Unmarshal([]byte(s), &v) == nil {
		return v.Name
	}
	return ""
}

func setOutput(ctx context.Context, v map[string]any) (any, error) {
	audioLock.Lock()
	defer audioLock.Unlock()
	ctx, cancel := context.WithTimeout(ctx, audioTimeout)
	defer cancel()
	sinks, def, err := outputs(ctx)
	if err != nil {
		return nil, err
	}
	if len(sinks) == 0 {
		return nil, errors.New("there is no audio output")
	}
	i := -1
	switch {
	case v["id"] != nil:
		id := v["id"].(int64)
		if i = slices.IndexFunc(sinks, func(s sink) bool { return s.ID == id }); i < 0 {
			return nil, fmt.Errorf("there is no audio output %d", id)
		}
	case v["name"] != nil:
		name := v["name"].(string)
		if i = slices.IndexFunc(sinks, func(s sink) bool { return s.Name == name }); i < 0 {
			return nil, fmt.Errorf("there is no audio output %s", name)
		}
	default:
		now := slices.IndexFunc(sinks, func(s sink) bool { return s.Name == def })
		switch {
		case now < 0:
			i = 0
		case v["step"] == "next":
			i = (now + 1) % len(sinks)
		default:
			i = (now - 1 + len(sinks)) % len(sinks)
		}
	}
	s := sinks[i]
	var errOut bounded
	errOut.max = 4 << 10
	c := command(ctx, wpctl, "set-default", fmt.Sprint(s.ID))
	c.Stderr = &errOut
	if err := c.Run(); err != nil {
		return nil, fmt.Errorf("wpctl set-default %d: %w%s", s.ID, notInstalled(err, wpctl, "wireplumber"), said(errOut.b))
	}
	return s.value(true), nil
}
