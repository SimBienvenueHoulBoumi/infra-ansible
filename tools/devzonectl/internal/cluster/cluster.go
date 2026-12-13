// Package cluster démarre le cluster minikube seulement s'il est arrêté.
//
// Pourquoi : « minikube start » sur un cluster qui tourne déjà (driver qemu) reconfigure le nœud et change le
// port de l'API ; Traefik et le port-forward sont coupés pendant ce temps. Le démarrage automatique ne doit
// donc agir que sur un cluster arrêté.
package cluster

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Status est la sortie JSON de « minikube status -o json ».
type Status struct {
	Host      string `json:"Host"`
	Kubelet   string `json:"Kubelet"`
	APIServer string `json:"APIServer"`
}

// Running indique si les trois composants tournent.
func (s Status) Running() bool {
	return s.Host == "Running" && s.Kubelet == "Running" && s.APIServer == "Running"
}

// Command lance une commande et renvoie sa sortie standard ; l'erreur est ignorée par Status
// (minikube status sort en erreur quand le cluster est arrêté, mais écrit quand même son JSON).
type Command func(ctx context.Context, name string, args ...string) ([]byte, error)

// Up démarre le cluster s'il n'est pas complètement démarré. Renvoie true s'il l'a démarré.
func Up(ctx context.Context, minikube, profile string, status Command, start func(context.Context) error) (bool, error) {
	out, _ := status(ctx, minikube, "status", "-p", profile, "-o", "json")
	var s Status
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &s); err == nil && s.Running() {
		return false, nil
	}
	if err := start(ctx); err != nil {
		return false, fmt.Errorf("minikube start -p %s : %w", profile, err)
	}
	return true, nil
}
