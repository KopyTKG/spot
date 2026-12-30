package daemon

import (
	"log"
	"os"
	"os/exec"
	"syscall"

	"gitlab.com/KopyTKG/spot/internal/config"
)

const (
	// widgetStart: put the widget up, and leave one that is up alone. Without
	// it, asking for a widget again turns it off.
	widgetStart = "SPOT_WIDGET_START"
	// widgetMonitor: this process is the widget of one more monitor, started by
	// the one that is turned off.
	widgetMonitor = "SPOT_WIDGET_MONITOR"
)

// Read once and removed: what a widget's commands run must not take itself for
// a widget being started, or nothing they ask for could be turned off.
var startOnly, ofMonitor = take(widgetStart), take(widgetMonitor)

func take(name string) string {
	v := os.Getenv(name)
	os.Unsetenv(name)
	return v
}

// ToggleWidget turns off the widget of the config if it is up, and reports
// whether it was. A process that only starts widgets turns none off.
func ToggleWidget(cfgPath string) bool {
	if startOnly != "" || ofMonitor != "" {
		return false
	}
	return CloseWindow(cfgPath)
}

// spawnSelf runs spot again for the config. It is not waited for by the caller.
func spawnSelf(cfgPath string, env string, attr *syscall.SysProcAttr) (*exec.Cmd, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	c := exec.Command(self, cfgPath)
	c.Env = append(os.Environ(), env)
	c.Stdout, c.Stderr = os.Stderr, os.Stderr
	c.SysProcAttr = attr
	return c, c.Start()
}

// startWidgets puts up the widgets of daemon.toml. Those already up stay.
func startWidgets(names []string) {
	for _, name := range names {
		c, err := spawnSelf(config.ResolveConfigPath(name), widgetStart+"=1", &syscall.SysProcAttr{Setsid: true})
		if err != nil {
			log.Printf("widgets: %s: %v", name, err)
			continue
		}
		go c.Wait()
	}
}
