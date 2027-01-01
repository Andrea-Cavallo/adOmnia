package adomniacli

import "testing"

func TestOpenAPICheckResolvesCollectionNameAndID(t *testing.T) {
	base := openAPICLISpec("same", false)
	fixture := newOpenAPICLIFixture(t, base, base)
	for _, target := range []string{"Pets", "pets"} {
		code, stdout, stderr := runOpenAPICLIForTest("check", "--workspace", fixture.root, "--collection", target, "--spec", fixture.current)
		if code != 0 {
			t.Errorf("target %q: code = %d, stdout = %q, stderr = %q", target, code, stdout, stderr)
		}
	}
}
