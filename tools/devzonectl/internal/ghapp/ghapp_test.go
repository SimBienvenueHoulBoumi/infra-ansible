package ghapp

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestParseKeyPKCS1EtPKCS8(t *testing.T) {
	k := testKey(t)
	p1 := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})
	der8, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	p8 := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der8})
	for name, data := range map[string][]byte{"pkcs1": p1, "pkcs8": p8} {
		got, err := ParseKey(data)
		if err != nil || !got.Equal(k) {
			t.Fatalf("%s : clé non relue (%v)", name, err)
		}
	}
	if _, err := ParseKey([]byte("pas une clé")); err == nil {
		t.Fatal("texte non PEM accepté")
	}
}

func TestJWTSigneEtValide(t *testing.T) {
	k := testKey(t)
	now := time.Unix(1_800_000_000, 0)
	tok, err := JWT("Iv1.abc", k, now)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("JWT en %d parties", len(parts))
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&k.PublicKey, crypto.SHA256, sum[:], sig); err != nil {
		t.Fatalf("signature invalide : %v", err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var c map[string]any
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if c["iss"] != "Iv1.abc" || int64(c["iat"].(float64)) != now.Unix()-60 || int64(c["exp"].(float64)) != now.Unix()+540 {
		t.Fatalf("revendications inattendues : %v", c)
	}
}

func TestInstall(t *testing.T) {
	k := testKey(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/app":
			_, _ = w.Write([]byte(`{"slug":"devzone-bot"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/users/simdev/installation":
			_, _ = w.Write([]byte(`{"id":42}`))
		case r.Method == http.MethodPost && r.URL.Path == "/app/installations/42/access_tokens":
			_, _ = w.Write([]byte(`{"token":"ghs_jeton"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/users/devzone-bot[bot]" && auth == "Bearer ghs_jeton":
			_, _ = w.Write([]byte(`{"id":7}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		}
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	got, err := c.Install(context.Background(), "Iv1.abc", k, "simdev", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	want := Installation{Token: "ghs_jeton", Slug: "devzone-bot", Name: "devzone-bot[bot]", Email: "7+devzone-bot[bot]@users.noreply.github.com"}
	if *got != want {
		t.Fatalf("obtenu %+v, attendu %+v", *got, want)
	}
	if _, err := c.Install(context.Background(), "Iv1.abc", k, "inconnu", time.Now()); err == nil || !strings.Contains(err.Error(), "non installée") {
		t.Fatalf("App absente non signalée : %v", err)
	}
}
