/*
Copyright 2026 The Operator-SDK Authors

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

package templates

import (
	"strings"
	"testing"
)

func TestMakefileUndeployIgnoreNotFound(t *testing.T) {
	const want = "delete --ignore-not-found=$(ignore-not-found) -f -"
	var undeployRecipe string
	lines := strings.Split(makefileTemplate, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "undeploy:") && i+1 < len(lines) {
			undeployRecipe = lines[i+1]
		}
	}
	if !strings.Contains(undeployRecipe, want) {
		t.Fatalf("undeploy recipe %q does not contain %q", undeployRecipe, want)
	}
	if !strings.Contains(makefileTemplate, "ifndef ignore-not-found") {
		t.Fatal("Makefile template does not default the ignore-not-found variable")
	}
}
