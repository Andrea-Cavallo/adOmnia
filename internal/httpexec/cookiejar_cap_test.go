package httpexec

import (
	"fmt"
	"testing"
)

// Cookie jars keyed by frontend-supplied ids are bounded (security audit F-ef5409dd17).
func TestCookieJarsAreCapped(t *testing.T) {
	for i := 0; i < maxCookieJars+50; i++ {
		getCookieJar(fmt.Sprintf("jar-%d", i))
	}
	count := 0
	cookieJars.Range(func(_, _ any) bool { count++; return true })
	if count > maxCookieJars {
		t.Fatalf("cookie jars grew past the cap: %d", count)
	}
	// Cleanup for other tests in the package.
	cookieJars.Range(func(key, _ any) bool { cookieJars.Delete(key); return true })
}

// An existing jar is returned as is and does not count twice.
func TestGetCookieJarReturnsTheSameJar(t *testing.T) {
	first := getCookieJar("same-id")
	second := getCookieJar("same-id")
	if first != second {
		t.Fatal("expected the same jar instance for the same id")
	}
	ClearCookieJar("same-id")
}
