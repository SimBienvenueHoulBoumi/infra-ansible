package rwbot

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/ghapp"
)

func fakeGitHub(t *testing.T) *ghapp.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app":
			_, _ = w.Write([]byte(`{"slug":"devzone-bot"}`))
		case "/users/simdev/installation":
			_, _ = w.Write([]byte(`{"id":1}`))
		case "/app/installations/1/access_tokens":
			_, _ = w.Write([]byte(`{"token":"ghs_x"}`))
		case "/users/devzone-bot[bot]":
			_, _ = w.Write([]byte(`{"id":7}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return &ghapp.Client{BaseURL: srv.URL, HTTP: srv.Client()}
}

func config(t *testing.T, dry bool) Config {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "cle")
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}), 0o600); err != nil {
		t.Fatal(err)
	}
	return Config{ClientID: "Iv1.a", KeyFile: keyFile, Owner: "simdev", ReportRepo: "simdev/infra-ansible", DryRun: dry, WorkDir: dir}
}

type call struct {
	args []string
	env  []string
}

// recorder simule repowarden : le passage écrit le rapport, et peut échouer.
func recorder(calls *[]call, passFails bool) Exec {
	return func(_ context.Context, env []string, _ string, args ...string) error {
		*calls = append(*calls, call{args, env})
		if args[1] == "--rapport" {
			if err := os.WriteFile(args[2], []byte("| dépôt |"), 0o600); err != nil {
				return err
			}
			if passFails {
				return errors.New("exit status 1")
			}
		}
		return nil
	}
}

func TestRunPassagePuisRapport(t *testing.T) {
	var calls []call
	cfg := config(t, true)
	var out bytes.Buffer
	if err := Run(context.Background(), cfg, fakeGitHub(t), recorder(&calls, false), &out, time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("%d appels, 2 attendus", len(calls))
	}
	if got := strings.Join(calls[0].args, " "); got != "bot --rapport "+filepath.Join(cfg.WorkDir, "rapport-bot.md")+" --dry-run" {
		t.Fatalf("passage : %s", got)
	}
	for _, want := range []string{"GH_TOKEN=ghs_x", "REPOWARDEN_BOT_NAME=devzone-bot[bot]", "REPOWARDEN_BOT_EMAIL=7+devzone-bot[bot]@users.noreply.github.com"} {
		if !slices.Contains(calls[0].env, want) {
			t.Fatalf("variable absente du passage : %s", want)
		}
	}
	if calls[1].args[1] != "rapport" || !slices.Contains(calls[1].env, "GH_REPO=simdev/infra-ansible") {
		t.Fatalf("rapport mal publié : %v", calls[1].args)
	}
	if strings.Contains(out.String(), "ghs_x") {
		t.Fatal("jeton affiché dans le journal")
	}
}

func TestRunPassageEnEchecPublieQuandMemeLeRapport(t *testing.T) {
	var calls []call
	err := Run(context.Background(), config(t, false), fakeGitHub(t), recorder(&calls, true), &bytes.Buffer{}, time.Now())
	if err == nil || len(calls) != 2 {
		t.Fatalf("échec attendu après publication du rapport (err=%v, appels=%d)", err, len(calls))
	}
	if slices.Contains(calls[0].args, "--dry-run") {
		t.Fatal("--dry-run passé alors que désactivé")
	}
}

func TestFromEnvSansValeurImplicite(t *testing.T) {
	env := map[string]string{
		"REPOWARDEN_BOT_CLIENT_ID": "Iv1.a", "REPOWARDEN_BOT_KEY_FILE": "/k", "REPOWARDEN_BOT_OWNER": "o",
		"REPOWARDEN_BOT_REPORT_REPO": "o/r", "REPOWARDEN_BOT_WORKDIR": "/w", "REPOWARDEN_BOT_DRY_RUN": "false",
	}
	if _, err := FromEnv(func(k string) string { return env[k] }); err != nil {
		t.Fatal(err)
	}
	delete(env, "REPOWARDEN_BOT_OWNER")
	if _, err := FromEnv(func(k string) string { return env[k] }); err == nil {
		t.Fatal("propriétaire manquant accepté")
	}
	env["REPOWARDEN_BOT_OWNER"] = "o"
	env["REPOWARDEN_BOT_DRY_RUN"] = ""
	if _, err := FromEnv(func(k string) string { return env[k] }); err == nil {
		t.Fatal("dry-run vide accepté")
	}
}
