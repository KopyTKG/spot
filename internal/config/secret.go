package config

import "errors"

// HasPassword reports whether the dialog asks for a password. Such a dialog is
// shown by the calling process itself, not by the daemon: what is typed then
// goes straight to the caller and leaves with it, instead of crossing a socket
// and staying in the memory of a process that lives for days.
func (c *Config) HasPassword() bool {
	for _, it := range c.Items {
		if it.Type == "password" {
			return true
		}
	}
	return false
}

// ErrPasswordWindow: the keyboard can be taken from a window while a password is
// typed into it, so that the rest goes to another program.
var ErrPasswordWindow = errors.New("window: a dialog with a password is always an overlay")

// Submits reports whether submitting the dialog does anything.
func (c *Config) Submits() bool {
	s := c.Submit
	return s.Exec != "" || s.Stdout != "" || s.Format != "" || s.Copy != "" || s.Call != ""
}
