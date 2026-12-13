package reaper

import (
	"testing"
	"time"
)

const ps = `52814     1 R       03:22:33 simbie qemu-system-aarch64 -M virt
53238     1 Ss      03:21:48 simbie /usr/bin/ssh -F /dev/null -o X docker@localhost -p 62138 -N
96440     1 Ss         05:40 simbie /usr/bin/ssh -F /dev/null -o X docker@localhost -p 62138 -N
99823     1 Ss         01:13 simbie /usr/bin/ssh -F /dev/null -o X docker@localhost -p 62138 -N
 4242     1 Ss         09:00 autre  /usr/bin/ssh -F /dev/null -o X docker@localhost -p 62138 -N
 7777   300 Z          00:10 simbie (defunct)
`

func rules() Rules {
	return Rules{User: "simbie", Profile: "devzone", MaxStartAge: 20 * time.Minute, TunnelGrace: 5 * time.Minute,
		APIPort: 64011, ListeningPort: map[int][]int{53238: {62160}, 96440: {64011}, 4242: {1}}}
}

func pids(a []Action) map[int]bool {
	m := map[int]bool{}
	for _, x := range a {
		m[x.PID] = true
	}
	return m
}

func TestParseEtime(t *testing.T) {
	for in, want := range map[string]time.Duration{"01:13": 73 * time.Second, "03:21:48": 3*time.Hour + 21*time.Minute + 48*time.Second,
		"2-00:00:01": 48*time.Hour + time.Second} {
		if got, err := ParseEtime(in); err != nil || got != want {
			t.Errorf("%s : %v %v", in, got, err)
		}
	}
}

func TestFermeSeulementLesTunnelsOrphelinsAnciens(t *testing.T) {
	rep := Analyze(Parse(ps), rules())
	k := pids(rep.Kill)
	if !k[53238] {
		t.Error("le vieux tunnel 53238 (port 62160) doit être fermé")
	}
	if k[96440] {
		t.Error("le tunnel qui porte l'API ne doit jamais être fermé")
	}
	if k[99823] {
		t.Error("un tunnel récent (délai de grâce) ne doit pas être fermé")
	}
	if k[4242] {
		t.Error("les processus d'un autre utilisateur ne sont jamais touchés")
	}
	if len(rep.Zombies) != 1 || rep.Zombies[0].PID != 7777 {
		t.Errorf("zombie 7777 à signaler, obtenu %v", rep.Zombies)
	}
}

func TestRienPendantUnDemarrageNormal(t *testing.T) {
	out := ps + "95615     1 S          06:19 simbie /opt/homebrew/bin/minikube start -p devzone\n"
	if rep := Analyze(Parse(out), rules()); len(rep.Kill) != 0 {
		t.Fatalf("aucune action pendant un démarrage, obtenu %v", rep.Kill)
	}
}

func TestArreteUnDemarrageBloque(t *testing.T) {
	out := "95615     1 S       45:00 simbie /opt/homebrew/bin/minikube start -p devzone\n"
	if k := pids(Analyze(Parse(out), rules()).Kill); !k[95615] {
		t.Fatal("un minikube start de 45 min doit être arrêté")
	}
}

func TestRienSiAucunTunnelNePorteLAPI(t *testing.T) {
	r := rules()
	r.APIPort = 9999
	if rep := Analyze(Parse(ps), r); len(rep.Kill) != 0 {
		t.Fatalf("sans tunnel sur l'API, aucun tunnel ne doit être fermé : %v", rep.Kill)
	}
}

func TestParseLsof(t *testing.T) {
	got := parseLsof("p53238\nn127.0.0.1:62160\nn[::1]:62160\np96440\nn127.0.0.1:64011\n")
	if len(got[53238]) != 2 || got[53238][0] != 62160 || got[96440][0] != 64011 {
		t.Fatalf("ports mal lus : %v", got)
	}
}
