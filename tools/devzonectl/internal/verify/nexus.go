package verify

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
)

// Nexus vérifie le compte de service de la CI : il lit et publie, mais ne supprime jamais ;
// et le registre Docker (routage par chemin) sert les images par le groupe.
type Nexus struct {
	Client   *http.Client
	URL      string
	User     string
	Password string
}

// Run renvoie la liste des écarts (vide = succès).
func (n *Nexus) Run(ctx context.Context) ([]string, error) {
	const artifact = "/repository/maven-hosted/dev/devzone/verify/1.0/verify-1.0.txt"
	checks := []struct {
		desc   string
		method string
		path   string
		body   []byte
		accept string
		want   []int
	}{
		{"registre Docker (/v2/)", http.MethodGet, "/v2/", nil, "", []int{200}},
		{"image tirée par docker-group", http.MethodGet, "/v2/docker-group/library/alpine/manifests/latest", nil,
			"application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json", []int{200}},
		{"lecture par maven-group", http.MethodGet, "/repository/maven-group/junit/junit/4.13.2/junit-4.13.2.pom", nil, "", []int{200}},
		// Écriture unique : 409 (Conflict, Nexus 3.99) si l'artefact existe déjà (publié par un passage précédent),
		// ce qui prouve aussi le droit d'écriture.
		{"publication dans maven-hosted", http.MethodPut, artifact, []byte("verify"), "", []int{201, 409}},
		// Relecture : la base et le stockage des blobs sont cohérents (après une restauration, une base qui
		// référence un blob absent répond 500 : « BLOB DATA LOSS »).
		{"relecture de l'artefact publié", http.MethodGet, artifact, nil, "", []int{200}},
		{"suppression refusée", http.MethodDelete, artifact, nil, "", []int{403}},
	}
	var failures []string
	for _, c := range checks {
		req, err := http.NewRequestWithContext(ctx, c.method, n.URL+c.path, bytes.NewReader(c.body))
		if err != nil {
			return nil, err
		}
		req.SetBasicAuth(n.User, n.Password)
		if c.accept != "" {
			req.Header.Set("Accept", c.accept)
		}
		code := 0
		if resp, err := n.Client.Do(req); err == nil {
			code = resp.StatusCode
			resp.Body.Close()
		}
		if !contains(c.want, code) {
			failures = append(failures, fmt.Sprintf("nexus, %s : %d au lieu de %v", c.desc, code, c.want))
		}
	}
	return failures, nil
}

func contains(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
