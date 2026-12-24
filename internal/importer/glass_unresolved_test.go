package importer

import (
	"strings"
	"testing"
)

func TestAddGlassEntrySkipsUnresolvedZeroIndex(t *testing.T) {
	res := &ParseResult{}
	addGlassEntry(res, "SK16")
	if len(res.GlassEntries) != 1 || res.GlassEntries[0].ND <= 0 {
		t.Fatalf("SK16 entry = %+v", res.GlassEntries)
	}
	addGlassEntry(res, "NO_SUCH_GLASS_XYZ")
	if len(res.GlassEntries) != 1 {
		t.Fatalf("unresolved glass was registered: %+v", res.GlassEntries)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "NO_SUCH_GLASS_XYZ") {
		t.Fatalf("unresolved-glass warning = %v", res.Warnings)
	}
}
