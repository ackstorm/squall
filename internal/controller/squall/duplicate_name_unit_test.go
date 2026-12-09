// SPDX-License-Identifier: MIT

package squall

import (
	"context"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	squallv1alpha1 "github.com/ackstorm/squall/api/squall/v1alpha1"
)

// D199 (2): `team-a/qwen` and `team-b/qwen` share the request name `qwen`, and
// squall-proxy routes it to the older. The newer must not wake a GPU nothing
// can reach, and must say why; once the older is gone it wakes normally.
func TestDrill_DuplicateModelNameDoesNotWakeTheNewer(t *testing.T) {
	d := newDrill(t)
	older := drillModel("qwen", "uid-a", d.clk.Now())
	older.Namespace = "team-a"
	older.CreationTimestamp = metav1.NewTime(d.clk.Now().Add(-time.Hour))
	newer := drillModel("qwen", "uid-b", d.clk.Now())
	newer.Namespace = "team-b"
	newer.CreationTimestamp = metav1.NewTime(d.clk.Now())
	k8s := drillK8s(t, interceptor.Funcs{}, older.DeepCopy(), newer.DeepCopy())

	schedulable := func() *metav1.Condition {
		t.Helper()
		var stored squallv1alpha1.Model
		if err := k8s.Get(context.Background(), client.ObjectKeyFromObject(newer), &stored); err != nil {
			t.Fatalf("get: %v", err)
		}
		return meta.FindStatusCondition(stored.Status.Conditions, squallv1alpha1.ConditionSchedulable)
	}

	if err := d.reconcile(t, k8s, newer); err != nil {
		t.Fatalf("newer pass: %v", err)
	}
	if _, err := d.fake.Get(runNameFor(newer)); err == nil {
		t.Fatal("the newer Model woke a GPU the proxy never routes to")
	}
	if c := schedulable(); c == nil || c.Status != metav1.ConditionFalse || c.Reason != squallv1alpha1.ReasonDuplicateModelName {
		t.Fatalf("Schedulable = %+v, want False/%s", c, squallv1alpha1.ReasonDuplicateModelName)
	}
	if err := d.reconcile(t, k8s, older); err != nil {
		t.Fatalf("older pass: %v", err)
	}
	if run, err := d.fake.Get(runNameFor(older)); err != nil || run.Replicas != 1 {
		t.Fatalf("older run = %+v, %v; want it awake", run, err)
	}

	var stored squallv1alpha1.Model
	if err := k8s.Get(context.Background(), client.ObjectKeyFromObject(older), &stored); err != nil {
		t.Fatalf("get older: %v", err)
	}
	if err := k8s.Delete(context.Background(), &stored); err != nil {
		t.Fatalf("delete older: %v", err)
	}
	// Teardown drains first, so the finalizer takes a few passes.
	for i := 0; ; i++ {
		if err := d.reconcile(t, k8s, older); err != nil {
			t.Fatalf("older delete pass %d: %v", i, err)
		}
		if err := k8s.Get(context.Background(), client.ObjectKeyFromObject(older), &stored); err != nil {
			break
		}
		if i == 5 {
			t.Fatalf("older Model still present after %d passes: %v", i+1, stored.Finalizers)
		}
		d.clk.Advance(time.Minute)
	}
	if err := d.reconcile(t, k8s, newer); err != nil {
		t.Fatalf("newer pass after the older is gone: %v", err)
	}
	if run, err := d.fake.Get(runNameFor(newer)); err != nil || run.Replicas != 1 {
		t.Fatalf("newer run = %+v, %v; want it awake once the name is its own", run, err)
	}
	if c := schedulable(); c != nil && c.Reason == squallv1alpha1.ReasonDuplicateModelName {
		t.Fatalf("Schedulable still %+v after the older Model was deleted", c)
	}
}
