// SPDX-License-Identifier: MIT

// Package chart_test checks the Helm chart against what the code declares.
package chart_test

import (
	"os"
	"os/exec"
	"sort"
	"strings"
	"testing"

	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/yaml"
)

type rbacDoc struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
	Rules []rbacv1.PolicyRule `json:"rules"`
}

// grants flattens rules to "group/resource verb"; resourceNames only narrow
// a grant, so they are ignored here.
func grants(rules []rbacv1.PolicyRule) map[string]bool {
	out := map[string]bool{}
	for _, r := range rules {
		for _, g := range r.APIGroups {
			for _, res := range r.Resources {
				for _, v := range r.Verbs {
					out[g+"/"+res+" "+v] = true
				}
			}
		}
	}
	return out
}

func diff(a, b map[string]bool) []string {
	var out []string
	for k := range a {
		if !b[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// The controller's permissions are declared by kubebuilder markers
// (config/rbac/role.yaml) and granted by the chart, split on purpose into
// a ClusterRole and a namespaced Role for the replica key. Nothing tied the
// two together, so the chart could grant less (the controller fails) or
// more (an unused grant) than the code uses.
func TestChartGrantsExactlyTheControllerRBAC(t *testing.T) {
	raw, err := os.ReadFile("../../config/rbac/role.yaml")
	if err != nil {
		t.Fatalf("read generated role: %v", err)
	}
	var generated rbacDoc
	if err := yaml.Unmarshal(raw, &generated); err != nil {
		t.Fatalf("parse generated role: %v", err)
	}

	out, err := exec.Command("helm", "template", "squall", "../../deploy/helm/squall",
		"--set-string", "dstack.adminToken.value=test", "--set", "controller.env.dstackURL=http://dstack").CombinedOutput()
	if err != nil {
		t.Fatalf("helm template: %v\n%s", err, out)
	}
	chart := map[string]bool{}
	found := 0
	for _, doc := range strings.Split(string(out), "\n---\n") {
		var d rbacDoc
		if err := yaml.Unmarshal([]byte(doc), &d); err != nil {
			continue
		}
		if (d.Kind == "ClusterRole" && d.Metadata.Name == "squall-manager-role") ||
			(d.Kind == "Role" && d.Metadata.Name == "squall-controller-replica-key") {
			found++
			for k := range grants(d.Rules) {
				chart[k] = true
			}
		}
	}
	if found != 2 {
		t.Fatalf("found %d of the controller's two roles in the rendered chart", found)
	}

	want := grants(generated.Rules)
	if missing := diff(want, chart); len(missing) > 0 {
		t.Errorf("the chart does not grant what the controller declares: %v", missing)
	}
	if extra := diff(chart, want); len(extra) > 0 {
		t.Errorf("the chart grants what the controller does not declare: %v", extra)
	}
}
