package escape

import "testing"

// TestEventKeyOrderCarriesSeeds guards the compact (--verbose) stream: its
// fixed key filter drops any field not listed, and the start event reports how
// many multi-start seeds the run was given.
func TestEventKeyOrderCarriesSeeds(t *testing.T) {
	if !inEventKeyOrder("seeds") {
		t.Fatal("the compact event key order drops \"seeds\"; the start event would hide the multi-start count")
	}
}
