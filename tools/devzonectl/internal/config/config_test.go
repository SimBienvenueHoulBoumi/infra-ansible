package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, s string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "c.yaml")
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const valid = `
kubeContext: devzone
caFile: /tmp/ca.crt
stateDir: /tmp/state
health: {urls: [https://a]}
backup:
  dir: /tmp/b
  keep: 7
  databases: [{namespace: z, cluster: z-db, database: z, owner: z, name: z-db}]
  volumes: [{namespace: n, selector: app=n, container: n, path: /d, name: n-data}]
`

func TestLoadValide(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := c.FindDatabase("z-db"); !ok || d.Cluster != "z-db" {
		t.Fatalf("base introuvable : %+v", d)
	}
	if _, ok := c.FindVolume("absent"); ok {
		t.Fatal("un volume absent ne doit pas être trouvé")
	}
}

func TestLoadRefuseLesChampsInconnus(t *testing.T) {
	if _, err := Load(write(t, valid+"inconnu: 1\n")); err == nil {
		t.Fatal("un champ inconnu (faute de frappe) doit être refusé")
	}
}

func TestLoadRefuseLesNomsEnDouble(t *testing.T) {
	bad := strings.Replace(valid, "name: n-data", "name: z-db", 1)
	if _, err := Load(write(t, bad)); err == nil || !strings.Contains(err.Error(), "double") {
		t.Fatalf("un nom en double doit être refusé : %v", err)
	}
}

func TestLoadExigeLesChampsObligatoires(t *testing.T) {
	if _, err := Load(write(t, "backup: {keep: 0}\n")); err == nil {
		t.Fatal("contexte, CA et rétention manquants doivent être signalés")
	}
}
