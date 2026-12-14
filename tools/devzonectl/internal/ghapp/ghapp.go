// Package ghapp obtient un jeton d'installation d'une GitHub App à partir de sa clé privée.
//
// Pourquoi : le bot repowarden tourne dans le cluster devzone, hors de GitHub Actions ; il lui faut le même
// jeton temporaire (1 h) que actions/create-github-app-token, sans dépendance externe (bibliothèque standard).
package ghapp

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Client parle à l'API GitHub (BaseURL remplaçable dans les tests).
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// Installation : ce que le bot doit connaître de l'App installée chez le propriétaire.
type Installation struct {
	Token string // jeton d'installation (GH_TOKEN)
	Slug  string // nom court de l'App
	Name  string // identité Git du bot : <slug>[bot]
	Email string // <id>+<slug>[bot]@users.noreply.github.com
}

// ParseKey lit la clé privée de l'App (PKCS#1, format téléchargé depuis GitHub, ou PKCS#8).
func ParseKey(data []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("clé de l'App illisible : PEM attendu")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("clé de l'App illisible : %w", err)
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("clé de l'App : RSA attendue")
	}
	return rk, nil
}

// JWT signe le jeton d'authentification de l'App (RS256, valable 9 min, antidaté d'1 min contre les écarts
// d'horloge). L'émetteur est l'identifiant client de l'App, accepté par GitHub à la place de l'App ID.
func JWT(clientID string, key *rsa.PrivateKey, now time.Time) (string, error) {
	enc := base64.RawURLEncoding
	header := enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claims, err := json.Marshal(map[string]any{
		"iat": now.Add(-time.Minute).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
		"iss": clientID,
	})
	if err != nil {
		return "", err
	}
	signing := header + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signing + "." + enc.EncodeToString(sig), nil
}

// Install obtient le jeton d'installation de l'App chez owner (compte ou organisation), et l'identité Git
// du bot, comme le fait le workflow GitHub de repowarden.
func (c *Client) Install(ctx context.Context, clientID string, key *rsa.PrivateKey, owner string, now time.Time) (*Installation, error) {
	jwt, err := JWT(clientID, key, now)
	if err != nil {
		return nil, err
	}
	var app struct {
		Slug string `json:"slug"`
	}
	if err := c.do(ctx, http.MethodGet, "/app", jwt, &app); err != nil {
		return nil, fmt.Errorf("App introuvable (identifiant client ou clé) : %w", err)
	}
	var inst struct {
		ID int64 `json:"id"`
	}
	if err := c.do(ctx, http.MethodGet, "/users/"+url.PathEscape(owner)+"/installation", jwt, &inst); err != nil {
		return nil, fmt.Errorf("App non installée chez %s : %w", owner, err)
	}
	var tok struct {
		Token string `json:"token"`
	}
	if err := c.do(ctx, http.MethodPost, "/app/installations/"+strconv.FormatInt(inst.ID, 10)+"/access_tokens", jwt, &tok); err != nil {
		return nil, fmt.Errorf("jeton d'installation refusé : %w", err)
	}
	name := app.Slug + "[bot]"
	var user struct {
		ID int64 `json:"id"`
	}
	if err := c.do(ctx, http.MethodGet, "/users/"+url.PathEscape(name), tok.Token, &user); err != nil {
		return nil, fmt.Errorf("identité du bot introuvable : %w", err)
	}
	return &Installation{
		Token: tok.Token,
		Slug:  app.Slug,
		Name:  name,
		Email: fmt.Sprintf("%d+%s@users.noreply.github.com", user.ID, name),
	}, nil
}

func (c *Client) do(ctx context.Context, method, path, bearer string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bytes.NewReader(nil))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &e)
		return fmt.Errorf("%s %s : HTTP %d %s", method, path, resp.StatusCode, e.Message)
	}
	return json.Unmarshal(body, out)
}
