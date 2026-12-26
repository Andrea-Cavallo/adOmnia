package java

import "testing"

func TestSSHLanguagesDescribeVersionsSurvivesEmptyVersionSegments(t *testing.T) {
	for _, current := range []string{"", "-", ".", "--"} {
		info := describeVersions("a:b", current, []string{"1.0.0"})
		if info.Latest != "1.0.0" || info.SameMajor != "" || !info.Newer {
			t.Errorf("current %q = %+v", current, info)
		}
	}
	info := describeVersions("a:b", "1.0.0", []string{"1.0.0", ""})
	if info.SameMajor != "1.0.0" {
		t.Fatalf("empty published version changed the result: %+v", info)
	}
}
