// SPDX-License-Identifier: MIT

package v1alpha1

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

// TestImagePattern validates the `spec.image` kubebuilder pattern as the
// Kubernetes API server applies it: the API server compiles a CRD
// `pattern` with Go's regexp, so this test compiles the pattern read from
// the GENERATED CRD (not a copy kept beside the test) and checks it
// against the references users write. A bare repository must stay
// refused: it silently means `latest`.
func TestImagePattern(t *testing.T) {
	raw, err := os.ReadFile("../../../config/crd/bases/squall.ackstorm.ai_models.yaml")
	if err != nil {
		t.Fatalf("read generated CRD: %v", err)
	}
	var crd map[string]any
	if err := yaml.Unmarshal(raw, &crd); err != nil {
		t.Fatalf("unmarshal generated CRD: %v", err)
	}

	cur := any(crd)
	cur = mapStep(t, cur, "spec")
	cur = mapStep(t, cur, "versions")
	cur = listStep(t, cur, 0)
	cur = mapStep(t, cur, "schema")
	cur = mapStep(t, cur, "openAPIV3Schema")
	cur = mapStep(t, cur, "properties")
	cur = mapStep(t, cur, "spec")
	cur = mapStep(t, cur, "properties")
	cur = mapStep(t, cur, "image")
	patternVal := mapStep(t, cur, "pattern")
	pattern, ok := patternVal.(string)
	if !ok || pattern == "" {
		t.Fatalf("walk: spec.image has no pattern (got %v)", patternVal)
	}

	re := regexp.MustCompile(pattern)

	digest64 := strings.Repeat("a", 64)
	tests := []struct {
		name string
		ref  string
		want bool
	}{
		{name: "docker hub tag", ref: "vllm/vllm-openai:v0.34.0", want: true},
		{name: "numeric tag", ref: "ollama/ollama:0.12.3", want: true},
		{name: "tag with dots and dashes", ref: "ghcr.io/ggml-org/llama.cpp:server-cuda", want: true},
		{name: "registry port plus tag", ref: "registry.example.com:5000/team/engine:1.2.3", want: true},
		{name: "digest only", ref: "vllm/vllm-openai@sha256:" + digest64, want: true},
		{name: "tag and digest", ref: "vllm/vllm-openai:v0.34.0@sha256:" + digest64, want: true},
		{name: "bare repository", ref: "vllm/vllm-openai", want: false},
		{name: "bare repository with registry port", ref: "registry.example.com:5000/team/engine", want: false},
		{name: "empty tag", ref: "vllm/vllm-openai:", want: false},
		{name: "short digest", ref: "vllm/vllm-openai@sha256:abc", want: false},
		{name: "trailing space", ref: "vllm/vllm-openai:v0.34.0 ", want: false},
		{name: "tag starting with dash", ref: "vllm/vllm-openai:-bad", want: false},
		{name: "empty string", ref: "", want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := re.MatchString(tc.ref); got != tc.want {
				t.Errorf("MatchString(%q) = %v, want %v (pattern %q)", tc.ref, got, tc.want, pattern)
			}
		})
	}
}

// mapStep descends one mapping key, failing the test when the step is
// missing or is not a mapping.
func mapStep(t *testing.T, cur any, key string) any {
	t.Helper()
	m, ok := cur.(map[string]any)
	if !ok {
		t.Fatalf("walk: expected a mapping at %q, got %T", key, cur)
	}
	v, ok := m[key]
	if !ok {
		t.Fatalf("walk: key %q is missing", key)
	}
	return v
}

// listStep descends one list index, failing the test when the step is
// missing or is not a list.
func listStep(t *testing.T, cur any, i int) any {
	t.Helper()
	l, ok := cur.([]any)
	if !ok {
		t.Fatalf("walk: expected a list at index %d, got %T", i, cur)
	}
	if i >= len(l) {
		t.Fatalf("walk: list has no index %d", i)
	}
	return l[i]
}
