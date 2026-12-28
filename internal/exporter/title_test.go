package exporter

import (
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

func TestConfigNamePrefersDocumentTitle(t *testing.T) {
	input := &types.Input{Metadata: &types.Metadata{Title: "Document title"}}
	cfg := &types.Config{ID: "c0", Name: "Config name"}
	if got := configName(input, cfg); got != "Document title" {
		t.Fatalf("configName = %q, want document title", got)
	}
	input.Metadata.Title = ""
	if got := configName(input, cfg); got != "Config name" {
		t.Fatalf("configName fallback = %q, want config name", got)
	}
}
