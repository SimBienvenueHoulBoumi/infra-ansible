package verify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/config"
)

func TestAuthRequestID(t *testing.T) {
	id, err := AuthRequestID("https://z/ui/v2/login/login?authRequest=V2_123&x=1")
	if err != nil || id != "V2_123" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if _, err := AuthRequestID("https://z/ui/v2/login/login"); err == nil {
		t.Fatal("l'absence d'authRequest doit être signalée")
	}
}

func TestRoutesSignaleLesCodesInattendus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/protege" {
			w.WriteHeader(http.StatusFound)
		}
	}))
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	failures, err := Routes(context.Background(), client, []config.Route{
		{URL: srv.URL + "/protege", Code: 302},
		{URL: srv.URL + "/public", Code: 302},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(failures) != 1 {
		t.Fatalf("1 écart attendu (/public renvoie 200), obtenu %v", failures)
	}
}
