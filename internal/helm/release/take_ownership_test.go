// Copyright 2026 The Operator-SDK Authors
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

package release

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"helm.sh/helm/v3/pkg/action"
	cpb "helm.sh/helm/v3/pkg/chart"
	"helm.sh/helm/v3/pkg/chartutil"
	"helm.sh/helm/v3/pkg/kube"
	kubefake "helm.sh/helm/v3/pkg/kube/fake"
	rpb "helm.sh/helm/v3/pkg/release"
	"helm.sh/helm/v3/pkg/storage"
	"helm.sh/helm/v3/pkg/storage/driver"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/cli-runtime/pkg/resource"
	"k8s.io/client-go/kubernetes/scheme"
	restfake "k8s.io/client-go/rest/fake"

	"github.com/operator-framework/operator-sdk/internal/helm/client"
)

const (
	testNamespace   = "ns"
	testReleaseName = "test"
)

// fakeKubeClient is a Helm kube client backed by an in-memory set of
// pre-existing objects. Build returns resource.Infos whose REST client serves
// GETs from that set, which is what Helm's ownership checks
// (existingResourceConflict / requireAdoption) query. Writes are no-ops.
type fakeKubeClient struct {
	*kubefake.FailingKubeClient

	// existing maps "<resource>/<name>" to objects already in the cluster.
	existing    map[string]runtime.Object
	deleteCalls int
}

func newFakeKubeClient(existing ...runtime.Object) *fakeKubeClient {
	c := &fakeKubeClient{
		FailingKubeClient: &kubefake.FailingKubeClient{PrintingKubeClient: kubefake.PrintingKubeClient{Out: io.Discard}},
		existing:          map[string]runtime.Object{},
	}
	for _, obj := range existing {
		accessor, _ := meta.Accessor(obj)
		gvk := obj.GetObjectKind().GroupVersionKind()
		c.existing[resourceFor(gvk)+"/"+accessor.GetName()] = obj
	}
	return c
}

func resourceFor(gvk schema.GroupVersionKind) string {
	return strings.ToLower(gvk.Kind) + "s"
}

func (c *fakeKubeClient) Build(r io.Reader, _ bool) (kube.ResourceList, error) {
	var list kube.ResourceList
	dec := utilyaml.NewYAMLOrJSONDecoder(r, 4096)
	for {
		u := &unstructured.Unstructured{}
		if err := dec.Decode(&u.Object); err != nil {
			if errors.Is(err, io.EOF) {
				return list, nil
			}
			return nil, err
		}
		if len(u.Object) == 0 {
			continue
		}
		gvk := u.GroupVersionKind()
		list.Append(&resource.Info{
			Name:      u.GetName(),
			Namespace: u.GetNamespace(),
			Object:    u,
			Client:    c.restClient(gvk.GroupVersion()),
			Mapping: &meta.RESTMapping{
				Resource:         gvk.GroupVersion().WithResource(resourceFor(gvk)),
				GroupVersionKind: gvk,
				Scope:            meta.RESTScopeNamespace,
			},
		})
	}
}

func (c *fakeKubeClient) Delete(resources kube.ResourceList) (*kube.Result, []error) {
	c.deleteCalls++
	return &kube.Result{Deleted: resources}, nil
}

func (c *fakeKubeClient) restClient(gv schema.GroupVersion) *restfake.RESTClient {
	return &restfake.RESTClient{
		GroupVersion:         gv,
		NegotiatedSerializer: scheme.Codecs.WithoutConversion(),
		Client: restfake.CreateHTTPClient(func(req *http.Request) (*http.Response, error) {
			// Path ends in ".../<resource>/<name>".
			parts := strings.Split(strings.Trim(req.URL.Path, "/"), "/")
			key := strings.Join(parts[len(parts)-2:], "/")
			if obj, ok := c.existing[key]; ok {
				return jsonResponse(http.StatusOK, obj)
			}
			return jsonResponse(http.StatusNotFound, &metav1.Status{
				TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
				Status:   metav1.StatusFailure,
				Reason:   metav1.StatusReasonNotFound,
				Code:     http.StatusNotFound,
			})
		}),
	}
}

func jsonResponse(code int, obj any) (*http.Response, error) {
	body, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set("Content-Type", runtime.ContentTypeJSON)
	return &http.Response{StatusCode: code, Header: header, Body: io.NopCloser(bytes.NewReader(body))}, nil
}

// unownedObject returns an object without Helm ownership metadata, as left
// behind when a release's storage record is lost.
func unownedObject(kind string) runtime.Object {
	u := &unstructured.Unstructured{}
	u.SetAPIVersion("v1")
	u.SetKind(kind)
	u.SetName(testReleaseName)
	u.SetNamespace(testNamespace)
	return u
}

func testChart() *cpb.Chart {
	return &cpb.Chart{
		Metadata: &cpb.Metadata{APIVersion: cpb.APIVersionV2, Name: testReleaseName, Version: "0.1.0"},
		Templates: []*cpb.File{
			{Name: "templates/sa.yaml", Data: []byte(`apiVersion: v1
kind: ServiceAccount
metadata:
  name: test
  namespace: ns
`)},
			{Name: "templates/cm.yaml", Data: []byte(`{{- if .Values.withConfigMap }}
apiVersion: v1
kind: ConfigMap
metadata:
  name: test
  namespace: ns
{{- end }}
`)},
		},
	}
}

func newTestStorage() *storage.Storage {
	mem := driver.NewMemory()
	mem.SetNamespace(testNamespace)
	return storage.Init(mem)
}

// newTestManager wires a manager the way managerFactory does, including the
// label-injecting wrapper around the kube client.
func newTestManager(store *storage.Storage, kc kube.Interface, values map[string]any, takeOwnership bool) *manager {
	cfg := &action.Configuration{
		Releases:     store,
		KubeClient:   client.NewLabelInjectingClient(kc, map[string]string{"helm.sdk.operatorframework.io/chart": testReleaseName}),
		Capabilities: chartutil.DefaultCapabilities,
		Log:          func(string, ...any) {},
	}
	return &manager{
		actionConfig:   cfg,
		storageBackend: store,
		kubeClient:     cfg.KubeClient,
		releaseName:    testReleaseName,
		namespace:      testNamespace,
		chart:          testChart(),
		values:         values,
		takeOwnership:  takeOwnership,
	}
}

func TestTakeOwnershipInstall(t *testing.T) {
	t.Run("without take-ownership install fails on unowned resource", func(t *testing.T) {
		kc := newFakeKubeClient(unownedObject("ServiceAccount"))
		m := newTestManager(newTestStorage(), kc, nil, false)

		require.NoError(t, m.Sync())
		_, err := m.InstallRelease()
		assert.ErrorContains(t, err, "cannot be imported into the current release")
	})

	t.Run("with take-ownership install adopts unowned resource", func(t *testing.T) {
		store := newTestStorage()
		kc := newFakeKubeClient(unownedObject("ServiceAccount"))
		m := newTestManager(store, kc, nil, true)

		require.NoError(t, m.Sync())
		rel, err := m.InstallRelease()
		require.NoError(t, err)
		assert.Equal(t, rpb.StatusDeployed, rel.Info.Status)
	})

	t.Run("failed adoption does not uninstall adopted resources", func(t *testing.T) {
		store := newTestStorage()
		kc := newFakeKubeClient(unownedObject("ServiceAccount"))
		kc.UpdateError = errors.New("update failed")
		m := newTestManager(store, kc, nil, true)

		require.NoError(t, m.Sync())
		_, err := m.InstallRelease()
		require.ErrorContains(t, err, "update failed")
		assert.Zero(t, kc.deleteCalls, "uninstall would delete the pre-existing ServiceAccount")

		// The failed release record is cleaned up by the next Sync, so the
		// next reconcile retries the install.
		kc.UpdateError = nil
		m = newTestManager(store, kc, nil, true)
		require.NoError(t, m.Sync())
		assert.False(t, m.IsInstalled())
		_, err = m.InstallRelease()
		require.NoError(t, err)
	})
}

func TestTakeOwnershipUpgrade(t *testing.T) {
	// Install a release that renders only the ServiceAccount, then make the
	// next chart render a ConfigMap that already exists without ownership.
	setup := func(t *testing.T) (*storage.Storage, *fakeKubeClient) {
		store := newTestStorage()
		m := newTestManager(store, newFakeKubeClient(), nil, false)
		require.NoError(t, m.Sync())
		_, err := m.InstallRelease()
		require.NoError(t, err)
		return store, newFakeKubeClient(unownedObject("ConfigMap"))
	}
	values := map[string]any{"withConfigMap": true}

	t.Run("without take-ownership sync fails on unowned resource", func(t *testing.T) {
		store, kc := setup(t)
		m := newTestManager(store, kc, values, false)

		err := m.Sync()
		assert.ErrorContains(t, err, "cannot be imported into the current release")
	})

	t.Run("with take-ownership sync and upgrade adopt unowned resource", func(t *testing.T) {
		store, kc := setup(t)
		m := newTestManager(store, kc, values, true)

		require.NoError(t, m.Sync())
		require.True(t, m.IsUpgradeRequired())
		_, upgraded, err := m.UpgradeRelease()
		require.NoError(t, err)
		assert.Equal(t, rpb.StatusDeployed, upgraded.Info.Status)
		assert.Contains(t, upgraded.Manifest, "kind: ConfigMap")
	})
}

func TestTakeOwnershipFor(t *testing.T) {
	tests := []struct {
		name        string
		annotations map[string]string
		expected    bool
	}{
		{"lowercase true", map[string]string{TakeOwnershipAnnotation: "true"}, true},
		{"True", map[string]string{TakeOwnershipAnnotation: "True"}, true},
		{"1", map[string]string{TakeOwnershipAnnotation: "1"}, true},
		{"false", map[string]string{TakeOwnershipAnnotation: "false"}, false},
		{"invalid", map[string]string{TakeOwnershipAnnotation: "invalid"}, false},
		{"empty", map[string]string{TakeOwnershipAnnotation: ""}, false},
		{"unset", map[string]string{"helm.sdk.operatorframework.io/upgrade-force": "true"}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cr := &unstructured.Unstructured{}
			cr.SetAnnotations(test.annotations)
			assert.Equal(t, test.expected, takeOwnershipFor(cr))
		})
	}
}
