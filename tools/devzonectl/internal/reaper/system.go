package reaper

import (
	"bufio"
	"context"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"k8s.io/client-go/tools/clientcmd"
)

// Processes lit la table des processus.
func Processes(ctx context.Context) ([]Proc, error) {
	out, err := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=,ppid=,stat=,etime=,user=,command=").Output()
	if err != nil {
		return nil, err
	}
	return Parse(string(out)), nil
}

// ListeningPorts renvoie les ports TCP en écoute de l'utilisateur, par PID (lsof -F : lignes p<pid> et n<adresse>).
func ListeningPorts(ctx context.Context, user string) (map[int][]int, error) {
	out, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-a", "-u", user, "-Fpn").Output()
	if err != nil && len(out) == 0 {
		return map[int][]int{}, nil // lsof sort en erreur quand il n'y a aucun port : pas une panne
	}
	return parseLsof(string(out)), nil
}

func parseLsof(out string) map[int][]int {
	ports := map[int][]int{}
	pid := 0
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		l := sc.Text()
		switch {
		case strings.HasPrefix(l, "p"):
			pid, _ = strconv.Atoi(l[1:])
		case strings.HasPrefix(l, "n") && pid > 0:
			if i := strings.LastIndex(l, ":"); i >= 0 {
				if port, err := strconv.Atoi(l[i+1:]); err == nil {
					ports[pid] = append(ports[pid], port)
				}
			}
		}
	}
	return ports
}

// APIPort lit le port local de l'API dans la configuration kubectl du contexte (0 s'il est inconnu).
func APIPort(kubeContext string) int {
	raw, err := clientcmd.NewDefaultClientConfigLoadingRules().Load()
	if err != nil {
		return 0
	}
	ctx, ok := raw.Contexts[kubeContext]
	if !ok {
		return 0
	}
	cl, ok := raw.Clusters[ctx.Cluster]
	if !ok {
		return 0
	}
	u, err := url.Parse(cl.Server)
	if err != nil {
		return 0
	}
	port, _ := strconv.Atoi(u.Port())
	return port
}

// Stop arrête un processus : SIGTERM, puis SIGKILL s'il vit encore après le délai.
func Stop(pid int, grace time.Duration) error {
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return err
	}
	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) != nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return syscall.Kill(pid, syscall.SIGKILL)
}
