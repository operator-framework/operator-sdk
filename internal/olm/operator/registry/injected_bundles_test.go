/*
Copyright 2026 The Operator-SDK Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package registry

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("injectedBundleImageTags", func() {
	It("returns the image tags", func() {
		tags, err := injectedBundleImageTags([]map[string]interface{}{
			{"imageTag": "example.com/bundle:v1.0.0"},
			{"imageTag": "example.com/bundle:v2.0.0"},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(tags).To(Equal([]string{"example.com/bundle:v1.0.0", "example.com/bundle:v2.0.0"}))
	})

	It("errors instead of panicking on a missing imageTag", func() {
		_, err := injectedBundleImageTags([]map[string]interface{}{{"name": "bundle"}})
		Expect(err).To(HaveOccurred())
	})

	It("errors instead of panicking on a non-string imageTag", func() {
		_, err := injectedBundleImageTags([]map[string]interface{}{{"imageTag": 42}})
		Expect(err).To(HaveOccurred())
	})
})

func TestInjectedBundleImageTagsEmpty(t *testing.T) {
	tags, err := injectedBundleImageTags(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 0 {
		t.Fatalf("expected no tags, got %v", tags)
	}
}
