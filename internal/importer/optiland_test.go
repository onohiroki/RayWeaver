package importer

import (
	"math"
	"os"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/raymath"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// TestParseOptilandFixture reads a document written by Optiland 0.6.3
// (save_optiland_file) and checks the core mapping: object-height fields with
// the object plane coordinate, um/nm wavelengths, an even asphere whose r^2
// coefficient is dropped, catalog and ideal materials, radial apertures and
// the explicit stop.
func TestParseOptilandFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/optiland-ideal-asphere.json")
	if err != nil {
		t.Fatal(err)
	}
	result, err := ParseOptiland(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Surfaces) != 4 {
		t.Fatalf("surfaces = %d, want 4", len(result.Surfaces))
	}
	s := result.Surfaces[0]
	if s.ID != 1 || s.Type != types.AspherePolynomial {
		t.Errorf("surface 1 = id %d type %q, want 1 asphere_polynomial", s.ID, s.Type)
	}
	if math.Abs(s.Curvature-0.02) > 1e-12 || s.Conic != -0.5 {
		t.Errorf("surface 1 curvature/conic = %g/%g, want 0.02/-0.5", s.Curvature, s.Conic)
	}
	if math.Abs(s.Thickness-4) > 1e-12 || math.Abs(s.Diameter-12) > 1e-12 {
		t.Errorf("surface 1 thickness/diameter = %g/%g, want 4/12", s.Thickness, s.Diameter)
	}
	if s.Material.Key != "N-BK7" {
		t.Errorf("surface 1 material = %q, want N-BK7", s.Material.Key)
	}
	wantCoeffs := []float64{1e-5, 2e-8}
	if len(s.Coefficients) != len(wantCoeffs) {
		t.Fatalf("surface 1 coefficients = %v, want %v", s.Coefficients, wantCoeffs)
	}
	for i, want := range wantCoeffs {
		if s.Coefficients[i] != want {
			t.Errorf("surface 1 coefficient[%d] = %g, want %g", i, s.Coefficients[i], want)
		}
	}
	if result.Surfaces[1].Material.Key != "OPTILAND_IDEAL_1.7" {
		t.Errorf("surface 2 material = %q, want synthetic constant glass", result.Surfaces[1].Material.Key)
	}
	var ideal *types.Glass
	for i := range result.GlassEntries {
		if result.GlassEntries[i].Label == "OPTILAND_IDEAL_1.7" {
			ideal = &result.GlassEntries[i]
		}
	}
	if ideal == nil || ideal.DispersionFormula != types.Constant || ideal.ND != 1.7 || ideal.Type != types.GlassTypeCatalog {
		t.Errorf("ideal glass entry = %+v, want constant n=1.7 catalog entry", ideal)
	}
	if result.StopSurface != 3 {
		t.Errorf("stop = %d, want 3", result.StopSurface)
	}
	if result.EntrancePupilDiameter != 8 {
		t.Errorf("EPD = %g, want 8", result.EntrancePupilDiameter)
	}
	if len(result.Fields) != 2 {
		t.Fatalf("fields = %d, want 2", len(result.Fields))
	}
	if result.Fields[1].Height != 10 || result.Fields[1].ObjectZ != -100 {
		t.Errorf("field 1 height/object_z = %g/%g, want 10/-100", result.Fields[1].Height, result.Fields[1].ObjectZ)
	}
	if len(result.Wavelengths) != 2 {
		t.Fatalf("wavelengths = %d, want 2", len(result.Wavelengths))
	}
	if math.Abs(result.Wavelengths[0].Value-0.0005876) > 1e-12 ||
		math.Abs(result.Wavelengths[1].Value-0.0004861) > 1e-12 {
		t.Errorf("wavelengths = %+v, want 0.0005876 and 0.0004861 mm", result.Wavelengths)
	}
	if result.ReferenceWavelengthIdx != 0 {
		t.Errorf("reference wavelength index = %d, want 0", result.ReferenceWavelengthIdx)
	}
	if result.Wavelengths[1].Weight != 0.5 {
		t.Errorf("wavelength 1 weight = %g, want 0.5", result.Wavelengths[1].Weight)
	}
	// The radial aperture has r_min=2 (an obscuration) which RayWeaver does
	// not represent: the full aperture is used and a warning is recorded.
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "central obscuration") {
		t.Errorf("warnings = %v, want one central-obscuration warning", result.Warnings)
	}
}

// TestParseOptilandNonFiniteJSON checks the Python allow_nan tokens
// (Infinity/-Infinity) that Optiland writes for plane radii and infinite
// object planes; plain encoding/json rejects them.
func TestParseOptilandNonFiniteJSON(t *testing.T) {
	input := `{
  "version": 1.0,
  "name": "planes",
  "aperture": {"type": "imageFNO", "value": 4.0},
  "fields": {
    "fields": [{"x": 0.0, "y": 0.0, "vx": 0.0, "vy": 0.0, "weight": 1.0},
               {"x": 0.0, "y": 5.0, "vx": 0.1, "vy": -0.2, "weight": 0.5}],
    "telecentric": false,
    "field_definition": {"field_type": "AngleField"}
  },
  "wavelengths": {
    "wavelengths": [{"value": 587.6, "is_primary": true, "unit": "nm", "weight": 1.0}],
    "polarization": "ignore"
  },
  "apodization": null,
  "pickups": [],
  "solves": {"solves": []},
  "surface_group": {"surfaces": [
    {"type": "ObjectSurface",
     "geometry": {"type": "Plane", "cs": {"x": 0, "y": 0, "z": -Infinity, "rx": 0, "ry": 0, "rz": 0, "reference_cs": null}, "radius": Infinity},
     "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0.0}, "comment": ""},
    {"type": "Surface", "thickness": 5.0,
     "geometry": {"type": "Plane", "cs": {"x": 0, "y": 0, "z": 0, "rx": 0, "ry": 0, "rz": 0, "reference_cs": null}, "radius": Infinity},
     "material_post": {"type": "Material", "name": "SK16", "reference": "hikari"},
     "is_stop": true, "aperture": null, "comment": "",
     "interaction_model": {"type": "RefractiveReflectiveModel", "is_reflective": false, "coating": null, "bsdf": null}},
    {"type": "Surface", "thickness": 0.0,
     "geometry": {"type": "StandardGeometry", "cs": {"x": 0, "y": 0, "z": 5, "rx": 0, "ry": 0, "rz": 0, "reference_cs": null}, "radius": -50.0, "conic": -0.25},
     "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0.0},
     "is_stop": false, "aperture": null, "comment": "",
     "interaction_model": {"type": "RefractiveReflectiveModel", "is_reflective": false, "coating": null, "bsdf": null}}
  ]}
}`
	result, err := ParseOptiland(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Surfaces) != 2 {
		t.Fatalf("surfaces = %d, want 2", len(result.Surfaces))
	}
	if result.Surfaces[0].Curvature != 0 || result.Surfaces[0].Thickness != 5 {
		t.Errorf("plane = curvature %g thickness %g, want 0/5", result.Surfaces[0].Curvature, result.Surfaces[0].Thickness)
	}
	if result.Surfaces[0].Material.Key != "SK16" {
		t.Errorf("material = %q, want SK16", result.Surfaces[0].Material.Key)
	}
	if result.Surfaces[1].Curvature != -0.02 || result.Surfaces[1].Conic != -0.25 {
		t.Errorf("sphere = curvature %g conic %g, want -0.02/-0.25", result.Surfaces[1].Curvature, result.Surfaces[1].Conic)
	}
	if result.FNO != 4 {
		t.Errorf("FNO = %g, want 4", result.FNO)
	}
	if math.Abs(result.Wavelengths[0].Value-0.0005876) > 1e-12 {
		t.Errorf("nm wavelength = %g mm, want 0.0005876", result.Wavelengths[0].Value)
	}
	if result.Fields[1].Vignetting == nil ||
		result.Fields[1].Vignetting.CompressionX != 0.1 ||
		result.Fields[1].Vignetting.CompressionY != -0.2 {
		t.Errorf("vignetting = %+v, want compression 0.1/-0.2", result.Fields[1].Vignetting)
	}
	if result.StopSurface != 1 {
		t.Errorf("stop = %d, want 1", result.StopSurface)
	}
}

// TestParseOptilandDecenterFixtures reads the Tutorial 4a decenter (dy=1 mm)
// and tilt (rx=5 deg) singles as saved by Optiland 0.6.3. Each affects only
// its own surface; the following surfaces stay on the global axis.
func TestParseOptilandDecenterFixtures(t *testing.T) {
	for _, tc := range []struct {
		name  string
		file  string
		check func(t *testing.T, d types.DecenterStep)
	}{
		{"decenter_y", "testdata/optiland-decenter-dy.json", func(t *testing.T, d types.DecenterStep) {
			if d.Shift.Y != 1 || d.Shift.X != 0 || d.Shift.Z != 0 || d.Tilt != (types.Vec3{}) {
				t.Errorf("decenter = %+v, want shift.y=1 only", d)
			}
		}},
		{"tilt_x", "testdata/optiland-tilt-rx.json", func(t *testing.T, d types.DecenterStep) {
			if math.Abs(d.Tilt.X-5) > 1e-9 || d.Shift != (types.Vec3{}) || d.Tilt.Y != 0 || d.Tilt.Z != 0 {
				t.Errorf("decenter = %+v, want tilt.x=5 deg only", d)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile(tc.file)
			if err != nil {
				t.Fatal(err)
			}
			result, err := ParseOptiland(string(data))
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Surfaces) != 3 {
				t.Fatalf("surfaces = %d, want 3", len(result.Surfaces))
			}
			if len(result.Warnings) != 0 {
				t.Errorf("warnings = %v, want none", result.Warnings)
			}
			first := result.Surfaces[0]
			if len(first.Decenter) != 1 {
				t.Fatalf("surface 1 decenter = %+v, want one step", first.Decenter)
			}
			tc.check(t, first.Decenter[0])
			if math.Abs(first.Curvature-1/19.93) > 1e-12 || first.Thickness != 7 || first.Material.Key != "N-SF11" {
				t.Errorf("surface 1 = curvature %g thickness %g material %q", first.Curvature, first.Thickness, first.Material.Key)
			}
			if result.StopSurface != 1 || result.EntrancePupilDiameter != 25.4 {
				t.Errorf("stop/EPD = %d/%g, want 1/25.4", result.StopSurface, result.EntrancePupilDiameter)
			}
			for i := 1; i < len(result.Surfaces); i++ {
				if len(result.Surfaces[i].Decenter) != 0 {
					t.Errorf("surface %d should have no decenter, got %+v", i+1, result.Surfaces[i].Decenter)
				}
			}
		})
	}
}

// TestParseOptilandMultiAxisDecenter checks the rotation-order decomposition:
// Optiland composes R = Rz*Ry*Rx while one RayWeaver DecenterStep composes
// Rx*Ry*Rz, so a multi-axis pose must become ordered steps whose transform
// equals the Optiland pose, translation included.
func TestParseOptilandMultiAxisDecenter(t *testing.T) {
	input := `{
  "version": 1.0,
  "fields": {"fields": [{"x": 0, "y": 0, "vx": 0, "vy": 0, "weight": 1}], "field_definition": {"field_type": "AngleField"}},
  "wavelengths": {"wavelengths": [{"value": 0.587, "is_primary": true, "unit": "um", "weight": 1}]},
  "surface_group": {"surfaces": [
    {"type": "ObjectSurface", "geometry": {"type": "Plane", "cs": {"z": -Infinity}, "radius": Infinity}, "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0}},
    {"type": "Surface", "thickness": 5.0,
     "geometry": {"type": "Plane", "cs": {"x": 1.0, "y": 2.0, "z": 3.0, "rx": 0.1, "ry": 0.2, "rz": 0.3}, "radius": Infinity},
     "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0}},
    {"type": "Surface", "thickness": 0.0,
     "geometry": {"type": "Plane", "cs": {"x": 0.0, "y": 0.0, "z": 8.0}, "radius": Infinity},
     "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0}}
  ]}
}`
	result, err := ParseOptiland(input)
	if err != nil {
		t.Fatal(err)
	}
	steps := result.Surfaces[0].Decenter
	if len(steps) != 4 {
		t.Fatalf("surface 1 decenter = %+v, want shift + Rz + Ry + Rx steps", steps)
	}
	got := raymath.ComputeDecenterTransform(steps)
	want := types.NewTranslation(types.Vec3{X: 1, Y: 2, Z: 3}).
		Multiply(types.NewRotationZ(0.3)).
		Multiply(types.NewRotationY(0.2)).
		Multiply(types.NewRotationX(0.1))
	assertMatClose(t, got, want, 1e-12)
	// Surface 2 is at z=8 with nominal z=5: a pure z shift of 3.
	steps2 := result.Surfaces[1].Decenter
	if len(steps2) != 1 || steps2[0].Shift.Z != 3 || steps2[0].Tilt != (types.Vec3{}) {
		t.Errorf("surface 2 decenter = %+v, want shift.z=3", steps2)
	}
}

// TestParseOptilandReferenceCS checks the nested coordinate-system chain:
// Optiland globalizes a surface cs through its reference_cs, so the local
// translation is premultiplied by the reference pose.
func TestParseOptilandReferenceCS(t *testing.T) {
	input := `{
  "version": 1.0,
  "fields": {"fields": [{"x": 0, "y": 0, "vx": 0, "vy": 0, "weight": 1}], "field_definition": {"field_type": "AngleField"}},
  "wavelengths": {"wavelengths": [{"value": 0.587, "is_primary": true, "unit": "um", "weight": 1}]},
  "surface_group": {"surfaces": [
    {"type": "ObjectSurface", "geometry": {"type": "Plane", "cs": {"z": -Infinity}, "radius": Infinity}, "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0}},
    {"type": "Surface", "thickness": 5.0,
     "geometry": {"type": "Plane", "cs": {"x": 2.0, "y": 0, "z": 0, "reference_cs": {"x": 10.0, "y": 0, "z": 0, "rx": 0, "ry": 0, "rz": 0, "reference_cs": null}}, "radius": Infinity},
     "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0}},
    {"type": "Surface", "thickness": 0.0,
     "geometry": {"type": "Plane", "cs": {"x": 0, "y": 0, "z": 5.0}, "radius": Infinity},
     "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0}}
  ]}
}`
	result, err := ParseOptiland(input)
	if err != nil {
		t.Fatal(err)
	}
	steps := result.Surfaces[0].Decenter
	if len(steps) != 1 || steps[0].Shift.X != 12 || steps[0].Tilt != (types.Vec3{}) {
		t.Errorf("decenter = %+v, want shift.x=12 (reference x=10 + local x=2)", steps)
	}
}

func assertMatClose(t *testing.T, got, want types.Mat4, tol float64) {
	t.Helper()
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			if math.Abs(got[i][j]-want[i][j]) > tol {
				t.Errorf("matrix[%d][%d] = %g, want %g", i, j, got[i][j], want[i][j])
			}
		}
	}
}

// TestParseOptilandFoldedMirrors reads the Tutorial 4a absolute-coordinate
// four-mirror folded system (zero thicknesses, positions/orientations in cs)
// and checks that mirrors become RayWeaver fold surfaces and that every
// surface's absolute pose after Precompute matches Optiland's coordinate
// system.
func TestParseOptilandFoldedMirrors(t *testing.T) {
	data, err := os.ReadFile("testdata/optiland-folded-mirrors.json")
	if err != nil {
		t.Fatal(err)
	}
	result, err := ParseOptiland(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	if len(result.Surfaces) != 10 {
		t.Fatalf("surfaces = %d, want 10", len(result.Surfaces))
	}
	if result.StopSurface != 4 || result.EntrancePupilDiameter != 5 {
		t.Errorf("stop/EPD = %d/%g, want 4/5", result.StopSurface, result.EntrancePupilDiameter)
	}
	for _, id := range []int{4, 5, 6, 9} {
		s := result.Surfaces[id-1]
		if !s.Reflect {
			t.Errorf("surface %d should be reflect: true", id)
		}
		if len(s.Decenter) == 0 {
			t.Fatalf("surface %d has no decenter/fold steps", id)
		}
		last := s.Decenter[len(s.Decenter)-1]
		if last != (types.DecenterStep{Tilt: types.Vec3{Y: 180}, Scope: types.ScopeBoth}) {
			t.Errorf("surface %d last decenter step = %+v, want the fold step", id, last)
		}
	}
	for _, id := range []int{1, 2, 3, 7, 8, 10} {
		if result.Surfaces[id-1].Reflect {
			t.Errorf("surface %d should not be reflective", id)
		}
	}
	// Absolute poses from Optiland's JSON (rx only; degrees -> radians).
	poses := []struct {
		x, y, z float64
		rx      float64
	}{
		{0, 0, 0, 0},
		{0, 0, 10, 0},
		{0, 0, 15, 0},
		{0, 0, 25, -math.Pi / 4},
		{0, -15, 25, -math.Pi / 4},
		{0, -15, 45, math.Pi / 4},
		{0, -10, 45, math.Pi / 2},
		{0, -5, 45, math.Pi / 2},
		{0, 10, 45, math.Pi / 4},
		{0, 10, 55, 0},
	}
	surface.Precompute(result.Surfaces)
	for i, p := range poses {
		want := types.NewTranslation(types.Vec3{X: p.x, Y: p.y, Z: p.z}).
			Multiply(types.NewRotationX(p.rx))
		got := result.Surfaces[i].LocalToGlobal
		for r := 0; r < 4; r++ {
			for c := 0; c < 4; c++ {
				if math.Abs(got[r][c]-want[r][c]) > 1e-9 {
					t.Errorf("surface %d pose[%d][%d] = %g, want %g", i+1, r, c, got[r][c], want[r][c])
				}
			}
		}
	}
}

// TestParseOptilandUnsupported warnings: unsupported geometry, decenter,
// reflection, coating, pickups/solves and AbbeMaterial mapping.
func TestParseOptilandUnsupportedAndApertures(t *testing.T) {
	input := `{
  "version": 2.0,
  "name": "warn",
  "aperture": {"type": "objectNA", "value": 0.2},
  "fields": {
    "fields": [{"x": 0, "y": 0, "vx": 0, "vy": 0, "weight": 1}],
    "telecentric": true,
    "field_definition": {"field_type": "ParaxialImageHeightField"}
  },
  "wavelengths": {"wavelengths": [{"value": 0.55, "is_primary": true, "unit": "um", "weight": 1}], "polarization": "ignore"},
  "apodization": {"type": "Gaussian"},
  "pickups": [{"source_surface_idx": 1}],
  "solves": {"solves": [{"type": "x"}]},
  "sequences": {"ghost": [0, 1]},
  "surface_group": {"surfaces": [
    {"type": "ObjectSurface", "geometry": {"type": "Plane", "cs": {"z": -Infinity}, "radius": Infinity},
     "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0.0}},
    {"type": "Surface", "thickness": 3.0,
     "geometry": {"type": "ZernikePolynomialGeometry", "cs": {"x": 1.0, "rx": 2.0, "z": 0}, "radius": 40.0, "conic": 0.0},
     "material_post": {"type": "AbbeMaterial", "index": 1.7, "abbe": 30.0},
     "is_stop": false, "aperture": {"type": "RectangularAperture"}, "comment": "",
     "interaction_model": {"type": "RefractiveReflectiveModel", "is_reflective": true, "coating": {"type": "SimpleCoating"}, "bsdf": null}},
    {"type": "Surface", "thickness": 0.0,
     "geometry": {"type": "EvenAsphere", "cs": {"z": 3}, "radius": 0.0, "conic": 0.0, "coefficients": [0.01, 0.0, 2e-8]},
     "material_post": {"type": "AbbeMaterialE", "index": 1.8, "abbe": 25.0},
     "is_stop": false, "aperture": null, "comment": "",
     "interaction_model": {"type": "RefractiveReflectiveModel", "is_reflective": false, "coating": null, "bsdf": null}}
  ]}
}`
	result, err := ParseOptiland(input)
	if err != nil {
		t.Fatal(err)
	}
	if result.NumericalAperture != 0.2 {
		t.Errorf("NA = %g, want 0.2", result.NumericalAperture)
	}
	if result.Fields[0].ImageHeight != 0 {
		t.Errorf("on-axis image height = %g, want 0", result.Fields[0].ImageHeight)
	}
	if result.Fields[0].ImageHeightKind != "paraxial" {
		t.Errorf("image height kind = %q, want paraxial", result.Fields[0].ImageHeightKind)
	}
	s := result.Surfaces[0]
	if math.Abs(s.Curvature-1.0/40.0) > 1e-12 || s.Material.ND != 1.7 || s.Material.VD != 30.0 {
		t.Errorf("surface 1 = curvature %g material %+v, want 0.025 and 1.7/30", s.Curvature, s.Material)
	}
	// cs x=1, rx=2 rad on a reflective first surface: the physical pose is
	// T(1,0,0)*Rx(2 rad) and the fold step (scope: both) is appended last.
	if !s.Reflect {
		t.Error("surface 1 should be a fold mirror")
	}
	if len(s.Decenter) < 2 || s.Decenter[len(s.Decenter)-1] != (types.DecenterStep{Tilt: types.Vec3{Y: 180}, Scope: types.ScopeBoth}) {
		t.Fatalf("surface 1 decenter = %+v, want physical steps then the fold step", s.Decenter)
	}
	gotPose := raymath.ComputeDecenterTransform(s.Decenter)
	wantPose := types.NewTranslation(types.Vec3{X: 1}).Multiply(types.NewRotationX(2))
	if math.Abs(gotPose[0][3]-wantPose[0][3]) > 1e-9 {
		t.Errorf("surface 1 pose x = %g, want 1", gotPose[0][3])
	}
	// EvenAsphere coefficients[0] is r^2 and was dropped; the rest become
	// RayWeaver's r^4.. list (index 0 and 2 survive).
	if len(result.Surfaces[1].Coefficients) != 2 || result.Surfaces[1].Coefficients[1] != 2e-8 {
		t.Errorf("surface 2 coefficients = %v, want [0 2e-8]", result.Surfaces[1].Coefficients)
	}
	if !result.Surfaces[1].Material.HasModel() || result.Surfaces[1].Material.ND != 1.8 {
		t.Errorf("surface 2 material = %+v, want model 1.8/25", result.Surfaces[1].Material)
	}
	joined := strings.Join(result.Warnings, "\n")
	for _, want := range []string{
		"0.01", "not supported; imported as a sphere",
		"aperture type", "AbbeMaterialE", "coating", "apodization",
		"pickups", "solves", "multi-sequence", "telecentric", "version 2",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings missing %q:\n%s", want, joined)
		}
	}
}

// TestParseOptilandSurfaceTypes reads a fixture written by Optiland containing
// OddAsphere (mapped to radial_polynomial), ThinLensInteractionModel (mapped to
// thin_lens with its Optiland formula) and PhaseInteractionModel with a
// RadialPhaseProfile (mapped to phase_fresnel).
func TestParseOptilandSurfaceTypes(t *testing.T) {
	data, err := os.ReadFile("testdata/optiland-surface-types.json")
	if err != nil {
		t.Fatal(err)
	}
	result, err := ParseOptiland(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	if len(result.Surfaces) != 4 {
		t.Fatalf("surfaces = %d, want 4", len(result.Surfaces))
	}
	odd := result.Surfaces[0]
	if odd.Type != types.RadialPolynomial || math.Abs(odd.Curvature-0.1) > 1e-12 || odd.Conic != -0.5 ||
		len(odd.Coefficients) != 4 || odd.Coefficients[2] != 0.001 || odd.Coefficients[3] != 1e-5 {
		t.Errorf("odd asphere = %+v, want radial_polynomial cv .1 conic -.5 coefficients [0 0 .001 1e-5]", odd)
	}
	thin := result.Surfaces[1]
	if thin.Type != types.ThinLens || thin.FocalLength != 5 || thin.ThinLensKind != types.ThinLensKindOptiland ||
		thin.Thickness != 10 {
		t.Errorf("thin lens = %+v, want thin_lens focal 5 optiland kind thickness 10", thin)
	}
	phase := result.Surfaces[2]
	if phase.Type != types.PhaseFresnel || phase.NormRadius != 1 || phase.DesignWavelength != 0 ||
		phase.DiffractionOrder != 1 || len(phase.PhaseCoefficients) != 2 ||
		phase.PhaseCoefficients[0] != -0.01 || phase.PhaseCoefficients[1] != 0 {
		t.Errorf("phase surface = %+v, want phase_fresnel normR 1 order 1 coefficients [-.01 0]", phase)
	}

	// Reference intersections from Optiland tracing the same fixture at the
	// d-line for an on-axis and an oblique ray.
	surface.Precompute(result.Surfaces)
	gc := glass.NewCatalog()
	for _, g := range result.GlassEntries {
		gc.Add(g)
	}
	eng := ray.NewEngine(gc, nil)
	cases := []struct {
		name string
		in   types.RayState
		want []types.Vec3
	}{
		{
			name: "axis",
			in:   types.RayState{Origin: types.Vec3{Y: 1, Z: -10}, Direction: types.Vec3{Z: 1}},
			want: []types.Vec3{
				{Y: 1, Z: 0.05107266},
				{Y: 1, Z: 10},
				{Y: -1, Z: 20},
				{Y: -3.00001984, Z: 30},
			},
		},
		{
			name: "oblique",
			in:   types.RayState{Origin: types.Vec3{Y: 1, Z: -10}, Direction: types.Vec3{Y: 0.02, Z: 1}},
			want: []types.Vec3{
				{Y: 1.20148128, Z: 0.07406382},
				{Y: 1.4, Z: 10},
				{Y: -1.2, Z: 20},
				{Y: -3.80002476, Z: 30},
			},
		},
	}
	for _, tc := range cases {
		work := append([]types.Surface(nil), result.Surfaces...)
		r := types.Ray{ID: tc.name, Wavelength: 0.0005875618, Path: []int{1, 2, 3, 4}, Initial: tc.in}
		res := eng.TraceRay(r, work, false)
		if res.Error != "" {
			t.Fatalf("%s: trace failed: %s", tc.name, res.Error)
		}
		for i := range tc.want {
			assertOptilandTracePoint(t, res.Surfaces[i], tc.want[i], 2e-5)
		}
	}
}

func assertOptilandTracePoint(t *testing.T, got types.SurfaceResult, want types.Vec3, tol float64) {
	t.Helper()
	if math.Abs(got.Position.X-want.X) > tol ||
		math.Abs(got.Position.Y-want.Y) > tol ||
		math.Abs(got.Position.Z-want.Z) > tol {
		t.Errorf("surface %d position = (%.8f, %.8f, %.8f), want (%.8f, %.8f, %.8f)",
			got.SurfaceID, got.Position.X, got.Position.Y, got.Position.Z, want.X, want.Y, want.Z)
	}
}

// TestParseOptilandInlineMaterials reads a document carrying self-contained
// DataMaterial entries: native formula mapping (Sellmeier/Cauchy) and the
// tabulated fallback for an unsupported formula.
func TestParseOptilandInlineMaterials(t *testing.T) {
	data, err := os.ReadFile("testdata/optiland-inline-materials.json")
	if err != nil {
		t.Fatal(err)
	}
	result, err := ParseOptiland(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Surfaces) != 10 {
		t.Fatalf("surfaces = %d, want 10", len(result.Surfaces))
	}
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "formula 7") {
		t.Errorf("warnings = %v, want the formula-7 table conversion warning", result.Warnings)
	}
	find := func(label string) *types.Glass {
		for i := range result.GlassEntries {
			if result.GlassEntries[i].Label == label {
				return &result.GlassEntries[i]
			}
		}
		return nil
	}
	sell := find("Sell1")
	if sell == nil {
		t.Fatal("Sell1 glass entry missing")
	}
	if sell.Type != types.GlassTypeCatalog || sell.DispersionFormula != types.Sellmeier1 {
		t.Errorf("Sell1 = %+v, want cartesian sellmeier_1", sell)
	}
	wantSell := []float64{0.5, 0.01 * 0.01, 0.3, 0.02 * 0.02, 0, 0}
	if len(sell.Coefficients) != len(wantSell) {
		t.Errorf("Sell1 coefficients = %v, want %v", sell.Coefficients, wantSell)
	} else {
		for i := range wantSell {
			if math.Abs(sell.Coefficients[i]-wantSell[i]) > 1e-12 {
				t.Errorf("Sell1 coefficient %d = %g, want %g", i, sell.Coefficients[i], wantSell[i])
			}
		}
	}
	if n, err := glass.CalcRefractiveIndex(sell, 0.0005876); err != nil || math.Abs(n-1.34182443) > 1e-6 {
		t.Errorf("Sell1 n(0.5876) = %g (%v), want 1.34182443", n, err)
	}

	tab := find("TabN")
	if tab == nil || tab.Type != types.GlassTypeTabulated || len(tab.RefractiveIndices) != 3 {
		t.Fatalf("TabN = %+v, want tabulated 3-point table", tab)
	}
	if math.Abs(tab.RefractiveIndices[1].Wavelength-0.0005) > 1e-12 || tab.RefractiveIndices[1].Value != 1.58 {
		t.Errorf("TabN sample 1 = %+v, want 0.0005 mm -> 1.58", tab.RefractiveIndices[1])
	}
	if n, err := glass.CalcRefractiveIndex(tab, 0.00055); err != nil || math.Abs(n-1.5740625) > 1e-6 {
		t.Errorf("TabN n(0.55um) = %g (%v), want 1.5740625", n, err)
	}

	cau := find("Cau1")
	if cau == nil || cau.DispersionFormula != types.Cauchy {
		t.Fatalf("Cau1 = %+v, want cauchy", cau)
	}
	if n, err := glass.CalcRefractiveIndex(cau, 0.0005876); err != nil || math.Abs(n-1.53978026) > 1e-6 {
		t.Errorf("Cau1 n(0.5876) = %g (%v), want 1.53978026", n, err)
	}

	fb := find("Fallback7")
	if fb == nil || fb.Type != types.GlassTypeTabulated || len(fb.RefractiveIndices) != 241 {
		t.Fatalf("Fallback7 = %+v, want tabulated 241-point table", fb)
	}
	if n, err := glass.CalcRefractiveIndex(fb, 0.0005876); err != nil || math.Abs(n-1.54148722) > 1e-4 {
		t.Errorf("Fallback7 n(0.5876) = %g (%v), want ~1.54148722", n, err)
	}

	// Surfaces carry the corresponding material keys.
	wantKeys := map[int]string{
		2: "Sell1", 4: "TabN", 6: "Cau1", 8: "Fallback7",
	}
	for id, key := range wantKeys {
		if got := result.Surfaces[id-1].Material.Key; got != key {
			t.Errorf("surface %d material = %q, want %q", id, got, key)
		}
	}
}

// TestParseOptilandMultiConfig reads an Optiland MultiConfiguration document
// (three zoom positions with different thickness/radius) and checks per-config
// surfaces, fields, wavelengths, stop and aperture.
func TestParseOptilandMultiConfig(t *testing.T) {
	data, err := os.ReadFile("testdata/optiland-multiconfig.json")
	if err != nil {
		t.Fatal(err)
	}
	result, err := ParseOptiland(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Surfaces) != 7 {
		t.Fatalf("base surfaces = %d, want 7", len(result.Surfaces))
	}
	if len(result.ConfigSurfaces) != 2 {
		t.Fatalf("extra config surfaces = %d, want 2 (keys 2 and 3)", len(result.ConfigSurfaces))
	}
	base := result.Surfaces[4]
	if math.Abs(base.Thickness-2.95208) > 1e-9 {
		t.Errorf("base surface 5 thickness = %g, want 2.95208", base.Thickness)
	}
	for key, wantThick := range map[int]float64{2: 36.0, 3: 48.0} {
		surfs, ok := result.ConfigSurfaces[key]
		if !ok || len(surfs) != 7 {
			t.Fatalf("config key %d surfaces missing (len %d)", key, len(surfs))
		}
		if math.Abs(surfs[4].Thickness-wantThick) > 1e-9 {
			t.Errorf("config key %d surface 5 thickness = %g, want %g", key, surfs[4].Thickness, wantThick)
		}
		wantCurv := -1.0 / 20.0
		if key == 3 {
			wantCurv = -1.0 / 24.0
		}
		if math.Abs(surfs[2].Curvature-wantCurv) > 1e-12 {
			t.Errorf("config key %d surface 3 curvature = %g, want %g", key, surfs[2].Curvature, wantCurv)
		}
		if len(ConfigFields(result, key)) != 3 {
			t.Errorf("config key %d fields = %d, want 3", key, len(ConfigFields(result, key)))
		}
		if len(ConfigWavelengths(result, key)) != 3 {
			t.Errorf("config key %d wavelengths = %d, want 3", key, len(ConfigWavelengths(result, key)))
		}
		if StopSurfaceFor(result, key) != 4 {
			t.Errorf("config key %d stop = %d, want 4", key, StopSurfaceFor(result, key))
		}
		if a := ApertureFor(result, key); a == nil || a.EntrancePupilDiameter != 10 {
			t.Errorf("config key %d aperture = %+v, want EPD 10", key, a)
		}
	}
	if got := ConfigIndexes(result); len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Errorf("ConfigIndexes = %v, want [2 3]", got)
	}
	if len(result.Warnings) == 0 {
		t.Error("expected a warning that cross-configuration pickups/links are not imported")
	} else if !strings.Contains(strings.Join(result.Warnings, "\n"), "links") {
		t.Errorf("warnings = %v, want link warning", result.Warnings)
	}
}

// TestOptilandFormulaMapping checks the exact formula algebra maps for the
// refractiveindex.info formulas with a RayWeaver equivalent against Optiland
// 0.6.3 evaluations at 0.5876 um.
func TestOptilandFormulaMapping(t *testing.T) {
	cases := []struct {
		name    string
		formula string
		c       []float64
		want    float64
	}{
		{"sellmeier squared", "formula 1", []float64{0, 0.5, 0.01, 0.3, 0.02}, 1.34182443},
		{"sellmeier direct", "formula 2", []float64{0, 0.5, 0.01, 0.3, 0.02}, 1.35401595},
		{"laurent pattern", "formula 3", []float64{2.0, 0.01, 2, 0.001, -2, 0.0001, -4, 0.00001, -6, 0.000001, -8}, 1.41686313},
		{"cauchy", "formula 5", []float64{1.5, 0.01, -2, 0.001, -4, 0.0001, -6}, 1.53978026},
	}
	for _, tc := range cases {
		f, coeffs, ok := optilandFormulaToGlass(tc.formula, tc.c)
		if !ok {
			t.Errorf("%s: formula %q was not mapped", tc.name, tc.formula)
			continue
		}
		g := &types.Glass{Type: types.GlassTypeCatalog, DispersionFormula: f, Coefficients: coeffs}
		n, err := glass.CalcRefractiveIndex(g, 0.0005876)
		if err != nil || math.Abs(n-tc.want) > 1e-6 {
			t.Errorf("%s: mapped n(0.5876) = %g (%v), want %g", tc.name, n, err, tc.want)
		}
	}
}

// TestParseOptilandStopSizeAndFieldKind covers float_by_stop_size (its value
// is the stop's full clear diameter) and the real image-height field kind.
func TestParseOptilandStopSizeAndFieldKind(t *testing.T) {
	input := `{
  "version": 1.0,
  "aperture": {"type": "float_by_stop_size", "value": 6.0},
  "fields": {
    "fields": [{"x": 0, "y": 0, "vx": 0, "vy": 0, "weight": 1},
               {"x": 0, "y": 5.0, "vx": 0, "vy": 0, "weight": 1}],
    "field_definition": {"field_type": "RealImageHeightField"}
  },
  "wavelengths": {"wavelengths": [{"value": 0.587, "is_primary": true, "unit": "um", "weight": 1}], "polarization": "ignore"},
  "surface_group": {"surfaces": [
    {"type": "ObjectSurface", "geometry": {"type": "Plane", "cs": {"z": -Infinity}, "radius": Infinity},
     "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0.0}},
    {"type": "Surface", "thickness": 5.0, "is_stop": true,
     "geometry": {"type": "Plane", "cs": {"z": 0}, "radius": Infinity},
     "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0.0},
     "aperture": null, "interaction_model": {"type": "RefractiveReflectiveModel", "is_reflective": false, "coating": null, "bsdf": null}},
    {"type": "Surface", "thickness": 0.0,
     "geometry": {"type": "Plane", "cs": {"z": 5}, "radius": Infinity},
     "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0.0},
     "aperture": null, "interaction_model": {"type": "RefractiveReflectiveModel", "is_reflective": false, "coating": null, "bsdf": null}}
  ]}
}`
	result, err := ParseOptiland(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	if len(result.Fields) != 2 || result.Fields[1].ImageHeight != 5 || result.Fields[1].ImageHeightKind != "real" {
		t.Errorf("fields = %+v, want real image height 5", result.Fields)
	}
	if result.StopSurface != 1 {
		t.Errorf("stop = %d, want 1", result.StopSurface)
	}
	if result.Surfaces[0].Diameter != 6 {
		t.Errorf("stop diameter = %g, want 6 (float_by_stop_size value)", result.Surfaces[0].Diameter)
	}
	if result.EntrancePupilDiameter != 0 || result.FNO != 0 || result.NumericalAperture != 0 {
		t.Errorf("float_by_stop_size should not set a brightness aperture: %+v", result)
	}
}

func TestParseOptilandEPDStopIsReference(t *testing.T) {
	input := `{
  "version": 1.0,
  "aperture": {"type": "EPD", "value": 10.0},
  "fields": {"fields": [{"x": 0, "y": 0, "vx": 0, "vy": 0, "weight": 1}],
             "field_definition": {"field_type": "AngleField"}},
  "wavelengths": {"wavelengths": [{"value": 0.587, "is_primary": true, "unit": "um", "weight": 1}], "polarization": "ignore"},
  "surface_group": {"surfaces": [
    {"type": "ObjectSurface", "geometry": {"type": "Plane", "cs": {"z": -Infinity}, "radius": Infinity},
     "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0.0}},
    {"type": "Surface", "thickness": 5.0,
     "geometry": {"type": "Plane", "cs": {"z": 0}, "radius": Infinity},
     "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0.0},
     "is_stop": true, "aperture": null,
     "interaction_model": {"type": "RefractiveReflectiveModel", "is_reflective": false}},
    {"type": "Surface", "thickness": 0.0,
     "geometry": {"type": "Plane", "cs": {"z": 5}, "radius": Infinity},
     "material_post": {"type": "IdealMaterial", "index": 1.0, "absorp": 0.0},
     "aperture": null,
     "interaction_model": {"type": "RefractiveReflectiveModel", "is_reflective": false}}
  ]}
}`
	result, err := ParseOptiland(input)
	if err != nil {
		t.Fatal(err)
	}
	if !result.StopReference {
		t.Error("EPD stop with no surface aperture should be marked StopReference")
	}
	if result.StopSurface != 1 || result.Surfaces[0].Diameter != 0 {
		t.Errorf("stop=%d diameter=%g, want 1 / 0", result.StopSurface, result.Surfaces[0].Diameter)
	}
}
