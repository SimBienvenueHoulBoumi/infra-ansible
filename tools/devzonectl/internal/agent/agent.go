// Package agent installe l'agent devzone dans un cluster distant (devzonectl agent install).
//
// Pourquoi un manifeste embarqué : la référence reste deploy/devzone-agent.yaml du dépôt devzone-agent ; l'outil n'y
// réécrit que l'image (version épinglée) et l'URL de la plateforme. Pourquoi le jeton ne passe pas par kubectl : il est
// écrit directement dans le Secret par le client Kubernetes, donc jamais dans un argument de processus, un manifeste
// ni une sortie.
package agent

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"regexp"
	"strings"

	"sigs.k8s.io/yaml"
)

// Namespace, Secret et ConfigMap que l'installation renseigne (noms figés par le manifeste de l'agent).
const (
	Namespace      = "devzone-agent"
	SecretName     = "devzone-agent"
	TokenKey       = "registrationToken"
	CAConfigMap    = "devzone-ca"
	CAKey          = "devzone-ca.crt"
	imageRepo      = "ghcr.io/simbienvenuehoulboumi/devzone-agent"
	agentContainer = "agent" // nom du conteneur de l'agent dans le manifeste
)

// maxTokenBytes borne la lecture du jeton sur l'entrée standard.
const maxTokenBytes = 4096

//go:embed devzone-agent.yaml
var manifestTemplate []byte

var versionRe = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// Cluster est le port vers le cluster cible ; kube.Client l'implémente.
type Cluster interface {
	// UpsertSecretKey écrit une clé du secret, en le créant s'il est absent ; les autres clés sont conservées.
	UpsertSecretKey(ctx context.Context, namespace, name, key string, value []byte) error
	// UpsertConfigMapKey écrit une clé de la ConfigMap, en la créant si elle est absente.
	UpsertConfigMapKey(ctx context.Context, namespace, name, key, value string) error
}

// Applier applique un manifeste (YAML) sur le contexte kubeconfig donné.
type Applier func(ctx context.Context, kubeContext string, manifest []byte) error

// Install décrit une installation. Token n'est jamais affiché ni journalisé.
type Install struct {
	KubeContext string
	Platform    string
	Version     string
	Token       string
	CA          []byte
}

// doc est un document du manifeste, avec son genre (kind).
type doc struct {
	kind string
	obj  map[string]any
}

// ValidatePlatform exige une URL https. Le message ne reprend pas la valeur saisie.
func ValidatePlatform(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return errors.New("--platform doit être une URL https (ex. https://devzone.internal)")
	}
	return nil
}

// ValidateVersion exige une release publiée au format vX.Y.Z.
func ValidateVersion(v string) error {
	if !versionRe.MatchString(v) {
		return fmt.Errorf("version d'agent invalide (attendu vX.Y.Z) : --version ou agentVersion de la configuration")
	}
	return nil
}

// ReadToken renvoie le jeton donné, ou le lit sur stdin si arg vaut « - ». Le jeton n'apparaît dans aucune erreur.
func ReadToken(arg string, stdin io.Reader) (string, error) {
	if arg == "" {
		return "", errors.New("--token requis (jeton d'enregistrement, ou - pour le lire sur l'entrée standard)")
	}
	if arg != "-" {
		return arg, nil
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, maxTokenBytes))
	if err != nil {
		return "", fmt.Errorf("lecture du jeton sur l'entrée standard : %w", err)
	}
	tok := strings.TrimSpace(string(raw))
	if tok == "" {
		return "", errors.New("jeton vide sur l'entrée standard")
	}
	return tok, nil
}

// Render renvoie le manifeste complet, image et URL de la plateforme réglées. Sert aux tests et à la vérification.
func Render(version, platform string) ([]byte, error) {
	docs, err := renderDocs(version, platform)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	for _, d := range docs {
		if err := writeDoc(&out, d); err != nil {
			return nil, err
		}
	}
	return out.Bytes(), nil
}

// Run installe l'agent : namespace, puis Secret (jeton) et ConfigMap (autorité locale), puis le reste du manifeste.
// Le namespace passe en premier pour que le Secret et la ConfigMap puissent y être écrits avant le Deployment.
func Run(ctx context.Context, in Install, cluster Cluster, apply Applier, out io.Writer) error {
	if err := ValidatePlatform(in.Platform); err != nil {
		return err
	}
	if err := ValidateVersion(in.Version); err != nil {
		return err
	}
	if in.Token == "" {
		return errors.New("jeton d'enregistrement vide")
	}
	if len(in.CA) == 0 {
		return errors.New("autorité locale vide (--ca-file)")
	}
	docs, err := renderDocs(in.Version, in.Platform)
	if err != nil {
		return err
	}
	var first, rest bytes.Buffer
	for _, d := range docs {
		if d.kind == "Namespace" {
			if err := writeDoc(&first, d); err != nil {
				return err
			}
			continue
		}
		if err := writeDoc(&rest, d); err != nil {
			return err
		}
	}
	if err := apply(ctx, in.KubeContext, first.Bytes()); err != nil {
		return fmt.Errorf("namespace de l'agent : %w", err)
	}
	if err := cluster.UpsertSecretKey(ctx, Namespace, SecretName, TokenKey, []byte(in.Token)); err != nil {
		return fmt.Errorf("secret %s/%s : %w", Namespace, SecretName, err)
	}
	if err := cluster.UpsertConfigMapKey(ctx, Namespace, CAConfigMap, CAKey, string(in.CA)); err != nil {
		return fmt.Errorf("configmap %s/%s : %w", Namespace, CAConfigMap, err)
	}
	if err := apply(ctx, in.KubeContext, rest.Bytes()); err != nil {
		return fmt.Errorf("manifeste de l'agent : %w", err)
	}
	_, err = fmt.Fprintf(out, "agent %s installé (plateforme %s, contexte %s)\n", in.Version, in.Platform, in.KubeContext)
	return err
}

// KubectlApply applique le manifeste avec kubectl, lu sur stdin. Aucun jeton ne transite par ici.
func KubectlApply(ctx context.Context, kubeContext string, manifest []byte) error {
	cmd := exec.CommandContext(ctx, "kubectl", "--context", kubeContext, "apply", "-f", "-")
	cmd.Stdin = bytes.NewReader(manifest)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("kubectl apply : %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// renderDocs lit le manifeste embarqué et y règle l'image (version) et PLATFORM_URL.
func renderDocs(version, platform string) ([]doc, error) {
	if err := ValidateVersion(version); err != nil {
		return nil, err
	}
	if err := ValidatePlatform(platform); err != nil {
		return nil, err
	}
	var docs []doc
	for _, part := range bytes.Split(manifestTemplate, []byte("\n---\n")) {
		var obj map[string]any
		if err := yaml.Unmarshal(part, &obj); err != nil {
			return nil, fmt.Errorf("manifeste embarqué illisible : %w", err)
		}
		if obj == nil {
			continue
		}
		kind, _ := obj["kind"].(string)
		if kind == "Deployment" {
			if err := setAgentContainer(obj, version, platform); err != nil {
				return nil, err
			}
		}
		docs = append(docs, doc{kind: kind, obj: obj})
	}
	if len(docs) == 0 {
		return nil, errors.New("manifeste embarqué vide")
	}
	return docs, nil
}

// setAgentContainer règle l'image du conteneur de l'agent et sa variable PLATFORM_URL.
func setAgentContainer(obj map[string]any, version, platform string) error {
	containers, err := path(obj, "spec", "template", "spec", "containers")
	if err != nil {
		return err
	}
	list, _ := containers.([]any)
	for _, c := range list {
		ctr, _ := c.(map[string]any)
		if ctr == nil || ctr["name"] != agentContainer {
			continue
		}
		ctr["image"] = imageRepo + ":" + version
		env, _ := ctr["env"].([]any)
		for _, e := range env {
			v, _ := e.(map[string]any)
			if v != nil && v["name"] == "PLATFORM_URL" {
				v["value"] = platform
				return nil
			}
		}
		return errors.New("manifeste embarqué : PLATFORM_URL absent du conteneur de l'agent")
	}
	return errors.New("manifeste embarqué : conteneur de l'agent absent")
}

// path parcourt des dictionnaires imbriqués et signale une forme inattendue.
func path(obj map[string]any, keys ...string) (any, error) {
	var cur any = obj
	for _, k := range keys {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("manifeste embarqué : %s introuvable", k)
		}
		cur = m[k]
	}
	return cur, nil
}

// writeDoc écrit un document YAML précédé du séparateur.
func writeDoc(w *bytes.Buffer, d doc) error {
	raw, err := yaml.Marshal(d.obj)
	if err != nil {
		return fmt.Errorf("rendu du manifeste (%s) : %w", d.kind, err)
	}
	w.WriteString("---\n")
	w.Write(raw)
	return nil
}
