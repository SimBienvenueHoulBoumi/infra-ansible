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
)

// SSO rejoue une connexion navigateur complète (oauth2-proxy → Zitadel → oauth2-proxy) par l'API Zitadel :
//   - le compte admin doit ouvrir toutes les adresses protégées avec une seule connexion ;
//   - un compte de test sans aucun rôle doit être connecté mais refusé (403) partout.
//
// Le jeton d'amorçage reçoit temporairement IAM_LOGIN_CLIENT (finalisation des demandes de connexion) ; ses rôles
// d'origine et le compte de test sont toujours rétablis ou supprimés, même en cas d'échec.
type SSO struct {
	NewClient     func(jar http.CookieJar) *http.Client
	NewJar        func() http.CookieJar
	ZitadelURL    string
	PAT           string
	StartURL      string
	UserinfoURL   string
	ProtectedURLs []string
	// IdentityChecks : services qui doivent reconnaître l'utilisateur connecté à Zitadel (connexion unique réelle,
	// pas seulement une page accessible) ; la réponse doit contenir son identifiant Zitadel.
	IdentityChecks []IdentityCheck
	AdminLogin     string
	AdminPassword  string
}

// Run exécute le scénario et renvoie la liste des écarts (vide = succès).
func (s *SSO) Run(ctx context.Context) (failures []string, err error) {
	api := s.NewClient(nil)
	me, err := s.call(ctx, api, http.MethodGet, "/auth/v1/users/me", nil)
	if err != nil {
		return nil, err
	}
	pat := me["user"].(map[string]any)["id"].(string)
	roles, err := s.memberRoles(ctx, api, pat)
	if err != nil {
		return nil, err
	}
	if _, err := s.call(ctx, api, http.MethodPut, "/admin/v1/members/"+pat,
		map[string]any{"roles": append(append([]string{}, roles...), "IAM_LOGIN_CLIENT")}); err != nil {
		return nil, err
	}
	defer func() {
		if _, rerr := s.call(ctx, api, http.MethodPut, "/admin/v1/members/"+pat, map[string]any{"roles": roles}); rerr != nil {
			err = errors.Join(err, fmt.Errorf("rétablissement des rôles du jeton : %w", rerr))
		}
	}()

	// 1. Admin : une connexion, toutes les adresses protégées ouvertes.
	admin, err := s.login(ctx, api, s.AdminLogin, s.AdminPassword)
	if err != nil {
		return nil, fmt.Errorf("connexion admin : %w", err)
	}
	if groups, gerr := s.groups(ctx, admin); gerr != nil || len(groups) == 0 {
		failures = append(failures, fmt.Sprintf("admin : aucun groupe dans le jeton (%v)", gerr))
	}
	for _, u := range s.ProtectedURLs {
		if code := status(ctx, admin, u); code != http.StatusOK {
			failures = append(failures, fmt.Sprintf("admin : %s → %d au lieu de 200", u, code))
		}
	}
	if len(s.IdentityChecks) > 0 {
		adminID, ierr := s.userID(ctx, api, s.AdminLogin)
		if ierr != nil {
			return failures, fmt.Errorf("identifiant Zitadel de l'admin : %w", ierr)
		}
		for _, c := range s.IdentityChecks {
			if body, code := fetch(ctx, admin, c); code/100 != 2 || !strings.Contains(body, adminID) {
				failures = append(failures, fmt.Sprintf("admin : %s ne reconnaît pas l'utilisateur connecté (HTTP %d)", c.Name, code))
			}
		}
	}

	// 2. Compte sans rôle : connecté mais refusé partout.
	const user, password = "devzonectl-verify-sans-role", "Verify-Sans-Role-9!"
	created, err := s.call(ctx, api, http.MethodPost, "/v2/users/human", map[string]any{
		"username": user, "profile": map[string]any{"givenName": "Verify", "familyName": "SansRole"},
		"email":    map[string]any{"email": "verify@devzone.localhost", "isVerified": true},
		"password": map[string]any{"password": password, "changeRequired": false},
	})
	if err != nil {
		return failures, fmt.Errorf("création du compte de test : %w", err)
	}
	defer func() {
		if _, derr := s.call(ctx, api, http.MethodDelete, "/v2/users/"+created["userId"].(string), nil); derr != nil {
			err = errors.Join(err, fmt.Errorf("suppression du compte de test : %w", derr))
		}
	}()
	tester, err := s.login(ctx, api, user, password)
	if err != nil {
		return failures, fmt.Errorf("connexion du compte de test : %w", err)
	}
	for _, u := range s.ProtectedURLs {
		if code := status(ctx, tester, u); code != http.StatusForbidden {
			failures = append(failures, fmt.Sprintf("sans rôle : %s → %d au lieu de 403", u, code))
		}
	}
	return failures, nil
}

// login simule le parcours du navigateur et renvoie un client portant la session oauth2-proxy.
func (s *SSO) login(ctx context.Context, api *http.Client, login, password string) (*http.Client, error) {
	browser := s.NewClient(s.NewJar())
	loc, err := redirect(ctx, browser, s.StartURL)
	if err != nil || !strings.HasPrefix(loc, s.ZitadelURL) {
		return nil, fmt.Errorf("redirection vers Zitadel attendue, obtenu %q (%v)", loc, err)
	}
	loc, err = redirect(ctx, browser, loc)
	if err != nil {
		return nil, err
	}
	authRequest, err := AuthRequestID(loc)
	if err != nil {
		return nil, err
	}
	session, err := s.call(ctx, api, http.MethodPost, "/v2/sessions", map[string]any{"checks": map[string]any{
		"user": map[string]any{"loginName": login}, "password": map[string]any{"password": password}}})
	if err != nil {
		return nil, err
	}
	done, err := s.call(ctx, api, http.MethodPost, "/v2/oidc/auth_requests/"+authRequest, map[string]any{
		"session": map[string]any{"sessionId": session["sessionId"], "sessionToken": session["sessionToken"]}})
	if err != nil {
		return nil, err
	}
	if _, err := redirect(ctx, browser, done["callbackUrl"].(string)); err != nil {
		return nil, fmt.Errorf("retour vers oauth2-proxy : %w", err)
	}
	return browser, nil
}

// AuthRequestID extrait l'identifiant de demande de connexion de l'adresse de la page de connexion Zitadel.
func AuthRequestID(loginURL string) (string, error) {
	u, err := url.Parse(loginURL)
	if err != nil {
		return "", err
	}
	id := u.Query().Get("authRequest")
	if id == "" {
		return "", fmt.Errorf("authRequest absent de %q", loginURL)
	}
	return id, nil
}

func (s *SSO) groups(ctx context.Context, c *http.Client) ([]string, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.UserinfoURL, nil)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var info struct {
		Groups []string `json:"groups"`
	}
	return info.Groups, json.NewDecoder(resp.Body).Decode(&info)
}

func (s *SSO) memberRoles(ctx context.Context, api *http.Client, userID string) ([]string, error) {
	res, err := s.call(ctx, api, http.MethodPost, "/admin/v1/members/_search", map[string]any{})
	if err != nil {
		return nil, err
	}
	items, _ := res["result"].([]any)
	for _, it := range items {
		m := it.(map[string]any)
		if m["userId"] == userID {
			var roles []string
			for _, r := range m["roles"].([]any) {
				roles = append(roles, r.(string))
			}
			return roles, nil
		}
	}
	return nil, fmt.Errorf("le jeton n'est pas membre de l'instance")
}

func (s *SSO) call(ctx context.Context, c *http.Client, method, path string, body any) (map[string]any, error) {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.ZitadelURL+path, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.PAT)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s %s : %d %.200s", method, path, resp.StatusCode, raw)
	}
	out := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func redirect(ctx context.Context, c *http.Client, u string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return "", fmt.Errorf("%s : redirection attendue, obtenu %d", u, resp.StatusCode)
	}
	return resp.Header.Get("Location"), nil
}

func status(ctx context.Context, c *http.Client, u string) int {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	resp, err := c.Do(req)
	if err != nil {
		return 0
	}
	resp.Body.Close()
	return resp.StatusCode
}

// IdentityCheck décrit une requête qui renvoie l'utilisateur courant d'un service.
type IdentityCheck struct {
	Name        string `json:"name"`
	Method      string `json:"method"`
	URL         string `json:"url"`
	Body        string `json:"body"`
	ContentType string `json:"contentType"`
}

// userID renvoie l'identifiant Zitadel du compte de connexion login.
func (s *SSO) userID(ctx context.Context, api *http.Client, login string) (string, error) {
	res, err := s.call(ctx, api, http.MethodPost, "/v2/users", map[string]any{"queries": []any{
		map[string]any{"loginNameQuery": map[string]any{"loginName": login}}}})
	if err != nil {
		return "", err
	}
	list, _ := res["result"].([]any)
	if len(list) != 1 {
		return "", fmt.Errorf("compte %q introuvable", login)
	}
	id, _ := list[0].(map[string]any)["userId"].(string)
	if id == "" {
		return "", fmt.Errorf("identifiant absent pour %q", login)
	}
	return id, nil
}

// fetch envoie la requête d'identité avec la session du navigateur simulé.
func fetch(ctx context.Context, c *http.Client, ic IdentityCheck) (string, int) {
	req, err := http.NewRequestWithContext(ctx, ic.Method, ic.URL, strings.NewReader(ic.Body))
	if err != nil {
		return "", 0
	}
	if ic.ContentType != "" {
		req.Header.Set("Content-Type", ic.ContentType)
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", 0
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return string(b), resp.StatusCode
}
