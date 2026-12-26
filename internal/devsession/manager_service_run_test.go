package devsession

import "testing"

func TestIsServiceRun(t *testing.T) {
	for _, test := range []struct {
		kind, command string
		want          bool
	}{
		{"run", "go run .", true},
		{"maven", "mvn spring-boot:run", true},
		{"maven", "mvn test", false},
		// The configurations suggested by the project are plain commands.
		{"command", "mvn spring-boot:run", true},
		{"command", "./gradlew bootRun", true},
		{"command", "npm run start", true},
		{"command", "pnpm run dev", true},
		{"command", "npm run build", false},
		{"command", "mvn clean install", false},
		{"test", "npm run start", false},
	} {
		if got := isServiceRun(test.kind, test.command); got != test.want {
			t.Errorf("isServiceRun(%q, %q) = %v", test.kind, test.command, got)
		}
	}
}
