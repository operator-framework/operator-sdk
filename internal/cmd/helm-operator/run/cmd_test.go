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

// The cache label selector set by configureSelectors must be inherited by every
// namespace config (controller-runtime only inherits DefaultLabelSelector into
// namespace configs whose LabelSelector is nil), so that the operator caches
// only objects carrying the chart label (#6377, #7157).
func TestConfigureWatchNamespacesSelector(t *testing.T) {
	chartSelector := labels.Set{"helm.sdk.operatorframework.io/chart": "testchart"}.AsSelector()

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

			configureWatchNamespaces(&options, zap.New(zap.UseDevMode(true)))

			if len(options.Cache.DefaultNamespaces) == 0 {
				t.Fatal("DefaultNamespaces is empty")
			}
			for namespace, config := range options.Cache.DefaultNamespaces {
				if config.LabelSelector != nil {
					t.Errorf("namespace %q: LabelSelector is %v, want nil (nil inherits DefaultLabelSelector)", namespace, config.LabelSelector)
				}
			}

			// Simulate configureSelectors having run afterwards (it runs
			// second in NewCmd) and check the inheritance that
			// controller-runtime applies to namespace configs.
			options.Cache.DefaultLabelSelector = chartSelector
			for namespace, config := range options.Cache.DefaultNamespaces {
				if config.LabelSelector != nil && config.LabelSelector.Matches(labels.Set{"helm.sdk.operatorframework.io/chart": "testchart"}) {
					t.Errorf("namespace %q: non-nil LabelSelector %v shadows the chart selector", namespace, config.LabelSelector)
				}
			}
		})
	}
}

// When no watch namespace is set, the NamespaceAll cache config must not be
// labels.Everything(): that would make every namespaced dependent object of
// every kind be cached, regardless of the chart label (regression in #7157).
func TestConfigureWatchNamespacesNoNamespaceDoesNotCacheEverything(t *testing.T) {
	t.Setenv("WATCH_NAMESPACE", "")
	options := managerOptionsForTest()

	configureWatchNamespaces(&options, zap.New(zap.UseDevMode(true)))

	config, ok := options.Cache.DefaultNamespaces[metav1.NamespaceAll]
	if !ok {
		t.Fatalf("DefaultNamespaces has no %q entry: %v", metav1.NamespaceAll, options.Cache.DefaultNamespaces)
	}
	if config.LabelSelector != nil {
		t.Errorf("NamespaceAll cache config uses LabelSelector %v, want nil so the chart-label selector applies", config.LabelSelector)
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

// With watches configured, the default selector must match objects carrying the
// chart label and reject objects without it.
func TestConfigureSelectorsChartLabel(t *testing.T) {
	chartDir := writeTestChart(t, "testchart")
	options := managerOptionsForTest()
	ws := []watches.Watch{{
		GroupVersionKind: schema.GroupVersionKind{Group: "example.com", Version: "v1alpha1", Kind: "Test"},
		ChartDir:         chartDir,
	}}
	if err := configureSelectors(&options, ws, apimachruntime.NewScheme()); err != nil {
		t.Fatalf("configureSelectors failed: %v", err)
	}

	selector := options.Cache.DefaultLabelSelector
	if !selector.Matches(labels.Set{"helm.sdk.operatorframework.io/chart": "testchart"}) {
		t.Error("selector does not match an object carrying the chart label")
	}
	if selector.Matches(labels.Set{"helm.sdk.operatorframework.io/chart": "otherchart"}) {
		t.Error("selector matches an object carrying another chart's label")
	}
	if selector.Matches(labels.Set{}) {
		t.Error("selector matches an unlabelled object")
	}
}

func managerOptionsForTest() manager.Options {
	return manager.Options{Cache: cache.Options{}}
}
