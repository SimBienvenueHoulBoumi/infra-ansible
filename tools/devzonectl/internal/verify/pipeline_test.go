package verify

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fauxGitLab simule GitLab et Nexus : projet absent au départ, pipeline au statut donné, artefact publié si succès.
func fauxGitLab(t *testing.T, final string) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var calls []string
	created, polls := false, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		if strings.HasPrefix(r.URL.Path, "/api/v4") && r.Header.Get("PRIVATE-TOKEN") != "jeton" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p := r.URL.EscapedPath()
		switch {
		case r.Method == http.MethodGet && p == "/api/v4/projects/deployments%2Fdevzone-verify":
			if !created {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(`{"id":7}`))
		case r.Method == http.MethodGet && p == "/api/v4/groups/deployments":
			_, _ = w.Write([]byte(`{"id":3}`))
		case r.Method == http.MethodPost && p == "/api/v4/projects":
			created = true
			_, _ = w.Write([]byte(`{"id":7}`))
		case r.Method == http.MethodGet && strings.Contains(p, "/repository/files/"):
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPost && strings.Contains(p, "/repository/files/"):
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodPost && p == "/api/v4/projects/7/pipeline":
			_, _ = w.Write([]byte(`{"id":42}`))
		case p == "/api/v4/projects/7/pipelines/42":
			polls++
			status := "running"
			if polls > 1 {
				status = final
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"status": status})
		case p == "/api/v4/projects/7/pipelines/42/jobs":
			_, _ = w.Write([]byte(`[{"id":9,"status":"failed"}]`))
		case p == "/api/v4/projects/7/jobs/9/trace":
			_, _ = w.Write([]byte("étape 1\ncurl: (60) SSL certificate problem"))
		case p == "/repository/maven-hosted/dev/devzone/pipeline/42/pipeline-42.txt":
			if u, pw, _ := r.BasicAuth(); u != "ci" || pw != "mdp" || final != "success" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	return srv, &calls
}

func newPipeline(srv *httptest.Server) *Pipeline {
	return &Pipeline{Client: srv.Client(), GitLabURL: srv.URL, Token: "jeton", Group: "deployments", Project: "devzone-verify",
		CIConfig: "verify:\n  script: [true]\n", NexusURL: srv.URL, NexusUser: "ci", NexusPass: "mdp",
		ArtifactFn: func(id int) string {
			return strings.NewReplacer("{id}", itoa(id)).Replace("/repository/maven-hosted/dev/devzone/pipeline/{id}/pipeline-{id}.txt")
		},
		Timeout: time.Second, Poll: time.Millisecond}
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func TestPipelineReussi(t *testing.T) {
	srv, calls := fauxGitLab(t, "success")
	defer srv.Close()
	f, err := newPipeline(srv).Run(context.Background())
	if err != nil || len(f) != 0 {
		t.Fatalf("aucun écart attendu : %v %v", f, err)
	}
	joined := strings.Join(*calls, "\n")
	for _, want := range []string{"POST /api/v4/projects", "POST /api/v4/projects/7/repository/files/.gitlab-ci.yml", "POST /api/v4/projects/7/pipeline"} {
		if !strings.Contains(joined, want) {
			t.Errorf("appel attendu %q dans :\n%s", want, joined)
		}
	}
}

func TestPipelineEnEchecRemonteLeJournal(t *testing.T) {
	srv, _ := fauxGitLab(t, "failed")
	defer srv.Close()
	f, err := newPipeline(srv).Run(context.Background())
	if err != nil || len(f) != 1 || !strings.Contains(f[0], "SSL certificate problem") {
		t.Fatalf("écart avec la fin du journal attendu : %v %v", f, err)
	}
}

func TestDecodeBase64(t *testing.T) {
	if s, err := decodeBase64(base64.StdEncoding.EncodeToString([]byte("abc"))); err != nil || s != "abc" {
		t.Fatal(s, err)
	}
}
