package main

import (
	"reflect"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh"
)

// The frontend proxy routes GoIDE binding names to the helper's codestudio.Service methods of the
// same name: every allowlisted name must exist on the GoIDE facade too.
func TestRemoteSessionMethodsExistOnGoIDE(t *testing.T) {
	goide, service := reflect.TypeFor[*GoIDE](), reflect.TypeFor[*codestudio.Service]()
	for _, name := range remotessh.SessionMethods {
		if name == "RepoGit" {
			continue // the GitSync calls of the Git panel, routed by repository path and not by GoIDE name
		}
		binding, ok := goide.MethodByName(name)
		if !ok {
			t.Errorf("GoIDE has no binding %s", name)
			continue
		}
		target, _ := service.MethodByName(name)
		if binding.Type.NumIn() != target.Type.NumIn() {
			t.Errorf("%s: GoIDE takes %d arguments, codestudio.Service %d", name, binding.Type.NumIn()-1, target.Type.NumIn()-1)
		}
	}
}
