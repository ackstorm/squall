// SPDX-License-Identifier: MIT

package squall

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	squallv1alpha1 "github.com/ackstorm/squall/api/squall/v1alpha1"
)

// olderNamesake returns the Model in another namespace that owns model's
// name (squallv1alpha1.ModelPrecedes), or nil. squall-proxy routes the bare
// name there, so model would wake a GPU no request can reach.
func (r *ModelReconciler) olderNamesake(ctx context.Context, model *squallv1alpha1.Model) (*types.NamespacedName, error) {
	var models squallv1alpha1.ModelList
	if err := r.List(ctx, &models); err != nil {
		return nil, fmt.Errorf("list Models to check for a duplicate name %q: %w", model.Name, err)
	}
	for i := range models.Items {
		m := &models.Items[i]
		if m.Name == model.Name && m.Namespace != model.Namespace &&
			squallv1alpha1.ModelPrecedes(m.CreationTimestamp.Time, m.Namespace, model.CreationTimestamp.Time, model.Namespace) {
			return &types.NamespacedName{Namespace: m.Namespace, Name: m.Name}, nil
		}
	}
	return nil, nil
}

// markDuplicateName sets Schedulable=False/DuplicateModelName on model.
// Nothing clears it: once the older Model is gone, the next wake's
// checkSchedulable overwrites it, and the proxy still signals demand for an
// unschedulable Model, so that wake comes with the first request.
func markDuplicateName(model *squallv1alpha1.Model, owner types.NamespacedName) {
	meta.SetStatusCondition(&model.Status.Conditions, metav1.Condition{
		Type: squallv1alpha1.ConditionSchedulable, Status: metav1.ConditionFalse,
		Reason:  squallv1alpha1.ReasonDuplicateModelName,
		Message: fmt.Sprintf("Model %s is older and has the same name, so requests go there; rename this Model", owner),
	})
}
