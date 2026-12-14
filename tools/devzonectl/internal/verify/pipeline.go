package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Pipeline vérifie la chaîne CI de bout en bout : un vrai pipeline GitLab, exécuté par le runner de la plateforme,
// lit une dépendance via Nexus et y publie un artefact ; l'artefact est ensuite relu dans Nexus.
type Pipeline struct {
	Client     *http.Client
	GitLabURL  string
	Token      string // jeton d'API GitLab (admin)
	Group      string // groupe du projet de test
	Project    string // chemin du projet de test
	CIConfig   string // contenu du .gitlab-ci.yml de test
	NexusURL   string
	NexusUser  string
	NexusPass  string
	ArtifactFn func(pipelineID int) string // chemin Nexus de l'artefact publié par le pipeline
	Timeout    time.Duration
	Poll       time.Duration
}

// Run renvoie la liste des écarts (vide = succès).
func (p *Pipeline) Run(ctx context.Context) ([]string, error) {
	projectID, err := p.ensureProject(ctx)
	if err != nil {
		return nil, err
	}
	if err := p.ensureCIConfig(ctx, projectID); err != nil {
		return nil, err
	}
	var pl struct {
		ID int `json:"id"`
	}
	if err := p.gitlab(ctx, http.MethodPost, fmt.Sprintf("/projects/%d/pipeline", projectID), map[string]string{"ref": "main"}, &pl); err != nil {
		return nil, fmt.Errorf("lancement du pipeline : %w", err)
	}
	status, err := p.wait(ctx, projectID, pl.ID)
	if err != nil {
		return nil, err
	}
	if status != "success" {
		return []string{fmt.Sprintf("pipeline %d : %s (%s)", pl.ID, status, p.failedJobLog(ctx, projectID, pl.ID))}, nil
	}
	if code := p.nexusGet(ctx, p.ArtifactFn(pl.ID)); code != http.StatusOK {
		return []string{fmt.Sprintf("pipeline %d : artefact absent de Nexus (HTTP %d)", pl.ID, code)}, nil
	}
	return nil, nil
}

func (p *Pipeline) ensureProject(ctx context.Context) (int, error) {
	var proj struct {
		ID int `json:"id"`
	}
	path := url.PathEscape(p.Group + "/" + p.Project)
	err := p.gitlab(ctx, http.MethodGet, "/projects/"+path, nil, &proj)
	if err == nil {
		return proj.ID, nil
	}
	if !errors.Is(err, errNotFound) {
		return 0, err
	}
	var group struct {
		ID int `json:"id"`
	}
	if err := p.gitlab(ctx, http.MethodGet, "/groups/"+url.PathEscape(p.Group), nil, &group); err != nil {
		return 0, fmt.Errorf("groupe %s : %w", p.Group, err)
	}
	body := map[string]any{"name": p.Project, "path": p.Project, "namespace_id": group.ID,
		"initialize_with_readme": true, "visibility": "private", "default_branch": "main"}
	if err := p.gitlab(ctx, http.MethodPost, "/projects", body, &proj); err != nil {
		return 0, fmt.Errorf("création du projet de test : %w", err)
	}
	return proj.ID, nil
}

// ensureCIConfig écrit le .gitlab-ci.yml de test s'il manque ou diffère.
func (p *Pipeline) ensureCIConfig(ctx context.Context, projectID int) error {
	file := fmt.Sprintf("/projects/%d/repository/files/%s", projectID, url.PathEscape(".gitlab-ci.yml"))
	var cur struct {
		Content string `json:"content"`
	}
	err := p.gitlab(ctx, http.MethodGet, file+"?ref=main", nil, &cur)
	method := http.MethodPut
	switch {
	case errors.Is(err, errNotFound):
		method = http.MethodPost
	case err != nil:
		return err
	default:
		if decoded, derr := decodeBase64(cur.Content); derr == nil && decoded == p.CIConfig {
			return nil
		}
	}
	body := map[string]string{"branch": "main", "content": p.CIConfig,
		"commit_message": "ci: pipeline de vérification de la plateforme (devzonectl verify pipeline)"}
	return p.gitlab(ctx, method, file, body, nil)
}

func (p *Pipeline) wait(ctx context.Context, projectID, pipelineID int) (string, error) {
	deadline := time.Now().Add(p.Timeout)
	for {
		var pl struct {
			Status string `json:"status"`
		}
		if err := p.gitlab(ctx, http.MethodGet, fmt.Sprintf("/projects/%d/pipelines/%d", projectID, pipelineID), nil, &pl); err != nil {
			return "", err
		}
		switch pl.Status {
		case "success", "failed", "canceled", "skipped":
			return pl.Status, nil
		}
		if time.Now().After(deadline) {
			return "délai dépassé (" + pl.Status + ")", nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(p.Poll):
		}
	}
}

// failedJobLog renvoie la fin du journal du premier job en échec (diagnostic).
func (p *Pipeline) failedJobLog(ctx context.Context, projectID, pipelineID int) string {
	var jobs []struct {
		ID     int    `json:"id"`
		Status string `json:"status"`
	}
	if err := p.gitlab(ctx, http.MethodGet, fmt.Sprintf("/projects/%d/pipelines/%d/jobs", projectID, pipelineID), nil, &jobs); err != nil {
		return "jobs illisibles"
	}
	for _, j := range jobs {
		if j.Status != "failed" {
			continue
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v4/projects/%d/jobs/%d/trace", p.GitLabURL, projectID, j.ID), nil)
		req.Header.Set("PRIVATE-TOKEN", p.Token)
		resp, err := p.Client.Do(req)
		if err != nil {
			return err.Error()
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) > 5 {
			lines = lines[len(lines)-5:]
		}
		return "fin du journal du job : " + strings.Join(lines, " | ")
	}
	return "aucun job en échec trouvé"
}

func (p *Pipeline) nexusGet(ctx context.Context, path string) int {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.NexusURL+path, nil)
	if err != nil {
		return 0
	}
	req.SetBasicAuth(p.NexusUser, p.NexusPass)
	resp, err := p.Client.Do(req)
	if err != nil {
		return 0
	}
	resp.Body.Close()
	return resp.StatusCode
}

var errNotFound = errors.New("introuvable")

func (p *Pipeline) gitlab(ctx context.Context, method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.GitLabURL+"/api/v4"+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("PRIVATE-TOKEN", p.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusNotFound {
		return errNotFound
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("GitLab %s %s : HTTP %d %s", method, path, resp.StatusCode, strings.TrimSpace(string(b[:min(len(b), 200)])))
	}
	if out != nil && len(b) > 0 {
		return json.Unmarshal(b, out)
	}
	return nil
}
