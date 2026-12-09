// SPDX-License-Identifier: MIT

package squall

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	squallv1alpha1 "github.com/ackstorm/squall/api/squall/v1alpha1"
)

// D115 addendum, through the fake: a run woken with squall's replica key must
// be flipped to 0 with that same key, or dstack refuses the flip as an
// override and the GPU keeps billing. The fake now stores and compares the
// key, so this goes red if a sleep path stops re-sending it.
func TestDrill_FlipToZeroReSendsTheRunsSSHKey(t *testing.T) {
	d := newDrill(t)
	d.fake.SetProbeDelay(1000 * time.Hour) // never Ready: the provisioning deadline flips it to 0
	m := drillModel("keyed", "uid-keyed", d.clk.Now())

	scheme := k8sruntime.NewScheme()
	if err := squallv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatalf("add scheme: %v", err)
	}
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatalf("add corev1 scheme: %v", err)
	}
	k8s := fake.NewClientBuilder().WithScheme(scheme).
		WithStatusSubresource(&squallv1alpha1.Model{}).WithObjects(m.DeepCopy()).Build()
	reconcile := func() {
		t.Helper()
		r := &ModelReconciler{Client: k8s, DstackClient: d.dc, Clock: d.clk, SSHKeyNamespace: "squall-system"}
		if _, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(m)}); err != nil {
			t.Fatalf("reconcile: %v", err)
		}
	}

	reconcile()
	run, err := d.fake.Get(runNameFor(m))
	if err != nil || run.Replicas != 1 || run.SSHKeyPub == "" {
		t.Fatalf("after wake: run=%+v err=%v, want a live run carrying squall's key", run, err)
	}
	reconcile() // seeds the provisioning deadline anchor
	d.clk.Advance(m.Spec.ProvisioningTimeout.Duration + time.Minute)
	reconcile()
	if run, err = d.fake.Get(runNameFor(m)); err != nil || run.Replicas != 0 {
		t.Fatalf("after the provisioning deadline: run=%+v err=%v, want it flipped to 0", run, err)
	}
}
