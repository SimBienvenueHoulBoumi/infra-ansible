// Package httpx fournit un client HTTP qui fait confiance à la CA locale et ne suit pas les redirections
// (un 302 vers la connexion est une réponse à observer, pas à suivre).
package httpx

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"time"
)

// NewClient crée un client vérifiant les certificats avec caFile ; jar peut être nil.
func NewClient(caFile string, jar http.CookieJar) (*http.Client, error) {
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("lecture de la CA : %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("CA illisible : %s", caFile)
	}
	return &http.Client{
		Timeout:       15 * time.Second,
		Jar:           jar,
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

// NewJar crée un pot à cookies (session navigateur simulée).
func NewJar() http.CookieJar {
	j, _ := cookiejar.New(nil)
	return j
}
