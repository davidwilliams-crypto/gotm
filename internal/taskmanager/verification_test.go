//go:build windows

package taskmanager

import (
	"errors"
	"testing"
)

func TestVerificationLeavesInterveningOwnerAlone(t *testing.T) {
	for _, readErr := range []error{nil, errors.New("read denied")} {
		current := "previous"
		writes := 0
		err := setAndVerify(func() error { writes++; current = "ours"; return nil }, func() (State, error) {
			current = "another installation"
			return State{Conflict: true}, readErr
		})
		if err == nil || current != "another installation" || writes != 1 || (readErr != nil && !errors.Is(err, readErr)) {
			t.Fatalf("unsafe verification %v %q %d", err, current, writes)
		}
	}
}
