package ui

import (
	"log"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"

	"github.com/KopyTKG/spot/internal/config"
)

// every calls f each ms while the dialog is open, but not while a submit or a
// call of it runs, nor while the tab it is on is hidden. 0 is never. A widget's
// also waits until the widget can be seen.
func (b *builder) every(ms int, f func()) {
	if ms <= 0 {
		return
	}
	page := b.building
	if b.cfg.Widget() {
		f = b.onceSeen(f)
	}
	var timer coreglib.SourceHandle
	timer = coreglib.TimeoutAdd(uint(ms), func() bool {
		if b.d.done {
			timer = 0
			return false
		}
		if !b.d.busy && (page == nil || page.shown) {
			f()
		}
		return true
	})
	b.d.hooks = append(b.d.hooks, func() {
		if timer != 0 {
			coreglib.SourceRemove(timer)
			timer = 0
		}
	})
}

// watch follows the mod's value an item shows, where the mods can tell of it as
// it changes (the daemon's can). got is given each reading off the main loop;
// what it returns is then run on it, while the dialog is open.
func (b *builder) watch(item config.Item, got func(config.ModUpdate) func()) {
	w, ok := b.mods.(config.ModWatcher)
	if !ok || item.From == "" {
		return
	}
	// Watching and its end wait on the mod (a call it is making, its start):
	// never on the drawing thread.
	quit := make(chan struct{})
	b.d.hooks = append(b.d.hooks, func() { close(quit) })
	go func() {
		updates, stop, err := w.Watch(item.From)
		if err != nil { // refresh and F5 still read it
			log.Printf("item %q: not following %s: %v", item.ID, item.From, err)
			return
		}
		defer stop()
		for {
			select {
			case <-quit:
				return
			case u := <-updates:
				show := got(u)
				coreglib.IdleAdd(func() {
					if !b.d.done {
						show()
					}
				})
			}
		}
	}()
}

// startAgain starts a backend that ended, before what it publishes is read.
// It reports whether one was started.
func startAgain(mods config.ModSource) bool {
	r, ok := mods.(config.Restarter)
	return ok && r.Again()
}

// keepRead reads a control's value when every state is read, each refresh ms,
// and, for a mod's value, as the mod gives a new one.
func (b *builder) keepRead(c *control) {
	b.refreshers = append(b.refreshers, c.refresh)
	b.every(c.item.Refresh, func() {
		// A command slower than refresh is let finish, or nothing it says would
		// ever be the newest. What the user picked for the submit stays.
		if c.reading == 0 && !c.picked {
			c.refresh()
		}
	})
	b.watch(c.item, func(u config.ModUpdate) func() {
		return func() {
			if c.changing || c.holding != nil && c.holding() {
				return // it is read again once the change is made
			}
			c.reads++ // what is being read now is older than this
			c.took(u.Result, u.Warning, u.Err)
		}
	})
}
