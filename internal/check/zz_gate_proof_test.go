package check

import "testing"

// Deliberately failing change: proves the gate blocks a bad commit. Never merge.
func TestGateProofMustFail(t *testing.T) {
	t.Fatal("deliberate failure to prove branch protection blocks the merge")
}
