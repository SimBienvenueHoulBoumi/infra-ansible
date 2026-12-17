package agent

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

const (
	testToken    = "jeton-secret-42"
	testPlatform = "https://devzone.internal"
	testVersion  = "v0.1.0"
)

// fauxCluster enregistre les écritures sans cluster réel.
type fauxCluster struct {
	secretValue []byte
	cmValue     string
	err         error
}

func (f *fauxCluster) UpsertSecretKey(_ context.Context, _, _, _ string, value []byte) error {
	f.secretValue = value
	return f.err
}

func (f *fauxCluster) UpsertConfigMapKey(_ context.Context, _, _, _, value string) error {
	f.cmValue = value
	return f.err
}

// fauxApply enregistre chaque manifeste appliqué.
type fauxApply struct {
	manifests [][]byte
	err       error
}

func (f *fauxApply) apply(_ context.Context, _ string, manifest []byte) error {
	f.manifests = append(f.manifests, manifest)
	return f.err
}

// documents découpe un manifeste rendu en objets.
func documents(t *testing.T, raw []byte) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, part := range bytes.Split(raw, []byte("\n---\n")) {
		var obj map[string]any
		if err := yaml.Unmarshal(part, &obj); err != nil {
			t.Fatalf("document illisible : %v", err)
		}
		if obj != nil {
			out = append(out, obj)
		}
	}
	return out
}

func TestRenderImageEtPlateforme(t *testing.T) {
	raw, err := Render(testVersion, "https://plateforme.example")
	if err != nil {
		t.Fatalf("Render : %v", err)
	}
	var image, platform string
	for _, d := range documents(t, raw) {
		if d["kind"] != "Deployment" {
			continue
		}
		ctr := d["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)["containers"].([]any)[0].(map[string]any)
		image = ctr["image"].(string)
		for _, e := range ctr["env"].([]any) {
			env := e.(map[string]any)
			if env["name"] == "PLATFORM_URL" {
				platform = env["value"].(string)
			}
		}
	}
	if want := "ghcr.io/simbienvenuehoulboumi/devzone-agent:v0.1.0"; image != want {
		t.Fatalf("image %q attendue, obtenue %q", want, image)
	}
	if platform != "https://plateforme.example" {
		t.Fatalf("PLATFORM_URL %q attendue, obtenue %q", "https://plateforme.example", platform)
	}
}

func TestRenderNamespaceDesObjetsNamespaces(t *testing.T) {
	raw, err := Render(testVersion, testPlatform)
	if err != nil {
		t.Fatalf("Render : %v", err)
	}
	namespaced := 0
	hasNamespace := false
	for _, d := range documents(t, raw) {
		meta := d["metadata"].(map[string]any)
		if d["kind"] == "Namespace" {
			hasNamespace = meta["name"] == Namespace
			continue
		}
		if d["kind"] == "ClusterRole" || d["kind"] == "ClusterRoleBinding" {
			continue
		}
		namespaced++
		if meta["namespace"] != Namespace {
			t.Fatalf("%v %v hors du namespace %s : %v", d["kind"], meta["name"], Namespace, meta["namespace"])
		}
	}
	if !hasNamespace || namespaced == 0 {
		t.Fatalf("namespace %s attendu et objets namespacés (%d)", Namespace, namespaced)
	}
}

func TestRenderRefuseVersionFlottante(t *testing.T) {
	for _, v := range []string{"latest", "main", "0.1.0", ""} {
		if _, err := Render(v, testPlatform); err == nil {
			t.Fatalf("version %q refusée attendue", v)
		}
	}
}

func TestPlatformDoitEtreHTTPS(t *testing.T) {
	for _, bad := range []string{"http://devzone.internal", "devzone.internal", "https://", ""} {
		err := ValidatePlatform(bad)
		if err == nil || !strings.Contains(err.Error(), "https") {
			t.Fatalf("erreur https attendue pour %q, obtenu %v", bad, err)
		}
	}
	if err := ValidatePlatform(testPlatform); err != nil {
		t.Fatalf("URL https valide refusée : %v", err)
	}
}

func TestLectureDuJetonSurEntreeStandard(t *testing.T) {
	tok, err := ReadToken("-", strings.NewReader(testToken+"\n"))
	if err != nil || tok != testToken {
		t.Fatalf("jeton lu sur stdin %q attendu, obtenu %q (%v)", testToken, tok, err)
	}
	if _, err := ReadToken("-", strings.NewReader("  \n")); err == nil {
		t.Fatal("jeton vide sur stdin refusé attendu")
	}
	tok, err = ReadToken("argument", strings.NewReader("ignore"))
	if err != nil || tok != "argument" {
		t.Fatalf("jeton passé en argument attendu, obtenu %q (%v)", tok, err)
	}
	if _, err := ReadToken("", nil); err == nil {
		t.Fatal("--token vide refusé attendu")
	}
}

func TestJetonAbsentDesSortiesEtDuManifeste(t *testing.T) {
	cluster := &fauxCluster{}
	apply := &fauxApply{}
	var out bytes.Buffer
	err := Run(context.Background(), Install{
		KubeContext: "ctx", Platform: testPlatform, Version: testVersion, Token: testToken, CA: []byte("PEM"),
	}, cluster, apply.apply, &out)
	if err != nil {
		t.Fatalf("Run : %v", err)
	}
	if string(cluster.secretValue) != testToken {
		t.Fatal("le jeton doit être écrit dans le Secret")
	}
	if strings.Contains(out.String(), testToken) {
		t.Fatal("le jeton apparaît dans la sortie standard")
	}
	for _, m := range apply.manifests {
		if bytes.Contains(m, []byte(testToken)) {
			t.Fatal("le jeton apparaît dans un manifeste appliqué")
		}
	}
}

func TestJetonAbsentDesErreurs(t *testing.T) {
	cluster := &fauxCluster{err: errors.New("panne du cluster")}
	apply := &fauxApply{}
	var out bytes.Buffer
	err := Run(context.Background(), Install{
		KubeContext: "ctx", Platform: testPlatform, Version: testVersion, Token: testToken, CA: []byte("PEM"),
	}, cluster, apply.apply, &out)
	if err == nil {
		t.Fatal("erreur attendue quand le Secret échoue")
	}
	if strings.Contains(err.Error(), testToken) || strings.Contains(out.String(), testToken) {
		t.Fatal("le jeton apparaît dans une erreur ou une sortie")
	}
}

func TestRunNamespaceAvantLeSecret(t *testing.T) {
	var order []string
	cluster := &orderCluster{order: &order}
	apply := func(_ context.Context, _ string, m []byte) error {
		if strings.Contains(string(m), "kind: Namespace") {
			order = append(order, "namespace")
		} else {
			order = append(order, "manifeste")
		}
		return nil
	}
	err := Run(context.Background(), Install{
		KubeContext: "ctx", Platform: testPlatform, Version: testVersion, Token: testToken, CA: []byte("PEM"),
	}, cluster, apply, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("Run : %v", err)
	}
	want := "namespace,secret,configmap,manifeste"
	if got := strings.Join(order, ","); got != want {
		t.Fatalf("ordre %q attendu, obtenu %q", want, got)
	}
}

// orderCluster note l'ordre des écritures.
type orderCluster struct{ order *[]string }

func (o *orderCluster) UpsertSecretKey(_ context.Context, _, _, _ string, _ []byte) error {
	*o.order = append(*o.order, "secret")
	return nil
}

func (o *orderCluster) UpsertConfigMapKey(_ context.Context, _, _, _, _ string) error {
	*o.order = append(*o.order, "configmap")
	return nil
}
