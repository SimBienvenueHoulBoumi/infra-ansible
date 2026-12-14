package notify

import "os/exec"

func send(title, message string) error {
	bin, err := exec.LookPath("notify-send")
	if err != nil {
		return nil // pas de bureau : rien à notifier
	}
	return exec.Command(bin, "--app-name=devzone", title, message).Run()
}
