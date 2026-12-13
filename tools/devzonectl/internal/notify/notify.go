// Package notify envoie une notification macOS.
package notify

import (
	"os/exec"
	"strconv"
)

// MacOS affiche une notification dans le centre de notifications.
func MacOS(title, message string) error {
	script := "display notification " + strconv.Quote(message) + " with title " + strconv.Quote(title)
	return exec.Command("/usr/bin/osascript", "-e", script).Run()
}
