package cluster

import (
	"context"
	"errors"
	"testing"
)

func statusOf(out string, err error) Command {
	return func(context.Context, string, ...string) ([]byte, error) { return []byte(out), err }
}

func TestUpNeRedemarrePasUnClusterEnMarche(t *testing.T) {
	started := false
	did, err := Up(context.Background(), "minikube", "devzone",
		statusOf(`{"Name":"devzone","Host":"Running","Kubelet":"Running","APIServer":"Running"}`, nil),
		func(context.Context) error { started = true; return nil })
	if err != nil || did || started {
		t.Fatalf("aucun démarrage attendu : %v %v %v", did, started, err)
	}
}

func TestUpDemarreUnClusterArrete(t *testing.T) {
	started := false
	did, err := Up(context.Background(), "minikube", "devzone",
		statusOf(`{"Name":"devzone","Host":"Stopped","Kubelet":"Stopped","APIServer":"Stopped"}`, errors.New("exit status 7")),
		func(context.Context) error { started = true; return nil })
	if err != nil || !did || !started {
		t.Fatalf("démarrage attendu : %v %v %v", did, started, err)
	}
}

func TestUpDemarreSiLeStatutEstIlisible(t *testing.T) {
	started := false
	did, _ := Up(context.Background(), "minikube", "devzone", statusOf("profil introuvable", errors.New("exit 85")),
		func(context.Context) error { started = true; return nil })
	if !did || !started {
		t.Fatal("démarrage attendu quand le statut est illisible")
	}
}

func TestUpDemarreSiLAPINeRepondPas(t *testing.T) {
	started := false
	Up(context.Background(), "minikube", "devzone",
		statusOf(`{"Host":"Running","Kubelet":"Running","APIServer":"Stopped"}`, nil),
		func(context.Context) error { started = true; return nil })
	if !started {
		t.Fatal("démarrage attendu quand l'API est arrêtée")
	}
}
