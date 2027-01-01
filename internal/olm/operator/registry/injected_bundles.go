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

import "fmt"

// injectedBundleImageTags returns the imageTag of each injected bundle.
// A bundle whose imageTag is missing or is not a string returns an error
// instead of panicking on a type assertion.
func injectedBundleImageTags(injectedBundles []map[string]interface{}) ([]string, error) {
	imageTags := make([]string, 0, len(injectedBundles))
	for i, bundle := range injectedBundles {
		imageTag, ok := bundle["imageTag"].(string)
		if !ok {
			return nil, fmt.Errorf("injected bundle %d has a missing or non-string imageTag", i)
		}
		imageTags = append(imageTags, imageTag)
	}
	return imageTags, nil
}
