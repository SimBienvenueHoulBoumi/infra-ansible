// Package verify rejoue en code les vérifications de la plateforme (routes, SSO de bout en bout).
package verify

import (
	"context"
	"fmt"
	"net/http"

	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/config"
)

// Routes vérifie que chaque adresse renvoie, sans session, le code attendu
// (302 = protégée par le SSO, 200 = publique, 401 = authentification propre de l'outil).
func Routes(ctx context.Context, client *http.Client, routes []config.Route) ([]string, error) {
	var failures []string
	for _, r := range routes {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.URL, nil)
		if err != nil {
			return nil, err
		}
		code := 0
		if resp, err := client.Do(req); err == nil {
			code = resp.StatusCode
			resp.Body.Close()
		}
		if code != r.Code {
			failures = append(failures, fmt.Sprintf("%s : %d au lieu de %d", r.URL, code, r.Code))
		}
	}
	return failures, nil
}
