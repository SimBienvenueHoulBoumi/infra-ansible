// Package health vérifie les adresses de la plateforme et notifie seulement les changements d'état.
//
// Pourquoi seulement les changements : une panne qui dure ne doit pas produire une notification toutes les
// 5 minutes ; on veut savoir quand ça tombe et quand ça revient.
package health

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Result est l'état d'une adresse lors d'un passage.
type Result struct {
	URL     string
	Code    int
	OK      bool
	Changed bool
}

// Checker vérifie les adresses et mémorise leur dernier état dans StateDir.
type Checker struct {
	Client   *http.Client
	StateDir string
	Notify   func(title, message string) error
}

var unsafe = regexp.MustCompile(`[^a-zA-Z0-9]+`)

// Run vérifie chaque adresse : un code de 200 à 399 est « ok » (une redirection vers la connexion prouve que le
// service et le SSO répondent).
func (c *Checker) Run(ctx context.Context, urls []string) ([]Result, error) {
	if err := os.MkdirAll(c.StateDir, 0o700); err != nil {
		return nil, err
	}
	results := make([]Result, 0, len(urls))
	for _, u := range urls {
		code := c.probe(ctx, u)
		ok := code >= 200 && code < 400
		state := map[bool]string{true: "ok", false: "ko"}[ok]
		file := filepath.Join(c.StateDir, unsafe.ReplaceAllString(u, "_"))
		previous := "ok"
		if b, err := os.ReadFile(file); err == nil {
			previous = strings.TrimSpace(string(b))
		}
		changed := state != previous
		if changed {
			msg := "Service rétabli : " + u
			if !ok {
				msg = fmt.Sprintf("Service indisponible (%d) : %s", code, u)
			}
			if err := c.Notify("devzone", msg); err != nil {
				return results, fmt.Errorf("notification : %w", err)
			}
		}
		if err := os.WriteFile(file, []byte(state), 0o600); err != nil {
			return results, err
		}
		results = append(results, Result{URL: u, Code: code, OK: ok, Changed: changed})
	}
	return results, nil
}

// probe renvoie le code HTTP, ou 0 si l'adresse ne répond pas.
func (c *Checker) probe(ctx context.Context, url string) int {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return 0
	}
	resp.Body.Close()
	return resp.StatusCode
}
