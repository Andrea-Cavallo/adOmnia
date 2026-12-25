package main

import (
	"cmp"
	"reflect"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh"
)

// The frontend proxy routes GoIDE binding names to the helper's codestudio.Service methods of the
// same name (or the one in ServiceNames): every allowlisted name must exist on the GoIDE facade too.
func TestRemoteSessionMethodsExistOnGoIDE(t *testing.T) {
	goide, service := reflect.TypeFor[*GoIDE](), reflect.TypeFor[*codestudio.Service]()
	for _, name := range remotessh.SessionMethods {
		if name == "RepoGit" || strings.HasPrefix(name, "DevContext") {
			continue // the GitSync calls of the Git panel and the calls of the DevContext binding, not GoIDE names
		}
		binding, ok := goide.MethodByName(name)
		if !ok {
			t.Errorf("GoIDE has no binding %s", name)
			continue
		}
		target, ok := service.MethodByName(cmp.Or(remotessh.ServiceNames[name], name))
		if !ok {
			t.Errorf("codestudio.Service has no method for %s", name)
			continue
		}
		if binding.Type.NumIn() != target.Type.NumIn() {
			t.Errorf("%s: GoIDE takes %d arguments, codestudio.Service %d", name, binding.Type.NumIn()-1, target.Type.NumIn()-1)
		}
	}
}
