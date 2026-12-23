package config

import "testing"

func TestMenuEntryValue(t *testing.T) {
	entry := func(keys string) error {
		_, err := ParseConfig([]byte("[[page.main.entry]]\nlabel='Wi-Fi'\n"+keys), noEnv)
		return err
	}
	for _, good := range []string{
		"page='main'\nvalue_run='nmcli -t -f NAME c show --active'\n",
		"exec='true'\nvalue_from='net.wifi'\n",
	} {
		if err := entry(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	for _, bad := range []string{
		"exec='true'\nvalue_run='x'\nvalue_from='net.wifi'\n",
		"state='echo on'\non_change='true'\nvalue_run='x'\n",
		"exec='true'\nvalue_from='wifi'\n",
		"value_run='x'\n", // and nothing to do
	} {
		if err := entry(bad); err == nil {
			t.Errorf("%q parses", bad)
		}
	}
}
