package kube

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestUpsertSecretKeyConserveLesAutresCles(t *testing.T) {
	existing := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "devzone-agent", Namespace: "devzone-agent"},
		Data:       map[string][]byte{"agentToken": []byte("identite")},
	}
	c := &Client{cs: fake.NewSimpleClientset(existing)}
	if err := c.UpsertSecretKey(context.Background(), "devzone-agent", "devzone-agent", "registrationToken", []byte("nouveau")); err != nil {
		t.Fatalf("UpsertSecretKey : %v", err)
	}
	s, err := c.cs.CoreV1().Secrets("devzone-agent").Get(context.Background(), "devzone-agent", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("lecture du secret : %v", err)
	}
	if string(s.Data["agentToken"]) != "identite" {
		t.Fatal("l'identité de l'agent (agentToken) doit être conservée")
	}
	if string(s.Data["registrationToken"]) != "nouveau" {
		t.Fatalf("registrationToken attendu, obtenu %q", s.Data["registrationToken"])
	}
}

func TestUpsertSecretKeyCreeLeSecretSiAbsent(t *testing.T) {
	c := &Client{cs: fake.NewSimpleClientset()}
	if err := c.UpsertSecretKey(context.Background(), "devzone-agent", "devzone-agent", "registrationToken", []byte("jeton")); err != nil {
		t.Fatalf("UpsertSecretKey : %v", err)
	}
	s, err := c.cs.CoreV1().Secrets("devzone-agent").Get(context.Background(), "devzone-agent", metav1.GetOptions{})
	if err != nil || string(s.Data["registrationToken"]) != "jeton" {
		t.Fatalf("secret créé attendu avec la clé, obtenu %v (%v)", s, err)
	}
}

func TestUpsertConfigMapKeyCreeEtMet(t *testing.T) {
	c := &Client{cs: fake.NewSimpleClientset()}
	ctx := context.Background()
	if err := c.UpsertConfigMapKey(ctx, "devzone-agent", "devzone-ca", "devzone-ca.crt", "PEM1"); err != nil {
		t.Fatalf("création : %v", err)
	}
	if err := c.UpsertConfigMapKey(ctx, "devzone-agent", "devzone-ca", "devzone-ca.crt", "PEM2"); err != nil {
		t.Fatalf("mise à jour : %v", err)
	}
	cm, err := c.cs.CoreV1().ConfigMaps("devzone-agent").Get(ctx, "devzone-ca", metav1.GetOptions{})
	if err != nil || cm.Data["devzone-ca.crt"] != "PEM2" {
		t.Fatalf("PEM2 attendu, obtenu %v (%v)", cm, err)
	}
}
