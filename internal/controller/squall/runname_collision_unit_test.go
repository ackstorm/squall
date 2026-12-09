// SPDX-License-Identifier: MIT

package squall

import (
	"context"
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	squallv1alpha1 "github.com/ackstorm/squall/api/squall/v1alpha1"
)

// D199: `ml/prod-qwen3` and `ml-prod/qwen3` share the dstack run name
// `ml-prod-qwen3`. The second Model must not adopt, sleep or delete the first
// one's GPU.
func TestDrill_RunNameCollisionLeavesTheOtherModelsGPUAlone(t *testing.T) {
	d := newDrill(t)
	owner := drillModel("prod-qwen3", "uid-owner", d.clk.Now())
	owner.Namespace = "ml"
	other := drillModel("qwen3", "uid-other", d.clk.Now())
	other.Namespace = "ml-prod"
	other.Annotations = nil // no demand: left alone, it would sleep the run after idleTimeout
	runName := runNameFor(owner)
	if runNameFor(other) != runName {
		t.Fatalf("test premise: %q and %q must collide", runNameFor(owner), runNameFor(other))
	}

	k8s := drillK8s(t, interceptor.Funcs{}, owner.DeepCopy(), other.DeepCopy())
	if err := d.reconcile(t, k8s, owner); err != nil {
		t.Fatalf("owner wake: %v", err)
	}
	assertOwnersRunLive := func(when string) {
		t.Helper()
		run, err := d.fake.Get(runName)
		if err != nil || run.Replicas != 1 || run.Env[ModelUIDEnvKey] != "uid-owner" {
			t.Fatalf("%s: run=%+v err=%v, want the owner's live run untouched", when, run, err)
		}
	}
	assertOwnersRunLive("after the owner's wake")

	for i := 0; i < 3; i++ {
		if err := d.reconcile(t, k8s, other); err != nil {
			t.Fatalf("colliding Model pass %d: %v", i, err)
		}
		// Past both the idle and the provisioning deadline: either would stop the run.
		d.clk.Advance(other.Spec.IdleTimeout.Duration + other.Spec.ProvisioningTimeout.Duration)
	}
	assertOwnersRunLive("after the colliding Model's passes past its deadlines")

	var stored squallv1alpha1.Model
	if err := k8s.Get(context.Background(), client.ObjectKeyFromObject(other), &stored); err != nil {
		t.Fatalf("get: %v", err)
	}
	cond := meta.FindStatusCondition(stored.Status.Conditions, squallv1alpha1.ConditionSchedulable)
	if cond == nil || cond.Status != metav1.ConditionFalse || cond.Reason != squallv1alpha1.ReasonRunNameCollision {
		t.Fatalf("Schedulable = %+v, want False/%s", cond, squallv1alpha1.ReasonRunNameCollision)
	}
	if stored.Status.ServiceURL != "" || stored.Status.RunID != "" {
		t.Fatalf("the colliding Model recorded the owner's run: runID=%q serviceURL=%q",
			stored.Status.RunID, stored.Status.ServiceURL)
	}

	// Deleting the colliding Model must release it without touching the run.
	if err := k8s.Delete(context.Background(), &stored); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := d.reconcile(t, k8s, other); err != nil {
		t.Fatalf("delete pass: %v", err)
	}
	assertOwnersRunLive("after deleting the colliding Model")
	if err := k8s.Get(context.Background(), client.ObjectKeyFromObject(other), &stored); err == nil {
		t.Fatalf("colliding Model still present with finalizers %v", stored.Finalizers)
	}
}
