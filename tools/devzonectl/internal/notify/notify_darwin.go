package notify

import (
	"os/exec"
	"strconv"
)

func send(title, message string) error {
	script := "display notification " + strconv.Quote(message) + " with title " + strconv.Quote(title)
	return exec.Command("/usr/bin/osascript", "-e", script).Run()
}
