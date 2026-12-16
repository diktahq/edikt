package review

import (
	"os"
	"testing"
)

// TestMain keeps the suite hermetic. InCI() reads CI and GITHUB_ACTIONS and
// changes review behavior when either is "true", so a test that does not mean
// to exercise CI mode must not inherit it from the machine running the suite.
// A test that does mean to exercise it sets the variable itself with t.Setenv.
func TestMain(m *testing.M) {
	_ = os.Unsetenv("CI")
	_ = os.Unsetenv("GITHUB_ACTIONS")
	os.Exit(m.Run())
}
