package main

import (
	"os"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

func loadEscapeDemoForApertureTest(t *testing.T) (types.Input, int) {
	t.Helper()
	data, err := os.ReadFile("../../samples/escape-demo-input.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var in types.Input
	if err := yaml.Unmarshal(data, &in); err != nil {
		t.Fatal(err)
	}
	// Keep the fit fast: the sample's 512-ray grid is not needed to pin that
	// the saved document gets freshly fitted clear apertures.
	in.Chief.NumRays = 64
	in.Chief.DumpMap = false
	surfaceID := in.Configs[0].Surfaces[0].ID
	return in, surfaceID
}

func TestFinalizeSavedAperturesFitsFitManagedSurfaces(t *testing.T) {
	in, firstID := loadEscapeDemoForApertureTest(t)
	gc, _ := loadCatalogs(&in, "")

	var stopID int
	var stopBefore float64
	for i := range in.Configs[0].Surfaces {
		s := &in.Configs[0].Surfaces[i]
		if s.Diameter > 0 {
			stopID, stopBefore = s.ID, s.Diameter
		}
		if s.Diameter <= 0 {
			s.ComputedDiameter = 77 // stale report from the template
		}
	}
	if stopID == 0 {
		t.Fatal("sample has no fixed stop surface")
	}

	finalizeSavedApertures(&in, gc, "escape")

	foundFresh := false
	for _, s := range in.Configs[0].Surfaces {
		if s.ID == stopID {
			if s.Diameter != stopBefore {
				t.Errorf("stop diameter changed: %v -> %v", stopBefore, s.Diameter)
			}
			continue
		}
		if s.Diameter > 0 {
			continue
		}
		if s.ComputedDiameter <= 0 {
			t.Errorf("fit-managed surface %d has no fitted computed_diameter after save finalisation", s.ID)
		}
		if s.ComputedDiameter == 77 {
			t.Errorf("surface %d kept the stale computed_diameter 77", s.ID)
		}
		if s.ID == firstID && s.ComputedDiameter > 0 {
			foundFresh = true
		}
	}
	if !foundFresh {
		t.Errorf("surface %d was not refitted", firstID)
	}
}

func TestFinalizeSavedAperturesClearsStaleReportsWithoutChief(t *testing.T) {
	in := types.Input{
		Configs: []types.Config{{
			ID: "c1",
			Surfaces: []types.Surface{
				{ID: 1, Type: types.Sphere, Diameter: 8, ComputedDiameter: 4},
				{ID: 2, Type: types.Sphere, ComputedDiameter: 3},
			},
		}},
	}
	finalizeSavedApertures(&in, nil, "escape")
	for _, s := range in.Configs[0].Surfaces {
		if s.ComputedDiameter != 0 {
			t.Errorf("surface %d kept stale computed_diameter %v with no chief section", s.ID, s.ComputedDiameter)
		}
	}
	if in.Configs[0].Surfaces[0].Diameter != 8 {
		t.Errorf("fixed diameter changed: %v", in.Configs[0].Surfaces[0].Diameter)
	}
}

func TestMaterializeSingleInputFitsSavedApertures(t *testing.T) {
	in, _ := loadEscapeDemoForApertureTest(t)
	gc, _ := loadCatalogs(&in, "")
	empty := ""
	surfaces := configSurfaces(in.Configs, &empty)
	out := materializeSingleInput(in, surfaces, nil, nil, gc)

	if len(out.Configs) == 0 || len(out.Configs[0].Surfaces) == 0 {
		t.Fatal("materialized input has no surfaces")
	}
	fitted := false
	for _, s := range out.Configs[0].Surfaces {
		if s.Diameter <= 0 && s.ComputedDiameter > 0 {
			fitted = true
		}
		if s.Diameter <= 0 && s.ComputedDiameter <= 0 {
			t.Errorf("saved surface %d has no fitted computed_diameter", s.ID)
		}
	}
	if !fitted {
		t.Error("materializeSingleInput wrote no fitted clear aperture")
	}
}
