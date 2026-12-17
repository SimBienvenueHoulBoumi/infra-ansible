// Package kube est le port vers Kubernetes : trouver un pod, y exécuter une commande en flux, lire un secret.
//
// Pourquoi une interface : la logique de sauvegarde se teste avec un faux exécuteur, sans cluster.
package kube

import (
	"context"
	"errors"
	"fmt"
	"io"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/remotecommand"
)

// Executor regroupe les opérations dont devzonectl a besoin.
type Executor interface {
	// FindPod renvoie le nom du premier pod prêt correspondant au sélecteur.
	FindPod(ctx context.Context, namespace, selector string) (string, error)
	// Exec lance cmd dans le conteneur ; stdin peut être nil.
	Exec(ctx context.Context, namespace, pod, container string, cmd []string, stdin io.Reader, stdout io.Writer) error
	// SecretValue renvoie la valeur décodée d'une clé de secret.
	SecretValue(ctx context.Context, namespace, name, key string) (string, error)
	// SecretData renvoie toutes les clés d'un secret.
	SecretData(ctx context.Context, namespace, name string) (map[string][]byte, error)
	// EnsureSecret crée le secret s'il n'existe pas (jamais d'écrasement) ; renvoie true s'il l'a créé.
	EnsureSecret(ctx context.Context, namespace, name string, data map[string][]byte) (bool, error)
}

// Client implémente Executor avec client-go.
type Client struct {
	cs  kubernetes.Interface
	cfg *rest.Config
}

// New crée un client pour le contexte kubeconfig donné (jamais le contexte courant implicite).
func New(kubeContext string) (*Client, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules,
		&clientcmd.ConfigOverrides{CurrentContext: kubeContext}).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("kubeconfig, contexte %q : %w", kubeContext, err)
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &Client{cs: cs, cfg: cfg}, nil
}

// ErrNamespaceAbsent signale que l'application n'est pas (encore) installée : rien à sauvegarder,
// contrairement à un pod arrêté dans un namespace existant, qui reste une panne.
var ErrNamespaceAbsent = errors.New("namespace absent")

// FindPod renvoie le premier pod en cours d'exécution correspondant au sélecteur.
func (c *Client) FindPod(ctx context.Context, namespace, selector string) (string, error) {
	if _, err := c.cs.CoreV1().Namespaces().Get(ctx, namespace, metav1.GetOptions{}); err != nil {
		if apierrors.IsNotFound(err) {
			return "", fmt.Errorf("%s : %w", namespace, ErrNamespaceAbsent)
		}
		return "", err
	}
	pods, err := c.cs.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return "", err
	}
	for _, p := range pods.Items {
		if p.Status.Phase == corev1.PodRunning {
			return p.Name, nil
		}
	}
	return "", fmt.Errorf("aucun pod en cours d'exécution pour %s dans %s", selector, namespace)
}

// Exec lance une commande dans un conteneur et relie ses flux.
func (c *Client) Exec(ctx context.Context, namespace, pod, container string, cmd []string, stdin io.Reader, stdout io.Writer) error {
	req := c.cs.CoreV1().RESTClient().Post().Resource("pods").Namespace(namespace).Name(pod).SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: container, Command: cmd,
			Stdin: stdin != nil, Stdout: true, Stderr: true,
		}, scheme.ParameterCodec)
	exec, err := remotecommand.NewSPDYExecutor(c.cfg, "POST", req.URL())
	if err != nil {
		return err
	}
	var stderr limitedBuffer
	err = exec.StreamWithContext(ctx, remotecommand.StreamOptions{Stdin: stdin, Stdout: stdout, Stderr: &stderr})
	if err != nil {
		return fmt.Errorf("%v : %w (%s)", cmd, err, stderr.String())
	}
	return nil
}

// SecretValue lit une clé de secret.
func (c *Client) SecretValue(ctx context.Context, namespace, name, key string) (string, error) {
	s, err := c.cs.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	v, ok := s.Data[key]
	if !ok {
		return "", fmt.Errorf("clé %q absente du secret %s/%s", key, namespace, name)
	}
	return string(v), nil
}

// limitedBuffer garde les 4 premiers Ko de la sortie d'erreur, pour les messages.
type limitedBuffer struct{ b []byte }

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := 4096 - len(l.b); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		l.b = append(l.b, p[:room]...)
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string { return string(l.b) }

// SecretData renvoie toutes les clés d'un secret.
func (c *Client) SecretData(ctx context.Context, namespace, name string) (map[string][]byte, error) {
	s, err := c.cs.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return s.Data, nil
}

// UpsertSecretKey écrit une clé du secret et crée le secret s'il est absent. Les autres clés sont conservées : l'agent
// y range son identité. La valeur n'apparaît dans aucune erreur.
func (c *Client) UpsertSecretKey(ctx context.Context, namespace, name, key string, value []byte) error {
	api := c.cs.CoreV1().Secrets(namespace)
	s, err := api.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = api.Create(ctx, &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
			Type:       corev1.SecretTypeOpaque,
			Data:       map[string][]byte{key: value},
		}, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	if s.Data == nil {
		s.Data = map[string][]byte{}
	}
	s.Data[key] = value
	_, err = api.Update(ctx, s, metav1.UpdateOptions{})
	return err
}

// UpsertConfigMapKey écrit une clé de la ConfigMap et la crée si elle est absente ; les autres clés sont conservées.
func (c *Client) UpsertConfigMapKey(ctx context.Context, namespace, name, key, value string) error {
	api := c.cs.CoreV1().ConfigMaps(namespace)
	cm, err := api.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = api.Create(ctx, &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
			Data:       map[string]string{key: value},
		}, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	if cm.Data == nil {
		cm.Data = map[string]string{}
	}
	cm.Data[key] = value
	_, err = api.Update(ctx, cm, metav1.UpdateOptions{})
	return err
}

// EnsureSecret crée le secret s'il n'existe pas ; un secret existant n'est jamais modifié.
func (c *Client) EnsureSecret(ctx context.Context, namespace, name string, data map[string][]byte) (bool, error) {
	_, err := c.cs.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
	if err == nil {
		return false, nil
	}
	if !apierrors.IsNotFound(err) {
		return false, err
	}
	_, err = c.cs.CoreV1().Secrets(namespace).Create(ctx, &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Type:       corev1.SecretTypeOpaque,
		Data:       data,
	}, metav1.CreateOptions{})
	if err != nil {
		return false, err
	}
	return true, nil
}
