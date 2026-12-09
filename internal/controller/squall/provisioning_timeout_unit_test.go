// SPDX-License-Identifier: MIT

package squall

import (
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	squallv1alpha1 "github.com/ackstorm/squall/api/squall/v1alpha1"
)

// D151 (d): a Dead Model says which deadline passed and the last cause dstack
// reported, so `kubectl describe` explains it without the controller log.
func TestReportProvisioningTimeout_NamesTheDeadlineAndTheLastCause(t *testing.T) {
	m := &squallv1alpha1.Model{Spec: exampleModelSpec()}
	m.Spec.ProvisioningTimeout = metav1.Duration{Duration: 20 * time.Minute}
	meta.SetStatusCondition(&m.Status.Conditions, metav1.Condition{
		Type: squallv1alpha1.ConditionProvisioning, Status: metav1.ConditionFalse,
		Reason: squallv1alpha1.ReasonNoCapacity, Message: "dstack run r1: no offers",
	})

	reportProvisioningTimeout(logr.Discard(), Action{ProvisioningTimedOut: true}, m)

	c := meta.FindStatusCondition(m.Status.Conditions, squallv1alpha1.ConditionHealthy)
	if c == nil || !strings.Contains(c.Message, "20m0s") || !strings.Contains(c.Message, "no offers") {
		t.Fatalf("Healthy = %+v, want a message naming 20m0s and the last failure", c)
	}
}
