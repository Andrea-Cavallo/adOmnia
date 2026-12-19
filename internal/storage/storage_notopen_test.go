package storage

import "testing"

// Services read the store from main() before OnStartup opens it: that must be
// an error, not a nil pointer panic that kills the app at launch.
func TestHelpersBeforeOpenReturnError(t *testing.T) {
	saved := db
	db = nil
	t.Cleanup(func() { db = saved })

	if _, err := Get("devsession", "services"); err == nil {
		t.Fatal("Get before Open: want error")
	}
	if err := Put("devsession", "services", []byte("{}")); err == nil {
		t.Fatal("Put before Open: want error")
	}
	if err := Delete("devsession", "services"); err == nil {
		t.Fatal("Delete before Open: want error")
	}
	if _, err := List("devsession", ""); err == nil {
		t.Fatal("List before Open: want error")
	}
}
