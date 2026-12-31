package daemon

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/widgetrun"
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

// StartsOnly reports whether this process only puts a widget up.
func StartsOnly() bool { return startOnly != "" }

// ToggleWidget turns off the widget of the config if it is up, and reports
// whether it was. A process that only starts widgets turns none off.
func ToggleWidget(cfgPath string) bool {
	if startOnly != "" || ofMonitor != "" {
		return false
	}
	return CloseWindow(cfgPath)
}

// WidgetFailed records why a widget that was being put up did not open (#100),
// where it can be read after: in what is said of it, and in its log.
func WidgetFailed(cfgPath, reason string, widget bool) {
	if !widget && startOnly == "" {
		return
	}
	reason = strings.TrimSpace(strings.TrimPrefix(reason, "spot: "))
	widgetrun.Say(cfgPath, widgetrun.Status{State: widgetrun.Failed, Reason: reason})
	if w, err := widgetrun.Log(cfgPath); err == nil {
		if !strings.Contains(reason, "did not open") {
			reason = cfgPath + " did not open: " + reason
		}
		fmt.Fprintf(w, "%s %s\n", time.Now().Format("2006/01/02 15:04:05"), reason)
		w.Close()
	}
}

// StartWidget puts the widget of the config up, leaving one that is up alone.
// What it says goes to its log.
func StartWidget(cfgPath string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	// Its output is its log's: not the command's that starts it, which would
	// be waited on for as long as the widget is up.
	c := exec.Command(self, cfgPath)
	c.Env = append(os.Environ(), widgetStart+"=1")
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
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
