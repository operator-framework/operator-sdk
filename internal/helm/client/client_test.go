// Copyright 2021 The Operator-SDK Authors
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

package client

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"helm.sh/helm/v3/pkg/kube"
	kubefake "helm.sh/helm/v3/pkg/kube/fake"
)

// TestWrappersForwardUpdateThreeWayMerge guards against a panic in Helm's
// install action, which type-asserts kube.InterfaceThreeWayMerge on the
// configured client when TakeOwnership is set.
func TestWrappersForwardUpdateThreeWayMerge(t *testing.T) {
	updateErr := errors.New("update called")
	base := &kubefake.FailingKubeClient{UpdateError: updateErr}

	wrappers := map[string]kube.Interface{
		"labelInjectingClient":    NewLabelInjectingClient(base, nil),
		"ownerRefInjectingClient": &ownerRefInjectingClient{Interface: base},
	}
	for name, c := range wrappers {
		t.Run(name, func(t *testing.T) {
			tw, ok := c.(kube.InterfaceThreeWayMerge)
			if !assert.True(t, ok, "wrapper must implement kube.InterfaceThreeWayMerge") {
				return
			}
			// FailingKubeClient returns UpdateError from UpdateThreeWayMerge,
			// which proves the call reached the wrapped client.
			_, err := tw.UpdateThreeWayMerge(nil, nil, false)
			assert.ErrorIs(t, err, updateErr)
		})
	}

	t.Run("wrapped client without three-way merge", func(t *testing.T) {
		// Embedding only kube.Interface hides UpdateThreeWayMerge.
		plain := struct{ kube.Interface }{base}
		tw := NewLabelInjectingClient(plain, nil).(kube.InterfaceThreeWayMerge)
		_, err := tw.UpdateThreeWayMerge(nil, nil, false)
		assert.ErrorContains(t, err, "does not support three-way merge")
	})
}

func TestContainsResourcePolicyKeep(t *testing.T) {
	tests := []struct {
		input       map[string]string
		expectedVal bool
		expectedOut string
		name        string
	}{
		{
			input: map[string]string{
				kube.ResourcePolicyAnno: kube.KeepPolicy,
			},
			expectedVal: true,
			name:        "base case true",
		},
		{
			input: map[string]string{
				"not-" + kube.ResourcePolicyAnno: kube.KeepPolicy,
			},
			expectedVal: false,
			name:        "base case annotation false",
		},
		{
			input: map[string]string{
				kube.ResourcePolicyAnno: "not-" + kube.KeepPolicy,
			},
			expectedVal: false,
			name:        "base case value false",
		},
		{
			input: map[string]string{
				kube.ResourcePolicyAnno: strings.ToUpper(kube.KeepPolicy),
			},
			expectedVal: true,
			name:        "true with upper case",
		},
		{
			input: map[string]string{
				kube.ResourcePolicyAnno: " " + kube.KeepPolicy + "  ",
			},
			expectedVal: true,
			name:        "true with spaces",
		},
		{
			input: map[string]string{
				kube.ResourcePolicyAnno: " " + strings.ToUpper(kube.KeepPolicy) + "  ",
			},
			expectedVal: true,
			name:        "true with upper case and spaces",
		},
	}

	for _, test := range tests {
		assert.Equal(t, test.expectedVal, containsResourcePolicyKeep(test.input), test.name)
	}
}
