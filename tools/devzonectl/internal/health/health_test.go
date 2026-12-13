package health

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNotifieSeulementLesChangementsDEtat(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer srv.Close()
	var notes []string
	c := &Checker{Client: srv.Client(), StateDir: t.TempDir(),
		Notify: func(_, m string) error { notes = append(notes, m); return nil }}
	run := func() Result {
		r, err := c.Run(context.Background(), []string{srv.URL})
		if err != nil {
			t.Fatal(err)
		}
		return r[0]
	}

	if r := run(); !r.OK || r.Changed {
		t.Fatalf("premier passage sain : ni changement ni notification attendus (%+v)", r)
	}
	status = http.StatusServiceUnavailable
	if r := run(); r.OK || !r.Changed {
		t.Fatalf("passage en panne : changement attendu (%+v)", r)
	}
	if r := run(); r.Changed {
		t.Fatal("une panne qui dure ne doit pas renotifier")
	}
	status = http.StatusFound // redirection vers la connexion : le service répond
	if r := run(); !r.OK || !r.Changed {
		t.Fatalf("retour du service : changement attendu (%+v)", r)
	}
	if len(notes) != 2 {
		t.Fatalf("2 notifications attendues (panne, retour), obtenu %d : %v", len(notes), notes)
	}
}

func TestAdresseInjoignableEstEnPanne(t *testing.T) {
	c := &Checker{Client: http.DefaultClient, StateDir: t.TempDir(), Notify: func(_, _ string) error { return nil }}
	r, err := c.Run(context.Background(), []string{"http://127.0.0.1:1/"})
	if err != nil {
		t.Fatal(err)
	}
	if r[0].OK || r[0].Code != 0 {
		t.Fatalf("adresse injoignable : panne attendue (%+v)", r[0])
	}
}
