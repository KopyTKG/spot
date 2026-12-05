package system

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// clipboard: set it to one line of text, or read the text on it. Through
// wl-copy and wl-paste, the text on their input and output, never in their
// arguments. What is on the clipboard is never part of an error.
//
// Writing is one line only, as action.Text is, on purpose: a line with a
// newline at its end, pasted into a terminal, runs at once. The trap, said at
// approval, is that even one line can be a command you later paste and run.
// Reading is dangerous: passwords pass through the clipboard.
func init() {
	action.Register(action.Spec{
		Do: "clipboard.write", Kind: "clipboard", Grant: "write", Params: []action.Param{
			{Name: "text", Type: action.Text, About: "one line of text"},
		},
		About: "put one line of text on the clipboard",
	}, func(ctx context.Context, c action.Checked) (any, error) {
		return nil, clipboardWrite(ctx, c.Values["text"].(string))
	})
	action.Register(action.Spec{
		Do: "clipboard.read", Kind: "clipboard", Grant: "read", Read: true,
		Dangerous: "reads what you copy: passwords pass through the clipboard",
		About:     "the text on the clipboard",
	}, func(ctx context.Context, _ action.Checked) (any, error) {
		return clipboardRead(ctx)
	})
}

// clipboardMax is the most text read from the clipboard.
const clipboardMax = 64 << 10

// passwordHint is the type a password manager offers beside what it copies.
const passwordHint = "x-kde-passwordManagerHint"

const clipboardTimeout = 5 * time.Second

func clipboardWrite(ctx context.Context, text string) error {
	ctx, cancel := context.WithTimeout(ctx, clipboardTimeout)
	defer cancel()
	// wl-copy stays to serve the text after it returns: nothing of its
	// output is held, or waiting would wait for it.
	c := command(ctx, wlCopy, "--type", "text/plain;charset=utf-8")
	c.Stdin = strings.NewReader(text)
	if err := c.Run(); err != nil {
		return errors.New("wl-copy: " + notInstalled(err, wlCopy, "wl-clipboard").Error())
	}
	return nil
}

func clipboardRead(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, clipboardTimeout)
	defer cancel()
	// A password manager marks what it copies (KeePassXC, KDE's): that is
	// never given.
	types := bounded{max: 16 << 10}
	c := command(ctx, wlPaste, "--list-types")
	c.Stdout = &types
	if err := c.Run(); err != nil {
		if missing(err) {
			return "", notInstalled(err, wlPaste, "wl-clipboard")
		}
		return "", errors.New("wl-paste: there is no text on the clipboard")
	}
	for _, t := range strings.Split(string(types.b), "\n") {
		if strings.TrimSpace(t) == passwordHint {
			return "", errors.New("the clipboard holds what a password manager copied: it is not given")
		}
	}
	out := bounded{max: clipboardMax}
	c = command(ctx, wlPaste, "--no-newline", "--type", "text")
	c.Stdout = &out // its stderr is dropped: it may quote what is copied
	if err := c.Run(); err != nil {
		// Its status says nothing is copied, or no text is: both are no
		// text to give.
		if missing(err) {
			return "", notInstalled(err, wlPaste, "wl-clipboard")
		}
		return "", errors.New("wl-paste: there is no text on the clipboard")
	}
	switch {
	case out.over:
		return "", errors.New("the clipboard holds more text than a mod is given")
	case !utf8.Valid(out.b):
		return "", errors.New("the clipboard holds no text")
	}
	return string(out.b), nil
}
