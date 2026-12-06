// Copyright 2025 The Operator-SDK Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package run

import (
	"os"
	"path/filepath"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	apimachruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/manager"

	"github.com/operator-framework/operator-sdk/internal/helm/watches"
)

// writeTestChart creates a minimal Helm chart directory and returns its path.
func writeTestChart(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	chartFile := filepath.Join(dir, "Chart.yaml")
	if err := os.WriteFile(chartFile, []byte("apiVersion: v2\nname: "+name+"\nversion: 0.1.0\n"), 0o600); err != nil {
		t.Fatalf("failed to write Chart.yaml: %v", err)
	}
	return dir
}

const chartLabelKey = "helm.sdk.operatorframework.io/chart"

// The chart-label selector set by configureSelectors is only inherited by a
// namespace config whose own LabelSelector is nil. controller-runtime v0.21.0
// performs that merge in defaultConfig (pkg/cache/cache.go): it copies
// defaultFrom.LabelSelector only under `if toDefault.LabelSelector == nil`,
// and defaultOpts applies it to every entry of Options.Cache.DefaultNamespaces.
// defaultOpts is unexported, so this test asserts both halves of that contract
// for the options NewCmd actually builds, in the order NewCmd builds them
// (#6377, #7157).
func TestConfigureWatchNamespacesSelector(t *testing.T) {
	chartDir := writeTestChart(t, "testchart")
	ws := []watches.Watch{{
		GroupVersionKind: schema.GroupVersionKind{Group: "example.com", Version: "v1alpha1", Kind: "Test"},
		ChartDir:         chartDir,
	}}

	tests := []struct {
		name              string
		watchNamespaceEnv string
	}{
		{
			name:              "explicit watch namespace: namespace config inherits the default selector",
			watchNamespaceEnv: "ns1,ns2",
		},
		{
			name:              "no watch namespace: NamespaceAll config inherits the default selector",
			watchNamespaceEnv: "",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("WATCH_NAMESPACE", test.watchNamespaceEnv)
			options := managerOptionsForTest()

			// Same order as NewCmd: configureSelectors sets the global
			// selector after configureWatchNamespaces has built the
			// namespace configs, so only a nil LabelSelector can inherit it.
			configureWatchNamespaces(&options, zap.New(zap.UseDevMode(true)))
			if err := configureSelectors(&options, ws, apimachruntime.NewScheme()); err != nil {
				t.Fatalf("configureSelectors failed: %v", err)
			}

			if len(options.Cache.DefaultNamespaces) == 0 {
				t.Fatal("DefaultNamespaces is empty")
			}
			if test.watchNamespaceEnv == "" {
				if _, ok := options.Cache.DefaultNamespaces[metav1.NamespaceAll]; !ok {
					t.Fatalf("DefaultNamespaces has no %q entry: %v", metav1.NamespaceAll, options.Cache.DefaultNamespaces)
				}
			}
			for namespace, config := range options.Cache.DefaultNamespaces {
				if config.LabelSelector != nil {
					t.Errorf("namespace %q: LabelSelector is %v, want nil, the only value for which defaultConfig inherits DefaultLabelSelector", namespace, config.LabelSelector)
				}
			}

			selector := options.Cache.DefaultLabelSelector
			if selector == nil || selector.Empty() {
				t.Fatalf("DefaultLabelSelector is %v, want the %s selector; an empty default leaves the namespace caches unfiltered", selector, chartLabelKey)
			}
			if got, want := selector.String(), chartLabelKey+" in (testchart)"; got != want {
				t.Errorf("DefaultLabelSelector is %q, want %q", got, want)
			}
			if !selector.Matches(labels.Set{chartLabelKey: "testchart"}) {
				t.Error("selector does not match an object carrying the chart label")
			}
			if selector.Matches(labels.Set{chartLabelKey: "otherchart"}) {
				t.Error("selector matches an object carrying another chart's label")
			}
			if selector.Matches(labels.Set{}) {
				t.Error("selector matches an unlabelled object")
			}
		})
	}
}

// When no chart labels can be derived from the watches (no watches configured),
// configureSelectors fails and the operator refuses to start: the fallback is
// conservative and never falls back to caching every object.
func TestConfigureSelectorsNoLabelsFails(t *testing.T) {
	options := managerOptionsForTest()
	if err := configureSelectors(&options, nil, apimachruntime.NewScheme()); err == nil {
		t.Fatal("configureSelectors with no watches succeeded, want an error rather than caching everything")
	}
}

func managerOptionsForTest() manager.Options {
	return manager.Options{Cache: cache.Options{}}
}
