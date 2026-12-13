package kube

import (
	"context"
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestFindPodNamespaceAbsent(t *testing.T) {
	c := &Client{cs: fake.NewSimpleClientset()}
	_, err := c.FindPod(context.Background(), "harbor", "app=x")
	if !errors.Is(err, ErrNamespaceAbsent) {
		t.Fatalf("ErrNamespaceAbsent attendu, obtenu %v", err)
	}
}

func TestFindPodArreteDansNamespaceExistantResteUnePanne(t *testing.T) {
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "harbor"}}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "harbor", Labels: map[string]string{"app": "x"}},
		Status: corev1.PodStatus{Phase: corev1.PodPending}}
	c := &Client{cs: fake.NewSimpleClientset(ns, pod)}
	_, err := c.FindPod(context.Background(), "harbor", "app=x")
	if err == nil || errors.Is(err, ErrNamespaceAbsent) {
		t.Fatalf("une panne (pas ErrNamespaceAbsent) est attendue, obtenu %v", err)
	}
}

func TestFindPodTrouveLePodEnCours(t *testing.T) {
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "harbor"}}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "harbor", Labels: map[string]string{"app": "x"}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning}}
	c := &Client{cs: fake.NewSimpleClientset(ns, pod)}
	if name, err := c.FindPod(context.Background(), "harbor", "app=x"); err != nil || name != "p" {
		t.Fatalf("pod p attendu, obtenu %q %v", name, err)
	}
}
