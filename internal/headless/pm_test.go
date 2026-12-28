package headless

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
)

func TestScriptsKnowTheAPIOfTheApp(t *testing.T) {
	response := &httpexec.HTTPExecResponse{Status: 201, Body: `{"id":"p1","tags":["a"],"n":2}`, Headers: map[string]string{"X-Correlation-Id": "c1"}}
	vars := map[string]string{"old": "1"}
	source := `
const body = pm.response.json();
pm.test('status', () => { pm.response.to.have.status(201); pm.expect(pm.response.code).to.equal(201); pm.expect(pm.response.status).to.equal(201) });
pm.test('values', () => {
  pm.expect(body.tags).to.eql(['a']); pm.expect(body).to.deep.equal({ n: 2, tags: ['a'], id: 'p1' }); pm.expect(body.tags).to.include('a');
  pm.expect(body.n).to.be.above(1); pm.expect(body.n).to.be.below(3); pm.expect(body.id).to.match(/^p/); pm.expect(body.id).to.exist; pm.expect(body.id).to.exist();
  pm.expect(body.id).not.to.equal('p2'); pm.expect(true).to.be.true(); pm.expect(body.missing === undefined).to.be.ok();
});
pm.test('headers', () => { pm.expect(pm.response.headers.get('x-correlation-id')).to.equal('c1'); pm.expect(pm.response.headers['X-Correlation-Id']).to.equal('c1') });
pm.variables.set('id', body.id); pm.environment.unset('old'); console.log(body);`
	tests, err := RunScript(source, vars, response)
	if err != nil || len(tests) != 3 {
		t.Fatalf("tests = %v, err = %v", tests, err)
	}
	if vars["id"] != "p1" || len(vars) != 1 {
		t.Fatalf("vars = %v", vars)
	}
	if _, err := RunScript(`pm.test('no', () => pm.response.to.have.status(200))`, vars, response); err == nil || !strings.Contains(err.Error(), "201 does not equal 200") {
		t.Fatalf("err = %v", err)
	}
}
