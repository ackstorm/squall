// SPDX-License-Identifier: MIT

package squall

import (
	"testing"

	squallv1alpha1 "github.com/ackstorm/squall/api/squall/v1alpha1"
	"github.com/ackstorm/squall/internal/dstack"
)

func TestReplicaStatus_CarriesTheInstanceID(t *testing.T) {
	got := replicaStatus(&dstack.ReplicaEndpoint{Host: "h", SSHPort: 2, User: "root", ServicePort: 8000, InstanceID: "31337"})
	want := squallv1alpha1.ReplicaEndpoint{Host: "h", SSHPort: 2, User: "root", ServicePort: 8000, InstanceID: "31337"}
	if got == nil || *got != want {
		t.Fatalf("replicaStatus = %+v, want %+v", got, want)
	}
}
