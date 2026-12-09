// SPDX-License-Identifier: MIT

package dstack_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ackstorm/squall/internal/clock"
	"github.com/ackstorm/squall/internal/dstack"
	"github.com/ackstorm/squall/internal/dstack/mock"
)

// secs is a *time.Duration literal helper: an ApplyRequest distinguishes
// "send this value" from "send no idle_duration key at all" (D156), so
// every test that means the former has to say so explicitly.
func secs(d time.Duration) *time.Duration { return &d }

func TestHTTPClient_Apply_SendsIdleDuration(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == getPlanPath {
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = w.Write([]byte(`{"run_spec":{},"current_resource":null,"action":"create"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"abc","jobs":[],"run_spec":{"configuration":{"replicas":{"min":1,"max":1}}}}`))
	}))
	t.Cleanup(srv.Close)
	c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
	if _, err := c.Apply(context.Background(), dstack.ApplyRequest{Name: "qwen", Replicas: 1, Image: "img", Port: 8080, IdleDuration: secs(10 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	cfg := body["run_spec"].(map[string]any)["configuration"].(map[string]any)
	if cfg["idle_duration"] != float64(600) {
		t.Fatalf("idle_duration = %v", cfg["idle_duration"])
	}
}

// TestHTTPClient_Apply_SleepOmitsAbsentIdleDuration is D156's encoding
// guard, the mirror image of the explicit-zero one below. A run created by
// squall <= v0.1.4 stored NO idle_duration key; the sleep flip re-sends
// that run's stored configuration, and dstack refuses an active run whose
// submitted spec differs from the stored one in anything beyond replicas —
// so an added `idle_duration: 0` wedges the flip and the GPU bills on.
// A nil IdleDuration must therefore reach the wire as nothing at all.
//
// The assertion is on raw bytes: unmarshalling into a struct cannot tell
// "sent 0" from "sent nothing", which is the whole distinction under test.
func TestHTTPClient_Apply_SleepOmitsAbsentIdleDuration(t *testing.T) {
	var planBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case getPlanPath:
			planBody, _ = io.ReadAll(r.Body)
			_, _ = w.Write([]byte(`{"run_spec":{},"current_resource":null,"action":"create"}`))
		case applyPath:
			_, _ = w.Write([]byte(`{"id":"abc","jobs":[],"run_spec":{"configuration":{"replicas":{"min":0,"max":0}}}}`))
		}
	}))
	t.Cleanup(srv.Close)
	c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
	if _, err := c.Apply(context.Background(), dstack.ApplyRequest{
		Name: "qwen", Replicas: 0, Image: "img", Port: 8080, IdleDuration: nil,
	}); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(planBody, []byte(`"idle_duration"`)) {
		t.Fatalf("sleep plan body carries an idle_duration the stored run never had.\n"+
			"dstack answers 400 \"Cannot override active run\" and the Model stays awake (D156).\nbody = %s", planBody)
	}
}

// TestHTTPClient_Apply_SendsExplicitIdleDurationZero is D166's guard. A Go
// zero used to serialize as an ABSENT key, and dstack reads an absent
// idle_duration as "apply my default" — 5m for a run, 3d for a fleet. The
// assertion is on raw bytes on purpose: unmarshalling into a struct with a
// *int field cannot tell "sent 0" from "sent nothing".
func TestHTTPClient_Apply_SendsExplicitIdleDurationZero(t *testing.T) {
	var planBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case getPlanPath:
			planBody, _ = io.ReadAll(r.Body)
			_, _ = w.Write([]byte(`{"run_spec":{},"current_resource":null,"action":"create"}`))
		case applyPath:
			_, _ = w.Write([]byte(`{"id":"abc","jobs":[],"run_spec":{"configuration":{"replicas":{"min":1,"max":1}}}}`))
		}
	}))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
	if _, err := c.Apply(context.Background(), dstack.ApplyRequest{
		Name: "qwen", Replicas: 1, Image: "img", Port: 8080, IdleDuration: secs(0),
	}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if !bytes.Contains(planBody, []byte(`"idle_duration":0`)) {
		t.Fatalf("run plan body does not carry an explicit idle_duration: 0.\n"+
			"An absent key makes dstack apply its own 5m run default (D166).\nbody = %s", planBody)
	}
}

// TestHTTPClient_EnsureFleet_SendsExplicitIdleDurationZero is the same
// guard on the fleet path, where the default squall would inherit is
// THREE DAYS of paid idle instance.
func TestHTTPClient_EnsureFleet_SendsExplicitIdleDurationZero(t *testing.T) {
	var planBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/project/main/fleets/get":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"detail":[{"code":"resource_not_exists"}]}`))
		case "/api/project/main/fleets/get_plan":
			planBody, _ = io.ReadAll(r.Body)
			_, _ = w.Write([]byte(`{"spec":{"configuration":{"type":"fleet","name":"squall-auto-vastai","nodes":"0.."}}}`))
		case "/api/project/main/fleets/apply":
			_, _ = w.Write([]byte(`{"id":"f1","name":"squall-auto-vastai"}`))
		}
	}))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
	if err := c.EnsureFleet(context.Background(), dstack.FleetSpec{
		Name: "squall-auto-vastai", Backends: []string{"vastai"}, IdleDuration: 0,
	}); err != nil {
		t.Fatalf("EnsureFleet: %v", err)
	}

	if !bytes.Contains(planBody, []byte(`"idle_duration":0`)) {
		t.Fatalf("fleet plan body does not carry an explicit idle_duration: 0.\n"+
			"An absent key makes dstack apply its own THREE DAY fleet default (D166).\nbody = %s", planBody)
	}
}

func TestHTTPClient_Apply_SendsMaxDuration(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == getPlanPath {
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = w.Write([]byte(`{"run_spec":{},"current_resource":null,"action":"create"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"abc","jobs":[],"run_spec":{"configuration":{"replicas":{"min":1,"max":1}}}}`))
	}))
	t.Cleanup(srv.Close)
	c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
	if _, err := c.Apply(context.Background(), dstack.ApplyRequest{Name: "qwen", Replicas: 1, Image: "img", Port: 8080, MaxDuration: 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	cfg := body["run_spec"].(map[string]any)["configuration"].(map[string]any)
	if cfg["max_duration"] != "86400s" {
		t.Fatalf("max_duration = %v", cfg["max_duration"])
	}
}

func TestHTTPClient_Apply_OmitsMaxDurationWhenZero(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == getPlanPath {
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = w.Write([]byte(`{"run_spec":{},"current_resource":null,"action":"create"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"abc","jobs":[],"run_spec":{"configuration":{"replicas":{"min":1,"max":1}}}}`))
	}))
	t.Cleanup(srv.Close)
	c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
	if _, err := c.Apply(context.Background(), dstack.ApplyRequest{Name: "qwen", Replicas: 1, Image: "img", Port: 8080}); err != nil {
		t.Fatal(err)
	}
	cfg := body["run_spec"].(map[string]any)["configuration"].(map[string]any)
	if _, ok := cfg["max_duration"]; ok {
		t.Fatalf("max_duration unexpectedly present")
	}
}

const getPlanPath = "/api/project/main/runs/get_plan"
const applyPath = "/api/project/main/runs/apply"
const fleetGetPath = "/api/project/main/fleets/get"

func TestHTTPClient_Get_DecodesStoredIdleDuration(t *testing.T) {
	for _, tc := range []struct {
		name, echo string
		want       *time.Duration
	}{
		{"stored value", `600`, secs(10 * time.Minute)},
		// nil, NOT zero: the sleep flip re-sends whatever this decodes to,
		// and zero would put a key on the wire the stored run never had.
		{"pre-upgrade run stores none", `null`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"abc","status":"running","jobs":[],"run_spec":{"run_name":"qwen","configuration":{"replicas":{"min":1,"max":1},"idle_duration":` + tc.echo + `}}}`))
			}))
			t.Cleanup(srv.Close)
			c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
			run, err := c.Get(context.Background(), "qwen")
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			switch {
			case tc.want == nil && run.IdleDuration != nil:
				t.Fatalf("IdleDuration = %v, want nil (absent key)", *run.IdleDuration)
			case tc.want != nil && (run.IdleDuration == nil || *run.IdleDuration != *tc.want):
				t.Fatalf("IdleDuration = %v, want %v", run.IdleDuration, *tc.want)
			}
		})
	}
}

// TestHTTPClient_Apply_IsTwoStepAndNeverForces walks the MEASURED apply
// contract: get_plan first, then apply echoing the server's own normalised
// run_spec back, with force always the literal false.
func TestHTTPClient_Apply_IsTwoStepAndNeverForces(t *testing.T) {
	var sawPlan, sawApply bool
	var applyBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case getPlanPath:
			sawPlan = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"run_spec":{"run_name":"qwen","configuration":{"replicas":{"min":1,"max":1}}},"current_resource":null,"action":"create"}`))
		case applyPath:
			sawApply = true
			if err := json.NewDecoder(r.Body).Decode(&applyBody); err != nil {
				t.Errorf("decode apply body: %v", err)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"11111111-1111-1111-1111-111111111111","submitted_at":"2026-08-27T09:00:00Z","status":"submitted","deployment_num":0,"jobs":[],"service":{"url":"/proxy/services/main/qwen/"},"run_spec":{"run_name":"qwen","configuration":{"replicas":{"min":1,"max":1}}}}`))
		default:
			t.Errorf("unexpected path %q — every run operation is POST under /api/project/{project}/runs/", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
	run, err := c.Apply(context.Background(), dstack.ApplyRequest{Name: "qwen", Replicas: 1, Image: "ollama/qwen", Port: 11434})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if !sawPlan || !sawApply {
		t.Fatalf("get_plan seen = %v, apply seen = %v; apply is a TWO-step flow", sawPlan, sawApply)
	}
	if force, ok := applyBody["force"]; !ok {
		t.Fatal("apply body has no `force` field: dstack requires it")
	} else if force != false {
		t.Fatalf("force = %v, want false — squall NEVER forces (AC13)", force)
	}
	if run.RunID != "11111111-1111-1111-1111-111111111111" {
		t.Errorf("RunID = %q, want dstack's own run id", run.RunID)
	}
	if run.ServiceURL != "/proxy/services/main/qwen/" {
		t.Errorf("ServiceURL = %q, want the service proxy path", run.ServiceURL)
	}
	if run.Replicas != 1 {
		t.Errorf("Replicas = %d, want 1 read from run_spec.configuration.replicas.min", run.Replicas)
	}
}

// TestHTTPClient_Apply_RoundTripsCurrentResourceVerbatim is F18's CAS:
// dstack compares the WHOLE previous Run, so anything the client drops on
// decode would corrupt the comparison and turn a legitimate flip into a
// permanent conflict.
func TestHTTPClient_Apply_RoundTripsCurrentResourceVerbatim(t *testing.T) {
	const stored = `{"id":"abc","some_field_squall_does_not_model":42,"jobs":[]}`
	var sent json.RawMessage

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/project/main/runs/get":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(stored))
		case getPlanPath:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"run_spec":{},"current_resource":null,"action":"update"}`))
		case applyPath:
			var body struct {
				Plan struct {
					CurrentResource json.RawMessage `json:"current_resource"`
				} `json:"plan"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			sent = body.Plan.CurrentResource
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"abc","jobs":[],"run_spec":{"configuration":{"replicas":{"min":0,"max":0}}}}`))
		}
	}))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
	prev, err := c.Get(context.Background(), "qwen")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if _, err := c.Apply(context.Background(), dstack.ApplyRequest{Name: "qwen", Replicas: 0, Image: "img", Port: 8080, Current: prev}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(sent, &got); err != nil {
		t.Fatalf("current_resource was not sent as an object: %v (raw %q)", err, sent)
	}
	if got["some_field_squall_does_not_model"] != float64(42) {
		t.Fatalf("current_resource = %s; a field squall does not model was DROPPED, which corrupts dstack's whole-object CAS", sent)
	}
}

// TestClient_Authorize_AllMethods is the fourth load-bearing invariant: a
// reviewer's mutation commented out the c.authorize(...) call in Get, Delete
// and ListRuns and the whole suite stayed green, because the fake's
// run-management routes enforced no auth at all. This test inspects the
// wire header directly with a recording handler, so it fails on that
// mutation regardless of what the fake does or doesn't enforce.
func TestClient_Authorize_AllMethods(t *testing.T) {
	const token = "the-expected-token"
	want := "Bearer " + token
	var gotAuth string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case getPlanPath:
			_, _ = w.Write([]byte(`{"run_spec":{},"current_resource":null,"action":"create"}`))
		case "/api/runs/list":
			_, _ = w.Write([]byte(`[]`))
		case "/api/project/main/runs/delete":
			_, _ = w.Write([]byte(`{}`))
		default:
			_, _ = w.Write([]byte(`{"id":"run-x","jobs":[],"run_spec":{"run_name":"qwen","configuration":{"replicas":{"min":1,"max":1}}}}`))
		}
	}))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", token, srv.Client())
	ctx := context.Background()

	tests := []struct {
		name string
		call func() error
	}{
		{"Apply", func() error {
			_, err := c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 1})
			return err
		}},
		{"Get", func() error {
			_, err := c.Get(ctx, "qwen")
			return err
		}},
		{"Delete", func() error {
			return c.Delete(ctx, "qwen")
		}},
		{"ListRuns", func() error {
			_, err := c.ListRuns(ctx)
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotAuth = ""
			if err := tt.call(); err != nil {
				t.Fatalf("%s: %v", tt.name, err)
			}
			if gotAuth != want {
				t.Fatalf("%s: Authorization header = %q, want %q", tt.name, gotAuth, want)
			}
		})
	}
}

// TestClient_Apply_Success proves the happy path: a plain Apply against the
// real fake, over real HTTP, returns the run state dstack reports.
func TestClient_Apply_Success(t *testing.T) {
	srv := httptest.NewServer(mock.NewHTTPServer(mock.New(), mock.ValidToken))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", mock.ValidToken, nil)
	run, err := c.Apply(context.Background(), dstack.ApplyRequest{Name: "qwen", Replicas: 1})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if run.Replicas != 1 || run.DeploymentNum != 1 || run.RunID == "" {
		t.Fatalf("Apply returned %+v, want replicas=1 deploymentNum=1 non-empty RunID", run)
	}
}

// TestClient_Apply_StaleCurrent_MapsToErrResourceChanged is the second
// load-bearing invariant: the losing side of a CAS race (F18) must surface
// as ErrResourceChanged, never retried with force (§5.2, AC13).
func TestClient_Apply_StaleCurrent_MapsToErrResourceChanged(t *testing.T) {
	srv := httptest.NewServer(mock.NewHTTPServer(mock.New(), mock.ValidToken))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", mock.ValidToken, nil)
	ctx := context.Background()

	run, err := c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 1})
	if err != nil {
		t.Fatalf("first Apply: %v", err)
	}

	// Two concurrent flips computed against the same base — AC13's drill.
	stale := *run
	if _, err := c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 0, Current: run}); err != nil {
		t.Fatalf("winning flip must succeed: %v", err)
	}
	_, err = c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 1, Current: &stale})
	if !errors.Is(err, dstack.ErrResourceChanged) {
		t.Fatalf("F18: the loser must get ErrResourceChanged, got %v", err)
	}
}

// TestClient_Get_UnknownRun_MapsToErrNotFound covers the never-registered
// half of ErrNotFound.
func TestClient_Get_UnknownRun_MapsToErrNotFound(t *testing.T) {
	srv := httptest.NewServer(mock.NewHTTPServer(mock.New(), mock.ValidToken))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", mock.ValidToken, nil)
	_, err := c.Get(context.Background(), "no-such-service")
	if !errors.Is(err, dstack.ErrNotFound) {
		t.Fatalf("Get(unknown): got %v, want ErrNotFound", err)
	}
}

// TestClient_Get_TerminalRun_ReportsStatusNotErrNotFound is F20 as MEASURED
// (§9.4): a terminated run still answers Get successfully — it is NOT
// ErrNotFound, unlike this client's earlier, invented assumption. Status is
// what tells dead apart from asleep.
func TestClient_Get_TerminalRun_ReportsStatusNotErrNotFound(t *testing.T) {
	fake := mock.New()
	srv := httptest.NewServer(mock.NewHTTPServer(fake, mock.ValidToken))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", mock.ValidToken, nil)
	if _, err := c.Apply(context.Background(), dstack.ApplyRequest{Name: "qwen", Replicas: 1}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	fake.Terminate("qwen")

	run, err := c.Get(context.Background(), "qwen")
	if err != nil {
		t.Fatalf("F20: Get on a terminal run must succeed (measured §9.4), got error %v", err)
	}
	if !run.IsTerminal() {
		t.Fatalf("F20: Get on a terminal run returned %+v, want IsTerminal() true", run)
	}
}

func TestClient_Get_DecodesTerminalProvisioningFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"failed-run","status":"failed","deployment_num":2,
			"status_message":"Failed to start job",
			"termination_reason":"job_failed",
			"latest_job_submission":{
				"deployment_num":2,"status":"failed",
				"termination_reason":"failed_to_start_due_to_no_capacity",
				"termination_reason_message":"{\"error\":\"insufficient_credit\"}: 429 Too Many Requests"
			},
			"jobs":[],
			"run_spec":{"run_name":"qwen","configuration":{"replicas":{"min":0,"max":0}}}
		}`))
	}))
	t.Cleanup(srv.Close)

	run, err := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client()).Get(context.Background(), "qwen")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if run.ProvisioningFailure == nil {
		t.Fatal("ProvisioningFailure = nil, want latest terminal job failure")
	}
	if run.ProvisioningFailure.RunID != "failed-run" ||
		run.ProvisioningFailure.Reason != "failed_to_start_due_to_no_capacity" ||
		run.ProvisioningFailure.Message != `{"error":"insufficient_credit"}: 429 Too Many Requests` {
		t.Fatalf("ProvisioningFailure = %+v", run.ProvisioningFailure)
	}
}

// TestClient_Get_Success proves Get reflects live state over the wire.
// TestClient_Get_ReadsReplicasFromMin covers an asymmetric {min,max} that
// squall's own fixed-replica client never produces but a real server's
// response shape allows in general. decodeRun must read Replicas from Min,
// not Max — the two only ever coincide in this suite's other fixtures
// (squall always submits a fixed count), which would otherwise leave that
// choice unfalsified.
func TestClient_Get_ReadsReplicasFromMin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","jobs":[],"run_spec":{"run_name":"qwen","configuration":{"replicas":{"min":0,"max":3}}}}`))
	}))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
	run, err := c.Get(context.Background(), "qwen")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if run.Replicas != 0 {
		t.Fatalf("Replicas = %d, want 0 read from replicas.min (not max=3)", run.Replicas)
	}
}

func TestClient_Get_Success(t *testing.T) {
	srv := httptest.NewServer(mock.NewHTTPServer(mock.New(), mock.ValidToken))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", mock.ValidToken, nil)
	ctx := context.Background()
	applied, err := c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 1})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	got, err := c.Get(ctx, "qwen")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.RunID != applied.RunID || got.DeploymentNum != applied.DeploymentNum || got.Replicas != applied.Replicas {
		t.Fatalf("Get returned %+v, want %+v", got, applied)
	}
}

// TestClient_Delete_Success proves the happy path removes the run: a Get
// afterward must be ErrNotFound.
func TestClient_Delete_Success(t *testing.T) {
	srv := httptest.NewServer(mock.NewHTTPServer(mock.New(), mock.ValidToken))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", mock.ValidToken, nil)
	ctx := context.Background()
	if _, err := c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 1}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	// D56: real dstack refuses to delete a run that is not terminal, so the
	// happy path is stop-then-delete. Delete alone answers 400.
	if err := c.Stop(ctx, "qwen"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := c.Delete(ctx, "qwen"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := c.Get(ctx, "qwen"); !errors.Is(err, dstack.ErrNotFound) {
		t.Fatalf("Get after Delete: got %v, want ErrNotFound", err)
	}
}

// TestClient_Delete_AlreadyAbsent_MapsToErrNotFound documents the chosen
// idempotency contract: Delete on a run the server has never seen surfaces
// ErrNotFound rather than being swallowed into a nil "success".
func TestClient_Delete_AlreadyAbsent_MapsToErrNotFound(t *testing.T) {
	srv := httptest.NewServer(mock.NewHTTPServer(mock.New(), mock.ValidToken))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", mock.ValidToken, nil)
	err := c.Delete(context.Background(), "no-such-service")
	if !errors.Is(err, dstack.ErrNotFound) {
		t.Fatalf("Delete(absent): got %v, want ErrNotFound", err)
	}
}

// TestClient_ListRuns_ExcludesTerminalRuns backs the reconcile loop's orphan
// diff (§5.2). ListRuns asks for active runs only, so a terminal run, which
// dstack keeps listed otherwise, never reaches the caller.
func TestClient_ListRuns_ExcludesTerminalRuns(t *testing.T) {
	fake := mock.New()
	srv := httptest.NewServer(mock.NewHTTPServer(fake, mock.ValidToken))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", mock.ValidToken, nil)
	ctx := context.Background()
	if _, err := c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 1}); err != nil {
		t.Fatalf("Apply(qwen): %v", err)
	}
	if _, err := c.Apply(ctx, dstack.ApplyRequest{Name: "llama", Replicas: 0}); err != nil {
		t.Fatalf("Apply(llama): %v", err)
	}
	if _, err := c.Apply(ctx, dstack.ApplyRequest{Name: "dead", Replicas: 1}); err != nil {
		t.Fatalf("Apply(dead): %v", err)
	}
	fake.Terminate("dead")

	runs, err := c.ListRuns(ctx)
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs) != 2 {
		t.Fatalf("ListRuns: got %d runs, want 2 (terminal runs are not requested): %+v", len(runs), runs)
	}
	for _, r := range runs {
		if r.Name == "dead" {
			t.Fatalf("ListRuns returned the terminal run: %+v", r)
		}
	}
}

// listStub answers /api/runs/list with the given run bodies and records the
// request body it received.
func listStub(t *testing.T, runs []string) (*dstack.HTTPClient, *[]byte) {
	t.Helper()
	var got []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte("[" + strings.Join(runs, ",") + "]"))
	}))
	t.Cleanup(srv.Close)
	return dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client()), &got
}

func stubRuns(n int) []string {
	runs := make([]string, n)
	for i := range runs {
		runs[i] = fmt.Sprintf(`{"id":"id%d","status":"running","run_spec":{"run_name":"r%d","configuration":{}}}`, i, i)
	}
	return runs
}

// The marshalled body is asserted, not a decoded struct: a decoded struct
// passes even when a key is absent (D166).
func TestClient_ListRuns_SendsOnlyActiveAndLimit(t *testing.T) {
	c, body := listStub(t, stubRuns(1))
	if _, err := c.ListRuns(context.Background()); err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	for _, want := range []string{`"only_active":true`, `"limit":100`} {
		if !bytes.Contains(*body, []byte(want)) {
			t.Fatalf("list request body lacks %s: %s", want, *body)
		}
	}
}

// pagedFake serves n active runs from the fake over HTTP and records every
// list request body. step is how far the fake clock moves after every
// `every` applies; every 0 gives all runs the same submitted_at.
func pagedFake(t *testing.T, n int, step time.Duration, every int) (*dstack.HTTPClient, *[][]byte) {
	t.Helper()
	fake := mock.New()
	clk := clock.NewFakeClock(time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC))
	fake.SetClock(clk)
	var bodies [][]byte
	h := mock.NewHTTPServer(fake, mock.ValidToken)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/runs/list" {
			b, _ := io.ReadAll(r.Body)
			bodies = append(bodies, b)
			r.Body = io.NopCloser(bytes.NewReader(b))
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	for i := 0; i < n; i++ {
		fake.MustApply(t, mock.ApplyRequest{Name: fmt.Sprintf("run-%03d", i), Replicas: 1})
		if every > 0 && (i+1)%every == 0 {
			clk.Advance(step)
		}
	}
	return dstack.NewHTTPClient(srv.URL, "main", mock.ValidToken, srv.Client()), &bodies
}

func assertCompleteNoDuplicates(t *testing.T, runs []dstack.Run, n int) {
	t.Helper()
	seen := map[string]bool{}
	for _, r := range runs {
		if seen[r.Name] {
			t.Fatalf("run %q listed twice", r.Name)
		}
		seen[r.Name] = true
	}
	if len(runs) != n || len(seen) != n {
		t.Fatalf("got %d runs (%d distinct), want %d", len(runs), len(seen), n)
	}
}

func TestClient_ListRuns_PagesThroughEveryActiveRun(t *testing.T) {
	c, bodies := pagedFake(t, 250, time.Second, 1)
	runs, err := c.ListRuns(context.Background())
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	assertCompleteNoDuplicates(t, runs, 250)
	if len(*bodies) != 3 {
		t.Fatalf("250 runs took %d requests, want 3", len(*bodies))
	}
}

// Runs sharing a submitted_at across a page boundary are the case a
// timestamp-only cursor loses or repeats: 7 runs per timestamp, so a group
// straddles run 100 and run 200.
func TestClient_ListRuns_EqualSubmittedAtAcrossPageBoundary(t *testing.T) {
	c, _ := pagedFake(t, 250, time.Second, 7)
	runs, err := c.ListRuns(context.Background())
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	assertCompleteNoDuplicates(t, runs, 250)
}

func TestClient_ListRuns_AllRunsSameSubmittedAt(t *testing.T) {
	c, _ := pagedFake(t, 250, 0, 0)
	runs, err := c.ListRuns(context.Background())
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	assertCompleteNoDuplicates(t, runs, 250)
}

// pageStub serves 100-run pages whose submitted_at string is not what
// time.Time would re-format to, so only the raw value passes the assertion.
// After `pages` full pages it serves an empty one.
func pageStub(t *testing.T, pages int) (*dstack.HTTPClient, *[]string) {
	t.Helper()
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		page := len(bodies) - 1
		runs := make([]string, 0, 100)
		for i := 0; i < 100 && page < pages; i++ {
			runs = append(runs, fmt.Sprintf(
				`{"id":"id-%d-%d","status":"running","submitted_at":"2026-01-02T03:04:05.1234567+00:00","run_spec":{"run_name":"r%d-%d","configuration":{}}}`,
				page, i, page, i))
		}
		_, _ = w.Write([]byte("[" + strings.Join(runs, ",") + "]"))
	}))
	t.Cleanup(srv.Close)
	return dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client()), &bodies
}

func TestClient_ListRuns_SendsCursorFromLastRunOfPage(t *testing.T) {
	c, bodies := pageStub(t, 1)
	runs, err := c.ListRuns(context.Background())
	if err != nil || len(runs) != 100 {
		t.Fatalf("ListRuns: %d runs, err %v", len(runs), err)
	}
	if len(*bodies) != 2 {
		t.Fatalf("got %d requests, want 2", len(*bodies))
	}
	if strings.Contains((*bodies)[0], "prev_") {
		t.Fatalf("first request carries a cursor: %s", (*bodies)[0])
	}
	for _, want := range []string{
		`"only_active":true`, `"limit":100`,
		`"prev_submitted_at":"2026-01-02T03:04:05.1234567+00:00"`,
		`"prev_run_id":"id-0-99"`,
	} {
		if !strings.Contains((*bodies)[1], want) {
			t.Fatalf("second request lacks %s: %s", want, (*bodies)[1])
		}
	}
}

// A server that ignores the cursor returns the same full page forever.
func TestClient_ListRuns_CursorThatDoesNotAdvanceIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("[" + strings.Join(stubRuns(100), ",") + "]"))
	}))
	t.Cleanup(srv.Close)
	c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
	done := make(chan error, 1)
	go func() { _, err := c.ListRuns(context.Background()); done <- err }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "did not advance") {
			t.Fatalf("got %v, want a did-not-advance error", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ListRuns did not return against a server that ignores the cursor")
	}
}

// A server whose pages never end is cut off by the page cap.
func TestClient_ListRuns_PageCapIsAnError(t *testing.T) {
	c, bodies := pageStub(t, 1000)
	if _, err := c.ListRuns(context.Background()); err == nil || !strings.Contains(err.Error(), "pages") {
		t.Fatalf("got %v, want a page-cap error", err)
	}
	if len(*bodies) != 50 {
		t.Fatalf("made %d requests, want 50", len(*bodies))
	}
}

func TestClient_ListRuns_JustUnderAFullPageIsFine(t *testing.T) {
	c, _ := listStub(t, stubRuns(99))
	runs, err := c.ListRuns(context.Background())
	if err != nil || len(runs) != 99 {
		t.Fatalf("ListRuns with 99 runs: got %d runs, err %v", len(runs), err)
	}
}

// A colleague's run with max_duration "off" must not fail the sweep.
func TestClient_ListRuns_ForeignOffMaxDurationDoesNotPoisonList(t *testing.T) {
	foreign := `{"id":"f","status":"running","run_spec":{"run_name":"theirs","configuration":{"max_duration":"off"}}}`
	c, _ := listStub(t, []string{stubRuns(1)[0], foreign})
	runs, err := c.ListRuns(context.Background())
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs) != 2 || runs[1].Name != "theirs" || runs[1].MaxDuration != 0 {
		t.Fatalf("ListRuns: got %+v", runs)
	}
}

// TestClient_UnexpectedStatus_ReturnsError covers a status the fake never
// returns but a real server or intermediary might.
func TestClient_UnexpectedStatus_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", "test-token", nil)
	_, err := c.Get(context.Background(), "qwen")
	if err == nil {
		t.Fatal("Get against a 500: got nil error, want non-nil")
	}
	if errors.Is(err, dstack.ErrNotFound) || errors.Is(err, dstack.ErrResourceChanged) {
		t.Fatalf("a 500 must not be mistaken for a mapped sentinel, got %v", err)
	}
}

// TestClient_MalformedResponseBody_ReturnsError covers the decode-error path
// when the server answers 200 with a body that isn't valid JSON.
func TestClient_MalformedResponseBody_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{not json"))
	}))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", "test-token", nil)
	if _, err := c.Get(context.Background(), "qwen"); err == nil {
		t.Fatal("Get with a malformed 200 body: got nil error, want non-nil")
	}
}

// TestClient_InvalidBaseURL_ReturnsBuildError covers the request-construction
// error path shared by every method: a baseURL that cannot form a valid
// request (a raw control character in the URL) must surface as an error
// rather than panic or hang.
func TestClient_InvalidBaseURL_ReturnsBuildError(t *testing.T) {
	c := dstack.NewHTTPClient("http://\x7f", "main", "test-token", nil)
	ctx := context.Background()

	if _, err := c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 1}); err == nil {
		t.Error("Apply with an invalid base URL: got nil error")
	}
	if _, err := c.Get(ctx, "qwen"); err == nil {
		t.Error("Get with an invalid base URL: got nil error")
	}
	if err := c.Delete(ctx, "qwen"); err == nil {
		t.Error("Delete with an invalid base URL: got nil error")
	}
	if _, err := c.ListRuns(ctx); err == nil {
		t.Error("ListRuns with an invalid base URL: got nil error")
	}
}

// erroringRoundTripper always fails the request, simulating a transport
// failure (closed connection, DNS error) rather than a server-side status.
type erroringRoundTripper struct{}

func (erroringRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("simulated transport failure")
}

// TestClient_TransportError_IsNotMistakenForSentinel covers the
// c.httpClient.Do(...) err != nil branch in all four methods: a transport
// failure must be returned as an error, and MUST NOT be confused with
// ErrNotFound or ErrResourceChanged. Phase 7's sleep path treats an
// unreachable answer as "stay awake" — never as "assume idle" — so a
// network failure being misread as a mapped sentinel would be a
// wake-vs-sleep safety bug, not just a wrong error message.
func TestClient_TransportError_IsNotMistakenForSentinel(t *testing.T) {
	c := dstack.NewHTTPClient("http://example.invalid", "main", "test-token", &http.Client{Transport: erroringRoundTripper{}})
	ctx := context.Background()

	tests := []struct {
		name string
		call func() error
	}{
		{"Apply", func() error {
			_, err := c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 1})
			return err
		}},
		{"Get", func() error {
			_, err := c.Get(ctx, "qwen")
			return err
		}},
		{"Delete", func() error {
			return c.Delete(ctx, "qwen")
		}},
		{"ListRuns", func() error {
			_, err := c.ListRuns(ctx)
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			if err == nil {
				t.Fatal("got nil error, want a transport error")
			}
			if errors.Is(err, dstack.ErrNotFound) || errors.Is(err, dstack.ErrResourceChanged) {
				t.Fatalf("a transport failure must never be mistaken for a mapped sentinel, got %v", err)
			}
		})
	}
}

// TestClient_ImplementsInterface is a compile-time-flavored check that
// HTTPClient satisfies Client — the interface the controller depends on.
func TestClient_ImplementsInterface(t *testing.T) {
	var _ dstack.Client = dstack.NewHTTPClient("http://example.invalid", "main", "token", nil)
}

// TestHTTPClient_BackendConfigured walks D67's MEASURED contract: config_info
// returns 200 when the backend is configured, 400 when it is not, and any
// other status is OUR ignorance, not a verdict on the backend.
func TestHTTPClient_BackendConfigured(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		want    bool
		wantErr bool
	}{
		{name: "200 is configured", status: http.StatusOK, body: `{}`, want: true},
		{name: "400 is not configured (D67)", status: http.StatusBadRequest, body: `{"detail":[{"msg":"no such backend","code":"error"}]}`, want: false},
		{name: "500 is not a verdict, it's an unknown", status: http.StatusInternalServerError, body: `boom`, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if want := "/api/project/main/backends/vastai/config_info"; r.URL.Path != want {
					t.Errorf("path = %q, want %q", r.URL.Path, want)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(srv.Close)

			c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
			got, err := c.BackendConfigured(context.Background(), "vastai")
			if tc.wantErr {
				if err == nil {
					t.Fatal("BackendConfigured: got nil error, want one")
				}
				return
			}
			if err != nil {
				t.Fatalf("BackendConfigured: %v", err)
			}
			if got != tc.want {
				t.Fatalf("BackendConfigured = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestHTTPClient_HasFleetFor walks D58's MEASURED contract: fleets/list
// returns an array of fleets; only "active" ones count, and a fleet with no
// backends listed in its configuration admits any backend.
func TestHTTPClient_HasFleetFor(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		backend string
		want    bool
	}{
		{
			name:    "active fleet with no backend restriction admits anything",
			body:    `[{"status":"active","spec":{"configuration":{"backends":[]}}}]`,
			backend: "vastai",
			want:    true,
		},
		{
			name:    "active fleet scoped to a different backend does not admit vastai",
			body:    `[{"status":"active","spec":{"configuration":{"backends":["aws"]}}}]`,
			backend: "vastai",
			want:    false,
		},
		{
			name:    "active fleet scoped to the requested backend admits it",
			body:    `[{"status":"active","spec":{"configuration":{"backends":["vastai"]}}}]`,
			backend: "vastai",
			want:    true,
		},
		{
			name:    "terminated fleet does not count even if it would otherwise admit",
			body:    `[{"status":"terminated","spec":{"configuration":{"backends":[]}}}]`,
			backend: "vastai",
			want:    false,
		},
		{
			name:    "empty fleet list",
			body:    `[]`,
			backend: "vastai",
			want:    false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if want := "/api/project/main/fleets/list"; r.URL.Path != want {
					t.Errorf("path = %q, want %q", r.URL.Path, want)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(srv.Close)

			c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
			got, err := c.HasFleetFor(context.Background(), tc.backend)
			if err != nil {
				t.Fatalf("HasFleetFor: %v", err)
			}
			if got != tc.want {
				t.Fatalf("HasFleetFor(%q) = %v, want %v", tc.backend, got, tc.want)
			}
		})
	}
}

// TestHTTPClient_HasFleetFor_MalformedBody proves a decode failure surfaces
// as an error (fail-open happens at the preflight layer, not by silently
// treating "can't parse this" as "no fleet").
func TestHTTPClient_HasFleetFor_MalformedBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`not json`))
	}))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
	if _, err := c.HasFleetFor(context.Background(), "vastai"); err == nil {
		t.Fatal("HasFleetFor: got nil error for a malformed body, want one")
	}
}

// TestFleetName is a pure function: two callers naming the same backend must
// land on the identical fleet (docs/references/dstack-real-api.md §9.8).
func TestFleetName(t *testing.T) {
	if got, want := dstack.FleetName("vastai"), "squall-auto-vastai"; got != want {
		t.Fatalf("FleetName(%q) = %q, want %q", "vastai", got, want)
	}
	first := dstack.FleetName("vastai")
	if second := dstack.FleetName("vastai"); first != second {
		t.Fatalf("FleetName is not deterministic: %q then %q", first, second)
	}
}

// TestHTTPClient_EnsureFleet_AlreadyExists proves the create-only, level-
// triggered contract (LIVE-7/D83): if fleets/get already answers the fleet,
// EnsureFleet must not touch get_plan or apply at all.
func TestHTTPClient_EnsureFleet_AlreadyExists(t *testing.T) {
	var sawGet bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case fleetGetPath:
			sawGet = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"squall-auto-vastai","status":"active"}`))
		default:
			t.Errorf("unexpected path %q — an existing fleet must not be re-planned or re-applied", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
	if err := c.EnsureFleet(context.Background(), dstack.FleetSpec{
		Name:     "squall-auto-vastai",
		Backends: []string{"vastai"},
	}); err != nil {
		t.Fatalf("EnsureFleet: %v", err)
	}
	if !sawGet {
		t.Fatal("fleets/get was never called")
	}
}

// TestHTTPClient_EnsureFleet_CreatesWhenMissing walks the create path: a
// fleets/get resource_not_exists (D67-style body, measured live against a
// running dstack server) must fall through to get_plan then apply, echoing
// the server's effective_spec back and never setting force.
func TestHTTPClient_EnsureFleet_CreatesWhenMissing(t *testing.T) {
	var sawGet, sawPlan, sawApply bool
	var applyBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case fleetGetPath:
			sawGet = true
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"detail":[{"msg":"Resource not found","code":"resource_not_exists"}]}`))
		case "/api/project/main/fleets/get_plan":
			sawPlan = true
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode get_plan body: %v", err)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"spec":{"configuration":{"type":"fleet","name":"squall-auto-vastai","nodes":"0..","backends":["vastai"]}},"effective_spec":{"configuration":{"type":"fleet","name":"squall-auto-vastai","nodes":"0..2","backends":["vastai"]}}}`))
		case "/api/project/main/fleets/apply":
			sawApply = true
			if err := json.NewDecoder(r.Body).Decode(&applyBody); err != nil {
				t.Errorf("decode apply body: %v", err)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"squall-auto-vastai","status":"active"}`))
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
	if err := c.EnsureFleet(context.Background(), dstack.FleetSpec{
		Name:     "squall-auto-vastai",
		Backends: []string{"vastai"},
	}); err != nil {
		t.Fatalf("EnsureFleet: %v", err)
	}
	if !sawGet || !sawPlan || !sawApply {
		t.Fatalf("saw get=%v plan=%v apply=%v, want all three", sawGet, sawPlan, sawApply)
	}
	if force, ok := applyBody["force"].(bool); !ok || force {
		t.Fatalf("apply body force = %v, want literal false — squall never sends force (AC13)", applyBody["force"])
	}
	plan, _ := applyBody["plan"].(map[string]any)
	spec, _ := plan["spec"].(map[string]any)
	config, _ := spec["configuration"].(map[string]any)
	if nodes, _ := config["nodes"].(string); nodes != "0..2" {
		t.Fatalf("apply echoed nodes = %q, want the server's own effective_spec (\"0..2\"), not the request's", nodes)
	}
}

// TestHTTPClient_EnsureFleet_GetErrorPropagates proves a transport failure
// on fleets/get is not mistaken for "does not exist": only ErrNotFound falls
// through to create.
func TestHTTPClient_EnsureFleet_GetErrorPropagates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case fleetGetPath:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`boom`))
		default:
			t.Errorf("unexpected path %q — a non-not-found error must not fall through to create", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)

	c := dstack.NewHTTPClient(srv.URL, "main", "tok", srv.Client())
	if err := c.EnsureFleet(context.Background(), dstack.FleetSpec{
		Name:     "squall-auto-vastai",
		Backends: []string{"vastai"},
	}); err == nil {
		t.Fatal("EnsureFleet: got nil error, want the fleets/get failure propagated")
	}
}

// The env a run is applied with reaches the fake over the wire, comes back on
// get and list, and is part of the active-run override comparison: the reaper's
// ownership stamp rides on it.
func TestClient_EnvRoundTripsAndIsPartOfTheOverrideCheck(t *testing.T) {
	fake := mock.New()
	srv := httptest.NewServer(mock.NewHTTPServer(fake, mock.ValidToken))
	t.Cleanup(srv.Close)
	c := dstack.NewHTTPClient(srv.URL, "main", mock.ValidToken, nil)
	ctx := context.Background()

	env := map[string]string{"SQUALL_MODEL_UID": "uid-1"}
	run, err := c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 1, Env: env})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	got, err := c.Get(ctx, "qwen")
	if err != nil || got.Env["SQUALL_MODEL_UID"] != "uid-1" {
		t.Fatalf("Get env = %v, err %v, want the stamp echoed", got.Env, err)
	}
	listed, err := c.ListRuns(ctx)
	if err != nil || len(listed) != 1 || listed[0].Env["SQUALL_MODEL_UID"] != "uid-1" {
		t.Fatalf("ListRuns = %+v, err %v, want the stamp echoed", listed, err)
	}
	if _, err := c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 0, Current: run}); !errors.Is(err, dstack.ErrCannotOverride) {
		t.Fatalf("flip that drops the env: got %v, want ErrCannotOverride", err)
	}
	if _, err := c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 0, Current: run, Env: env}); err != nil {
		t.Fatalf("flip that re-sends the env: %v", err)
	}
}

// D115 addendum: the replica key rides on run_spec.ssh_key_pub, is echoed on
// get, and a flip of an active run that drops it is refused, exactly like a
// changed env. The fake used to drop it, so that regression passed every test.
func TestClient_SSHKeyRoundTripsAndIsPartOfTheOverrideCheck(t *testing.T) {
	fake := mock.New()
	srv := httptest.NewServer(mock.NewHTTPServer(fake, mock.ValidToken))
	t.Cleanup(srv.Close)
	c := dstack.NewHTTPClient(srv.URL, "main", mock.ValidToken, nil)
	ctx := context.Background()

	const key = "ssh-ed25519 AAAAC3Nza squall"
	run, err := c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 1, SSHKeyPub: key})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	got, err := c.Get(ctx, "qwen")
	if err != nil || got.SSHKeyPub != key {
		t.Fatalf("Get SSHKeyPub = %q, err %v, want the key echoed", got.SSHKeyPub, err)
	}
	if _, err := c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 0, Current: run}); !errors.Is(err, dstack.ErrCannotOverride) {
		t.Fatalf("flip that drops the key: got %v, want ErrCannotOverride", err)
	}
	if _, err := c.Apply(ctx, dstack.ApplyRequest{Name: "qwen", Replicas: 0, Current: run, SSHKeyPub: key}); err != nil {
		t.Fatalf("flip that re-sends the key: %v", err)
	}
}
