package verify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// fauxNexus reproduit le comportement attendu : tout autorisé au compte CI, sauf la suppression.
func fauxNexus(t *testing.T, deleteCode int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "ci" || p != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method {
		case http.MethodPut:
			w.WriteHeader(http.StatusCreated)
		case http.MethodDelete:
			w.WriteHeader(deleteCode)
		}
	}))
}

func TestNexusConformeSansEcart(t *testing.T) {
	srv := fauxNexus(t, http.StatusForbidden)
	defer srv.Close()
	f, err := (&Nexus{Client: srv.Client(), URL: srv.URL, User: "ci", Password: "secret"}).Run(context.Background())
	if err != nil || len(f) != 0 {
		t.Fatalf("aucun écart attendu : %v %v", f, err)
	}
}

func TestNexusSignaleUneSuppressionAutorisee(t *testing.T) {
	srv := fauxNexus(t, http.StatusNoContent)
	defer srv.Close()
	f, _ := (&Nexus{Client: srv.Client(), URL: srv.URL, User: "ci", Password: "secret"}).Run(context.Background())
	if len(f) != 1 {
		t.Fatalf("une suppression acceptée doit être un écart : %v", f)
	}
}

func TestNexusSignaleDeMauvaisIdentifiants(t *testing.T) {
	srv := fauxNexus(t, http.StatusForbidden)
	defer srv.Close()
	f, _ := (&Nexus{Client: srv.Client(), URL: srv.URL, User: "ci", Password: "faux"}).Run(context.Background())
	if len(f) != 6 {
		t.Fatalf("6 écarts attendus avec de mauvais identifiants, obtenu %d", len(f))
	}
}
