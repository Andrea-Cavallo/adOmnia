//go:build !windows

package process

import "testing"

func TestInterruptRefusesProcessGroupPIDs(t *testing.T) {
	for _, pid := range []int{0, -1} {
		if err := Interrupt(pid, ""); err == nil {
			t.Fatalf("Interrupt(%d) must fail", pid)
		}
	}
}
