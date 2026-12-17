// Package config lit la configuration de devzonectl, générée par Ansible depuis l'inventaire.
//
// Pourquoi un fichier généré : l'inventaire Ansible reste la seule source des valeurs ; l'outil n'en invente aucune.
package config

import (
	"errors"
	"fmt"
	"os"

	"sigs.k8s.io/yaml"
)

// Database est une base CloudNativePG à sauvegarder.
type Database struct {
	Namespace string `json:"namespace"`
	Cluster   string `json:"cluster"`
	Database  string `json:"database"`
	Owner     string `json:"owner"`
	Name      string `json:"name"`
	// Secrets (même namespace) sauvegardés avec le dump et exigés pour le restaurer : ex. le jeton d'amorçage
	// de Zitadel, créé une seule fois sur base vide et donc introuvable après une restauration sans lui.
	Secrets []string `json:"secrets"`
}

// Volume est un dossier d'un pod à sauvegarder.
type Volume struct {
	Namespace string `json:"namespace"`
	Selector  string `json:"selector"`
	Container string `json:"container"`
	Path      string `json:"path"`
	Name      string `json:"name"`
}

// Route est une adresse vérifiée par « verify routes », avec le code HTTP attendu sans session.
type Route struct {
	URL  string `json:"url"`
	Code int    `json:"code"`
}

// Config est la configuration complète.
type Config struct {
	KubeContext string `json:"kubeContext"`
	CAFile      string `json:"caFile"`
	// AgentVersion : version épinglée de l'agent (versions.yml), prise par défaut par « agent install ».
	AgentVersion string `json:"agentVersion"`
	Backup       struct {
		Dir       string     `json:"dir"`
		Keep      int        `json:"keep"`
		Databases []Database `json:"databases"`
		Volumes   []Volume   `json:"volumes"`
	} `json:"backup"`
	Verify struct {
		Routes []Route `json:"routes"`
		// Pipeline : vrai pipeline GitLab (runner, Nexus) ; jeton GitLab fourni par Ansible (variable d'environnement)
		Pipeline struct {
			GitLabURL    string `json:"gitlabURL"`
			TokenEnv     string `json:"tokenEnv"`
			Group        string `json:"group"`
			Project      string `json:"project"`
			CIConfig     string `json:"ciConfig"`
			ArtifactPath string `json:"artifactPath"` // {id} remplacé par l'identifiant du pipeline
			Timeout      string `json:"timeout"`
		} `json:"pipeline"`
		Nexus struct {
			URL string `json:"url"`
			// Variables d'environnement portant les identifiants du compte CI (fournis par Ansible depuis le coffre).
			UserEnv     string `json:"userEnv"`
			PasswordEnv string `json:"passwordEnv"`
		} `json:"nexus"`
		SSO struct {
			ZitadelURL     string   `json:"zitadelURL"`
			StartURL       string   `json:"startURL"`
			UserinfoURL    string   `json:"userinfoURL"`
			ProtectedURLs  []string `json:"protectedURLs"`
			IdentityChecks []struct {
				Name        string `json:"name"`
				Method      string `json:"method"`
				URL         string `json:"url"`
				Body        string `json:"body"`
				ContentType string `json:"contentType"`
			} `json:"identityChecks"`
			AdminLogin string `json:"adminLogin"`
			// AdminPasswordEnv nomme la variable d'environnement qui porte le mot de passe admin (fournie par
			// Ansible depuis le coffre au moment de l'exécution : jamais écrite dans un fichier).
			AdminPasswordEnv string `json:"adminPasswordEnv"`
			PATNamespace     string `json:"patNamespace"`
			PATSecret        string `json:"patSecret"`
		} `json:"sso"`
	} `json:"verify"`
}

// Load lit et valide le fichier de configuration.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("lecture de %s : %w", path, err)
	}
	var c Config
	if err := yaml.UnmarshalStrict(raw, &c); err != nil {
		return nil, fmt.Errorf("configuration invalide : %w", err)
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Config) validate() error {
	var errs []error
	if c.KubeContext == "" {
		errs = append(errs, errors.New("kubeContext manquant"))
	}
	if c.CAFile == "" {
		errs = append(errs, errors.New("caFile manquant"))
	}
	if c.Backup.Keep < 1 {
		errs = append(errs, errors.New("backup.keep doit être au moins 1"))
	}
	names := map[string]bool{}
	for _, d := range c.Backup.Databases {
		if d.Name == "" || names[d.Name] {
			errs = append(errs, fmt.Errorf("nom de sauvegarde vide ou en double : %q", d.Name))
		}
		names[d.Name] = true
	}
	for _, v := range c.Backup.Volumes {
		if v.Name == "" || names[v.Name] {
			errs = append(errs, fmt.Errorf("nom de sauvegarde vide ou en double : %q", v.Name))
		}
		names[v.Name] = true
	}
	return errors.Join(errs...)
}

// FindDatabase renvoie la base nommée name.
func (c *Config) FindDatabase(name string) (Database, bool) {
	for _, d := range c.Backup.Databases {
		if d.Name == name {
			return d, true
		}
	}
	return Database{}, false
}

// FindVolume renvoie le volume nommé name.
func (c *Config) FindVolume(name string) (Volume, bool) {
	for _, v := range c.Backup.Volumes {
		if v.Name == name {
			return v, true
		}
	}
	return Volume{}, false
}
