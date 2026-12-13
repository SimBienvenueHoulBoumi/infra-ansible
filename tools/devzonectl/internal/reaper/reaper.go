// Package reaper repère et arrête les processus devzone morts ou bloqués.
//
// Pourquoi : chaque « minikube start » (driver qemu) ouvre un tunnel SSH vers l'API du cluster et ne ferme jamais
// l'ancien ; les tunnels orphelins s'accumulent et un « minikube start » bloqué peut tourner indéfiniment.
// Règles prudentes : seulement les processus de l'utilisateur ; rien pendant un démarrage normal ; un tunnel n'est
// fermé que si un autre porte bien le port actuel de l'API.
package reaper

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Proc est un processus lu dans « ps -axo pid=,ppid=,stat=,etime=,user=,command= ».
type Proc struct {
	PID, PPID int
	Stat      string
	Age       time.Duration
	User      string
	Command   string
}

// Action décrit un processus à arrêter et pourquoi.
type Action struct {
	PID    int
	Reason string
}

// Report est le résultat de l'analyse : processus à arrêter et zombies à signaler.
type Report struct {
	Kill    []Action
	Zombies []Proc
}

// Rules paramètre l'analyse (valeurs venues de l'inventaire Ansible).
type Rules struct {
	User          string        // propriétaire des processus surveillés
	Profile       string        // profil minikube
	MaxStartAge   time.Duration // au-delà, un « minikube start » est considéré bloqué
	TunnelGrace   time.Duration // âge minimal d'un tunnel avant de pouvoir le fermer
	APIPort       int           // port local de l'API (kubeconfig)
	ListeningPort map[int][]int // ports en écoute par PID
}

// Parse lit la sortie de ps.
func Parse(out string) []Proc {
	var procs []Proc
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 6 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		age, err3 := ParseEtime(f[3])
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		procs = append(procs, Proc{PID: pid, PPID: ppid, Stat: f[2], Age: age, User: f[4], Command: strings.Join(f[5:], " ")})
	}
	return procs
}

// ParseEtime lit la durée de ps (« [[jj-]hh:]mm:ss »).
func ParseEtime(s string) (time.Duration, error) {
	days := 0
	if i := strings.Index(s, "-"); i >= 0 {
		d, err := strconv.Atoi(s[:i])
		if err != nil {
			return 0, err
		}
		days, s = d, s[i+1:]
	}
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, fmt.Errorf("durée ps illisible : %q", s)
	}
	total := 0
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return 0, err
		}
		total = total*60 + n
	}
	return time.Duration(days)*24*time.Hour + time.Duration(total)*time.Second, nil
}

func isStart(p Proc, profile string) bool {
	return strings.Contains(p.Command, "minikube start") && strings.Contains(p.Command, "-p "+profile)
}

// isTunnel reconnaît un tunnel SSH de minikube (ssh -N vers docker@localhost), orphelin (parent 1).
func isTunnel(p Proc) bool {
	return p.PPID == 1 && strings.Contains(p.Command, "ssh ") && strings.Contains(p.Command, "docker@") &&
		strings.Contains(p.Command, " -N")
}

// Analyze décide quoi arrêter. Ne modifie rien.
func Analyze(procs []Proc, r Rules) Report {
	var rep Report
	starting := false
	for _, p := range procs {
		if p.User != r.User {
			continue
		}
		if strings.Contains(p.Stat, "Z") {
			rep.Zombies = append(rep.Zombies, p)
			continue
		}
		if isStart(p, r.Profile) {
			if p.Age > r.MaxStartAge {
				rep.Kill = append(rep.Kill, Action{p.PID, fmt.Sprintf("minikube start bloqué depuis %s", p.Age)})
			} else {
				starting = true
			}
		}
	}
	if starting || r.APIPort == 0 {
		return rep // démarrage en cours ou port de l'API inconnu : les tunnels ne sont pas touchés
	}
	var tunnels []Proc
	apiHeld := false
	for _, p := range procs {
		if p.User == r.User && isTunnel(p) && !strings.Contains(p.Stat, "Z") {
			tunnels = append(tunnels, p)
			for _, port := range r.ListeningPort[p.PID] {
				if port == r.APIPort {
					apiHeld = true
				}
			}
		}
	}
	if !apiHeld {
		return rep // aucun tunnel ne porte l'API : on ne ferme rien, au risque de couper le seul accès
	}
	for _, p := range tunnels {
		holds := false
		for _, port := range r.ListeningPort[p.PID] {
			if port == r.APIPort {
				holds = true
			}
		}
		if !holds && p.Age > r.TunnelGrace {
			rep.Kill = append(rep.Kill, Action{p.PID, fmt.Sprintf("tunnel SSH minikube orphelin (ports %v, API sur %d)",
				r.ListeningPort[p.PID], r.APIPort)})
		}
	}
	return rep
}
