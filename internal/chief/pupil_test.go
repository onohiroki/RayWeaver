package chief

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// pupilFixture is a singlet with a fixed stop at surface 2.
func pupilFixture() ([]types.Surface, *glass.Catalog) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfaces := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 1.0 / 50.0, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}, Diameter: 40.0},
		{ID: 2, Type: types.Sphere, Curvature: 0, Thickness: 10.0, Material: types.Material{}, Diameter: 12.0},
		{ID: 3, Type: types.Sphere, Curvature: 1.0 / -50.0, Thickness: 10.0, Material: types.Material{}, Diameter: 40.0},
		{ID: 4, Type: types.Sphere, Curvature: 0, Thickness: 100.0, Material: types.Material{}, Diameter: 40.0},
		{ID: 5, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 60.0},
	}
	return surfaces, gc
}

const pupilTestWL = 0.00058756

func stopPupil() *types.PupilConfig {
	return &types.PupilConfig{Mode: types.PupilModeApertureStop, StopSurface: 2}
}

func TestPreparePupilApertureStopUsesStopImage(t *testing.T) {
	surfaces, gc := pupilFixture()
	surface.Precompute(surfaces)
	loc, radius, ok := paraxial.EntrancePupil(surfaces, 2, pupilTestWL, gc)
	if !ok {
		t.Fatal("fixture: no paraxial entrance pupil")
	}
	got, solved, err := PreparePupil(PupilRequest{
		Chief: &types.ChiefInput{Pupil: stopPupil()}, Surfaces: surfaces,
		Wavelength: pupilTestWL, Glass: gc,
	})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(got.AxialPosition-loc) > 1e-9 || math.Abs(got.Diameter-2*radius) > 1e-9 {
		t.Errorf("pupil = %+v, want stop image at %v / %v", got, loc, 2*radius)
	}
	if got.Mode != types.PupilModeApertureStop || got.StopSurface != 2 {
		t.Errorf("mode = %q stop = %d, want aperture_stop / 2", got.Mode, got.StopSurface)
	}
	if &solved[0] != &surfaces[0] {
		t.Error("an aperture_stop without chief.aperture must not copy the surfaces")
	}
}

func TestPreparePupilSolvesStopDiameterFromFNumber(t *testing.T) {
	surfaces, gc := pupilFixture()
	const fnum = 4.0
	got, solved, err := PreparePupil(PupilRequest{
		Chief:    &types.ChiefInput{Pupil: stopPupil()},
		Aperture: &types.ApertureConfig{FNumber: fnum},
		Surfaces: surfaces, Wavelength: pupilTestWL, Glass: gc,
	})
	if err != nil {
		t.Fatal(err)
	}
	efl := math.Abs(paraxial.Compute(types.System{Surfaces: surfaces}, pupilTestWL, gc, 0, nil).FocalLength)
	if want := efl / fnum; math.Abs(got.Diameter-want) > 1e-9 {
		t.Errorf("resolved EPD = %v, want |EFL|/N = %v", got.Diameter, want)
	}
	_, radius, ok := paraxial.EntrancePupil(solved, 2, pupilTestWL, gc)
	if !ok {
		t.Fatal("solved system has no paraxial entrance pupil")
	}
	if math.Abs(2*radius-got.Diameter) > 1e-9 {
		t.Errorf("solved stop delivers EPD %v, want the resolved %v", 2*radius, got.Diameter)
	}
	if math.Abs(solved[1].Diameter-surfaces[1].Diameter) < 1e-9 {
		t.Error("the solved stop diameter was not changed")
	}
	if surfaces[1].Diameter != 12.0 {
		t.Errorf("the request's surfaces were mutated (stop diameter %v)", surfaces[1].Diameter)
	}
}

func TestPreparePupilStopReferenceLeavesStopUnclipped(t *testing.T) {
	surfaces, gc := pupilFixture()
	surface.Precompute(surfaces)
	probe := append([]types.Surface(nil), surfaces...)
	probe[1].Diameter = probeStopDiameter
	surface.Precompute(probe)
	wantLoc, _, ok := paraxial.EntrancePupil(probe, 2, pupilTestWL, gc)
	if !ok {
		t.Fatal("fixture: no paraxial entrance pupil")
	}
	p := stopPupil()
	p.StopReference = true
	got, solved, err := PreparePupil(PupilRequest{
		Chief:      &types.ChiefInput{Pupil: p},
		Aperture:   &types.ApertureConfig{EntrancePupilDiameter: 6},
		Surfaces:   surfaces,
		Wavelength: pupilTestWL, Glass: gc,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.StopSurface != 2 || got.Diameter != 6 || math.Abs(got.AxialPosition-wantLoc) > 1e-9 {
		t.Errorf("pupil = %+v, want stop 2 / EPD 6 / loc %v", got, wantLoc)
	}
	if len(solved) != len(surfaces) || solved[1].Diameter != 0 {
		t.Errorf("solved stop diameter = %v, want 0 (reference only)", solved[1].Diameter)
	}
	if surfaces[1].Diameter != 12.0 {
		t.Errorf("request surfaces mutated: stop diameter %v", surfaces[1].Diameter)
	}
}

func TestPreparePupilStopReferenceNeedsAperture(t *testing.T) {
	surfaces, gc := pupilFixture()
	p := stopPupil()
	p.StopReference = true
	if _, _, err := PreparePupil(PupilRequest{
		Chief: &types.ChiefInput{Pupil: p}, Surfaces: surfaces,
		Wavelength: pupilTestWL, Glass: gc,
	}); err == nil {
		t.Fatal("stop_reference without an aperture must fail")
	}
}

func TestPreparePupilNumericalAperture(t *testing.T) {
	surfaces, gc := pupilFixture()
	const na = 0.25
	got, _, err := PreparePupil(PupilRequest{
		Chief:    &types.ChiefInput{Pupil: stopPupil()},
		Aperture: &types.ApertureConfig{NumericalAperture: na},
		Surfaces: surfaces, Wavelength: pupilTestWL, Glass: gc,
	})
	if err != nil {
		t.Fatal(err)
	}
	efl := math.Abs(paraxial.Compute(types.System{Surfaces: surfaces}, pupilTestWL, gc, 0, nil).FocalLength)
	if want := 2 * efl * na; math.Abs(got.Diameter-want) > 1e-9 {
		t.Errorf("resolved EPD = %v, want 2·|EFL|·NA = %v", got.Diameter, want)
	}
}

func TestPreparePupilPrefersTheEffectiveDeclaration(t *testing.T) {
	surfaces, gc := pupilFixture()
	pos := 8.0
	got, _, err := PreparePupil(PupilRequest{
		Chief:    &types.ChiefInput{Pupil: stopPupil()},
		Pupil:    &types.PupilConfig{Mode: types.PupilModeEntrancePupilPosition, AxialPosition: &pos},
		Aperture: &types.ApertureConfig{EntrancePupilDiameter: 6},
		Surfaces: surfaces, Wavelength: pupilTestWL, Glass: gc,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != types.PupilModeEntrancePupilPosition || got.AxialPosition != 8 || got.Diameter != 6 {
		t.Errorf("pupil = %+v, want the request's entrance_pupil_position at 8 / 6", got)
	}
}

func TestPreparePupilEntrancePupilPosition(t *testing.T) {
	surfaces, gc := pupilFixture()
	pos := -12.5
	got, solved, err := PreparePupil(PupilRequest{
		Chief: &types.ChiefInput{Pupil: &types.PupilConfig{
			Mode: types.PupilModeEntrancePupilPosition, AxialPosition: &pos,
		}},
		Aperture: &types.ApertureConfig{EntrancePupilDiameter: 8.0},
		Surfaces: surfaces, Wavelength: pupilTestWL, Glass: gc,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.AxialPosition != pos || got.Diameter != 8.0 {
		t.Errorf("pupil = %+v, want %v / 8", got, pos)
	}
	if &solved[0] != &surfaces[0] {
		t.Error("entrance_pupil_position must not touch the surfaces")
	}
}

func TestPreparePupilEntrancePupilPositionNeedsAperture(t *testing.T) {
	surfaces, gc := pupilFixture()
	pos := 0.0
	_, _, err := PreparePupil(PupilRequest{
		Chief: &types.ChiefInput{Pupil: &types.PupilConfig{
			Mode: types.PupilModeEntrancePupilPosition, AxialPosition: &pos,
		}},
		Surfaces: surfaces, Wavelength: pupilTestWL, Glass: gc,
	})
	if err == nil {
		t.Fatal("entrance_pupil_position without chief.aperture must fail")
	}
}

func TestPreparePupilDerivedUsesStatedDiameter(t *testing.T) {
	surfaces, gc := pupilFixture()
	got, _, err := PreparePupil(PupilRequest{
		Chief:    &types.ChiefInput{},
		Aperture: &types.ApertureConfig{EntrancePupilDiameter: 8.0},
		Surfaces: surfaces, Wavelength: pupilTestWL, Glass: gc,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != types.PupilModeDerived {
		t.Errorf("mode = %q, want derived", got.Mode)
	}
	if got.Diameter != 8.0 {
		t.Errorf("diameter = %v, want the stated 8", got.Diameter)
	}
}

func TestPreparePupilStopSurfaceMustExist(t *testing.T) {
	surfaces, gc := pupilFixture()
	_, _, err := PreparePupil(PupilRequest{
		Chief: &types.ChiefInput{Pupil: &types.PupilConfig{
			Mode: types.PupilModeApertureStop, StopSurface: 99,
		}},
		Surfaces: surfaces, Wavelength: pupilTestWL, Glass: gc,
	})
	if err == nil {
		t.Fatal("a stop surface missing from the config must fail")
	}
}
