package system

import (
	"context"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/notify"
)

// notify: a notification, its title always begun with the name of the mod
// that asks ("spot" for a config), so that a mod cannot speak as another or
// as spot. Through notify-send, the body escaped as spot's own are.
func init() {
	action.Register(action.Spec{
		Do: "notify.send", Kind: "notify", Grant: "send", Params: []action.Param{
			{Name: "title", Type: action.Text, About: `the title, shown after "<mod>: "`},
			{Name: "body", Type: action.Text, Optional: true, About: "the text below it"},
		},
		About: "show a notification, its title begun with the mod's name",
	}, func(ctx context.Context, c action.Checked) (any, error) {
		body, _ := c.Values["body"].(string)
		return nil, notifyAction(ctx, title(c.Asker, c.Values["title"].(string)), body)
	})
}

// notifyAction is /usr/bin/notify-send's, through internal/notify; tests see
// what it is given.
var notifyAction = notify.Action

func title(a action.Asker, t string) string { return who(a) + ": " + t }
