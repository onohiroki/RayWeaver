package importer

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// Helpers for building small RayOptics json_tricks documents.

func roaTyped(class string, attrs map[string]any) map[string]any {
	return map[string]any{
		"__instance_type__": []string{"rayoptics.test", class},
		"attributes":        attrs,
	}
}

func roaProfile(class string, attrs map[string]any) map[string]any {
	return roaTyped(class, attrs)
}

func roaMedium(class string, attrs map[string]any) map[string]any {
	if attrs == nil {
		attrs = map[string]any{}
	}
	return roaTyped(class, attrs)
}

func roaGap(thi any, medium map[string]any) map[string]any {
	if medium == nil {
		medium = roaMedium("Air", nil)
	}
	return roaTyped("Gap", map[string]any{"thi": thi, "medium": medium})
}

func roaSurface(profileID string, attrs map[string]any) map[string]any {
	if attrs == nil {
		attrs = map[string]any{}
	}
	if _, ok := attrs["interact_mode"]; !ok {
		attrs["interact_mode"] = "transmit"
	}
	if profileID != "" {
		attrs["profile_id"] = profileID
	}
	return roaTyped("Surface", attrs)
}

func roaDoc(t *testing.T, ifcs, gaps []map[string]any, opticalSpec map[string]any, profiles map[string]any, dims string) string {
	t.Helper()
	model := map[string]any{
		"ro_version":   "0.9.12",
		"seq_model":    roaTyped("SequentialModel", map[string]any{"ifcs": ifcs, "gaps": gaps}),
		"profile_dict": profiles,
	}
	if opticalSpec != nil {
		model["optical_spec"] = roaTyped("OpticalSpecs", opticalSpec)
	}
	if dims != "" {
		model["system_spec"] = roaTyped("SystemSpec", map[string]any{"_dimensions": dims})
	}
	b, err := json.Marshal(map[string]any{"optical_model": roaTyped("OpticalModel", model)})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func findGlassEntry(entries []types.Glass, label string) *types.Glass {
	for i := range entries {
		if strings.EqualFold(entries[i].Label, label) {
			return &entries[i]
		}
	}
	return nil
}

func hasWarning(warnings []string, substr string) bool {
	for _, w := range warnings {
		if strings.Contains(w, substr) {
			return true
		}
	}
	return false
}

// TestParseRayOpticsFixture reads a document written by RayOptics 0.9.12
// (OpticalModel.save_model) and checks the core mapping: Spherical/Conic/
// EvenPolynomial profiles, catalog and model glasses, clear circular aperture,
// max_aperture diameters, stop, wavelengths, fields with vignetting and the
// entrance-pupil aperture.
func TestParseRayOpticsFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/rayoptics-core.roa")
	if err != nil {
		t.Fatal(err)
	}
	result, err := ParseRayOptics(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	if len(result.Surfaces) != 6 {
		t.Fatalf("surfaces = %d, want 6", len(result.Surfaces))
	}

	s1 := result.Surfaces[0]
	if s1.ID != 1 || s1.Type != types.Sphere || s1.Curvature != 0.02 || s1.Conic != 0 ||
		s1.Thickness != 4 || s1.Diameter != 24 || s1.Material.Key != "N-BK7" {
		t.Errorf("surface 1 = %+v, want sphere cv .02 conic 0 thi 4 dia 24 N-BK7", s1)
	}
	s2 := result.Surfaces[1]
	if s2.Type != types.Sphere || s2.Curvature != -0.012 || s2.Conic != -0.5 ||
		s2.Thickness != 2.5 || s2.Diameter != 20 || s2.Material.Key != "S-LAL12" {
		t.Errorf("surface 2 = %+v, want conic cv -.012 cc -.5 thi 2.5 dia 20 S-LAL12", s2)
	}
	s3 := result.Surfaces[2]
	if s3.Type != types.AspherePolynomial || s3.Curvature != 0.015 || s3.Conic != -1.0 ||
		s3.Thickness != 3 || s3.Diameter != 16 || s3.Material.Key != "FC5" {
		t.Errorf("surface 3 = %+v, want asphere cv .015 cc -1 thi 3 dia 16 FC5", s3)
	}
	if len(s3.Coefficients) != 2 || s3.Coefficients[0] != 1e-5 || s3.Coefficients[1] != -2e-8 {
		t.Errorf("surface 3 coefficients = %v, want [1e-5 -2e-8]", s3.Coefficients)
	}
	s4 := result.Surfaces[3]
	if s4.Material.Key != "" || s4.Material.ND != 1.6 || s4.Material.VD != 40 {
		t.Errorf("surface 4 material = %+v, want inline model glass nd 1.6 vd 40", s4.Material)
	}
	s5 := result.Surfaces[4]
	if s5.Thickness != 35 || s5.Material.Key != "" || s5.Material.ND != 0 {
		t.Errorf("surface 5 = %+v, want air thickness 35", s5)
	}
	image := result.Surfaces[5]
	if image.ID != 6 || image.Thickness != 0 || image.Diameter != 18 || image.Material.Key != "" {
		t.Errorf("image surface = %+v, want plane thickness 0 dia 18 air", image)
	}
	if result.StopSurface != 2 || result.ImageSurface != 6 {
		t.Errorf("stop/image = %d/%d, want 2/6", result.StopSurface, result.ImageSurface)
	}
	if result.EntrancePupilDiameter != 10 || result.FNO != 0 || result.NumericalAperture != 0 {
		t.Errorf("aperture = EPD %g FNO %g NA %g, want EPD 10", result.EntrancePupilDiameter, result.FNO, result.NumericalAperture)
	}

	// Wavelengths are stored in nm and converted to mm; the 0-based reference
	// wavelength index is preserved.
	if len(result.Wavelengths) != 3 || result.ReferenceWavelengthIdx != 1 {
		t.Fatalf("wavelengths = %+v ref %d, want 3 waves ref 1", result.Wavelengths, result.ReferenceWavelengthIdx)
	}
	if math.Abs(result.Wavelengths[0].Value-0.0004861327) > 1e-15 ||
		math.Abs(result.Wavelengths[1].Value-0.0005875618) > 1e-15 ||
		math.Abs(result.Wavelengths[2].Value-0.0006562725) > 1e-15 {
		t.Errorf("wavelength values = %+v", result.Wavelengths)
	}
	if result.Wavelengths[0].Weight != 0.5 || result.Wavelengths[1].Weight != 1 || result.Wavelengths[2].Weight != 0.5 {
		t.Errorf("wavelength weights = %+v", result.Wavelengths)
	}

	// Fields: object angles, weights, direction for off-axis fields and CODE V
	// / ZEMAX vignetting factors converted to the ellipse parameters.
	if len(result.Fields) != 3 {
		t.Fatalf("fields = %d, want 3", len(result.Fields))
	}
	if result.Fields[0].AngleDeg != 0 || result.Fields[0].Weight != 1 {
		t.Errorf("field 0 = %+v", result.Fields[0])
	}
	f1 := result.Fields[1]
	if f1.AngleDeg != 8 || f1.Weight != 0.5 || len(f1.Direction) != 0 {
		t.Errorf("field 1 = %+v, want angle 8 weight .5 no direction", f1)
	}
	if f1.Vignetting == nil {
		t.Fatal("field 1 vignetting is nil")
	}
	if math.Abs(f1.Vignetting.DecenterX-(-0.2)) > 1e-12 ||
		math.Abs(f1.Vignetting.CompressionX-0) > 1e-12 ||
		math.Abs(f1.Vignetting.DecenterY-(-0.075)) > 1e-12 ||
		math.Abs(f1.Vignetting.CompressionY-0.025) > 1e-12 {
		t.Errorf("field 1 vignetting = %+v, want dx -.2 cx 0 dy -.075 cy .025", f1.Vignetting)
	}
	f2 := result.Fields[2]
	if f2.AngleDeg != 5 || f2.Weight != 0.25 || len(f2.Direction) != 2 || f2.Direction[0] != 3 || f2.Direction[1] != 4 {
		t.Errorf("field 2 = %+v, want angle 5 dir [3 4] weight .25", f2)
	}

	// Glass mapping: Schott/Hoya use the Schott polynomial, Ohara uses
	// Sellmeier with its [K1,K2,K3,L1,L2,L3] ordering; the computed indices
	// match RayOptics 0.9.12 at 550 nm.
	checks := []struct {
		label string
		form  types.DispersionFormula
		n550  float64
	}{
		{"N-BK7", types.Sellmeier1, 1.5185223876207927},
		{"S-LAL12", types.Sellmeier1, 1.6805150236409876},
		{"FC5", types.Schott, 1.4889701826592532},
	}
	for _, tc := range checks {
		g := findGlassEntry(result.GlassEntries, tc.label)
		if g == nil {
			t.Errorf("glass %q missing from entries", tc.label)
			continue
		}
		if g.Type != types.GlassTypeCatalog || g.DispersionFormula != tc.form {
			t.Errorf("glass %q type/formula = %q/%q, want catalog/%q", tc.label, g.Type, g.DispersionFormula, tc.form)
		}
		n, err := glass.CalcRefractiveIndex(g, 0.000550)
		if err != nil {
			t.Errorf("glass %q index: %v", tc.label, err)
			continue
		}
		if math.Abs(n-tc.n550) > 1e-12 {
			t.Errorf("glass %q n(550nm) = %.15g, want %.15g", tc.label, n, tc.n550)
		}
	}
}

func TestParseRayOpticsFieldsAndAperture(t *testing.T) {
	profiles := map[string]any{
		"p0": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p1": roaProfile("Spherical", map[string]any{"cv": 0.01}),
		"p2": roaProfile("Spherical", map[string]any{"cv": 0.0}),
	}
	ifcs := []map[string]any{
		roaSurface("p0", map[string]any{"interact_mode": "dummy"}),
		roaSurface("p1", map[string]any{"max_aperture": 2.0}),
		roaSurface("p2", map[string]any{"interact_mode": "dummy"}),
	}
	gaps := []map[string]any{
		roaGap(50.0, nil),
		roaGap(5.0, nil),
	}
	ospec := map[string]any{
		"pupil": roaTyped("PupilSpec", map[string]any{
			"_key":  []string{"aperture", "object", "NA"},
			"value": 0.25,
		}),
		"field_of_view": roaTyped("FieldSpec", map[string]any{
			"_key":          []string{"field", "object", "height"},
			"_value":        10.0,
			"is_relative":   true,
			"is_wide_angle": false,
			"fields": []any{
				roaTyped("Field", map[string]any{"_x": 0.0, "_y": 0.0, "wt": 1.0}),
				roaTyped("Field", map[string]any{"_x": 0.3, "_y": 0.4, "wt": 0.5}),
			},
		}),
		"spectral_region": roaTyped("WvlSpec", map[string]any{
			"wavelengths":   []float64{500, 600},
			"spectral_wts":  []float64{1, 2},
			"reference_wvl": 1,
		}),
	}
	result, err := ParseRayOptics(roaDoc(t, ifcs, gaps, ospec, profiles, "mm"))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	if len(result.Surfaces) != 2 {
		t.Fatalf("surfaces = %d, want 2", len(result.Surfaces))
	}
	if s := result.Surfaces[0]; s.Curvature != 0.01 || s.Thickness != 5 || s.Diameter != 4 {
		t.Errorf("surface 1 = %+v, want cv .01 thi 5 dia 4", s)
	}
	if result.NumericalAperture != 0.25 || result.EntrancePupilDiameter != 0 || result.FNO != 0 {
		t.Errorf("aperture = EPD %g FNO %g NA %g, want NA .25", result.EntrancePupilDiameter, result.FNO, result.NumericalAperture)
	}
	if len(result.Fields) != 2 {
		t.Fatalf("fields = %d, want 2", len(result.Fields))
	}
	f := result.Fields[1]
	if f.Height != 5 || f.ObjectZ != -50 || f.Weight != 0.5 {
		t.Errorf("relative object-height field = %+v, want height 5 object_z -50 weight .5", f)
	}
	if len(f.Direction) != 2 || f.Direction[0] != 3 || f.Direction[1] != 4 {
		t.Errorf("field direction = %v, want [3 4]", f.Direction)
	}
	if result.ReferenceWavelengthIdx != 1 || len(result.Wavelengths) != 2 ||
		result.Wavelengths[0].Value != 0.0005 || result.Wavelengths[1].Value != 0.0006 ||
		result.Wavelengths[0].Weight != 1 || result.Wavelengths[1].Weight != 2 {
		t.Errorf("wavelengths = %+v ref %d", result.Wavelengths, result.ReferenceWavelengthIdx)
	}
}

func TestParseRayOpticsImageHeightAndUnits(t *testing.T) {
	profiles := map[string]any{
		"p0": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p1": roaProfile("EvenPolynomial", map[string]any{"cv": 0.2, "cc": 0.5, "coefs": []float64{0, 0.001}}),
		"p2": roaProfile("Spherical", map[string]any{"cv": 0.0}),
	}
	ifcs := []map[string]any{
		roaSurface("p0", map[string]any{"interact_mode": "dummy"}),
		roaSurface("p1", map[string]any{"max_aperture": 2.0}),
		roaSurface("p2", map[string]any{"interact_mode": "dummy"}),
	}
	gaps := []map[string]any{
		roaGap(1e10, nil),
		roaGap(0.5, nil),
	}
	ospec := map[string]any{
		"pupil": roaTyped("PupilSpec", map[string]any{
			"_key":  []string{"aperture", "image", "f/#"},
			"value": 4.5,
		}),
		"field_of_view": roaTyped("FieldSpec", map[string]any{
			"_key":   []string{"field", "image", "real height"},
			"_value": 2.0,
			"fields": []any{
				roaTyped("Field", map[string]any{"_x": 0.0, "_y": 0.0, "wt": 1.0}),
				roaTyped("Field", map[string]any{"_x": 0.0, "_y": 1.5, "wt": 1.0}),
			},
		}),
	}
	result, err := ParseRayOptics(roaDoc(t, ifcs, gaps, ospec, profiles, "cm"))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	if result.FNO != 4.5 {
		t.Errorf("FNO = %g, want 4.5", result.FNO)
	}
	if len(result.Surfaces) != 2 {
		t.Fatalf("surfaces = %d, want 2", len(result.Surfaces))
	}
	s := result.Surfaces[0]
	if s.Type != types.AspherePolynomial {
		t.Errorf("surface type = %q, want asphere_polynomial", s.Type)
	}
	if math.Abs(s.Curvature-0.02) > 1e-15 || s.Conic != 0.5 {
		t.Errorf("cm curvature/conic = %g/%g, want 0.02/0.5", s.Curvature, s.Conic)
	}
	if len(s.Coefficients) != 1 || math.Abs(s.Coefficients[0]-1e-6) > 1e-18 {
		t.Errorf("cm asphere coefficients = %v, want [1e-06]", s.Coefficients)
	}
	if s.Thickness != 5 || s.Diameter != 40 {
		t.Errorf("cm thickness/diameter = %g/%g, want 5/40 mm", s.Thickness, s.Diameter)
	}
	f := result.Fields[1]
	if f.ImageHeight != 15 || f.ImageHeightKind != "real" {
		t.Errorf("real image-height field = %+v, want 15 mm real", f)
	}
}

func TestParseRayOpticsMaterials(t *testing.T) {
	profiles := map[string]any{
		"p0": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p1": roaProfile("Spherical", map[string]any{"cv": 0.01}),
		"p2": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p3": roaProfile("Spherical", map[string]any{"cv": 0.0}),
	}
	ifcs := []map[string]any{
		roaSurface("p0", map[string]any{"interact_mode": "dummy"}),
		roaSurface("p1", nil),
		roaSurface("p2", nil),
		roaSurface("p3", map[string]any{"interact_mode": "dummy"}),
	}
	gaps := []map[string]any{
		roaGap(1e10, nil),
		roaGap(2.0, roaMedium("ConstantIndex", map[string]any{"n": 1.75, "label": "CUSTOM1"})),
		roaGap(3.0, roaMedium("InterpolatedMedium", map[string]any{
			"label": "TAB1",
			"wvls":  []float64{700, 400, 550},
			"rndx":  []float64{1.575, 1.6, 1.58},
			"kvals": []float64{0.01},
		})),
	}
	result, err := ParseRayOptics(roaDoc(t, ifcs, gaps, nil, profiles, "mm"))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Surfaces) != 3 {
		t.Fatalf("surfaces = %d, want 3", len(result.Surfaces))
	}
	if result.Surfaces[0].Material.Key != "CUSTOM1" || result.Surfaces[1].Material.Key != "TAB1" {
		t.Errorf("materials = %q/%q, want CUSTOM1/TAB1", result.Surfaces[0].Material.Key, result.Surfaces[1].Material.Key)
	}
	if !hasWarning(result.Warnings, "absorption (k) of \"TAB1\"") {
		t.Errorf("warnings = %v, want absorption drop for TAB1", result.Warnings)
	}
	if len(result.Warnings) != 1 {
		t.Errorf("warnings = %v, want exactly one absorption warning", result.Warnings)
	}

	c := findGlassEntry(result.GlassEntries, "CUSTOM1")
	if c == nil || c.Type != types.GlassTypeCatalog || c.DispersionFormula != types.Constant || c.ND != 1.75 {
		t.Fatalf("CUSTOM1 entry = %+v", c)
	}
	n, err := glass.CalcRefractiveIndex(c, 0.0005)
	if err != nil || n != 1.75 {
		t.Errorf("CUSTOM1 index = %g (err %v), want 1.75", n, err)
	}
	tab := findGlassEntry(result.GlassEntries, "TAB1")
	if tab == nil || tab.Type != types.GlassTypeTabulated || len(tab.RefractiveIndices) != 3 {
		t.Fatalf("TAB1 entry = %+v", tab)
	}
	wantWl := []float64{0.0004, 0.00055, 0.0007}
	wantN := []float64{1.6, 1.58, 1.575}
	for i := range wantWl {
		if math.Abs(tab.RefractiveIndices[i].Wavelength-wantWl[i]) > 1e-12 ||
			tab.RefractiveIndices[i].Value != wantN[i] {
			t.Errorf("TAB1 sample %d = %+v, want wl %g n %g", i, tab.RefractiveIndices[i], wantWl[i], wantN[i])
		}
	}
	nt, err := glass.CalcRefractiveIndex(tab, 0.00055)
	if err != nil || math.Abs(nt-1.58) > 1e-12 {
		t.Errorf("TAB1 index at 550nm = %g (err %v), want 1.58", nt, err)
	}
}

func TestParseRayOpticsCatalogGlassFormulas(t *testing.T) {
	profiles := map[string]any{
		"p0": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p1": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p2": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p3": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p4": roaProfile("Spherical", map[string]any{"cv": 0.0}),
	}
	ifcs := []map[string]any{
		roaSurface("p0", map[string]any{"interact_mode": "dummy"}),
		roaSurface("p1", nil),
		roaSurface("p2", nil),
		roaSurface("p3", nil),
		roaSurface("p4", map[string]any{"interact_mode": "dummy"}),
	}
	gaps := []map[string]any{
		roaGap(1e10, nil),
		roaGap(1.0, roaMedium("HikariGlass", map[string]any{
			"gname": "J-BAK4",
			"coefs": []float64{2.42114503, -0.00899959341, -9.30006854e-05, 0.014307112, 0.000189993274, 6.09602388e-06, 2.25737069e-07, 0, 0},
		})),
		roaGap(1.0, roaMedium("SumitaGlass", map[string]any{
			"gname": "K-BK7",
			"coefs": []float64{2.2705778, -0.010059376, 0.010414999, 0.00028872517, -2.2214495e-05, 1.4258559e-06},
		})),
		roaGap(1e10, roaMedium("CDGMGlass", map[string]any{
			"gname":          "H-K9L",
			"interp_formula": "sellmeier",
			"coefs": map[string]any{
				"__ndarray__": []float64{0.614555251, 0.0145987884, 0.656775017, 0.00287769588, 1.02699346, 107.653051},
				"dtype":       "float64",
				"shape":       []int{6},
			},
		})),
	}
	result, err := ParseRayOptics(roaDoc(t, ifcs, gaps, nil, profiles, "mm"))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	checks := []struct {
		label string
		form  types.DispersionFormula
		n550  float64
	}{
		{"J-BAK4", types.Extended3, 1.5709977256816936},
		{"K-BK7", types.Schott, 1.518053883837611},
		{"H-K9L", types.Sellmeier1, 1.518521291033449},
	}
	for _, tc := range checks {
		g := findGlassEntry(result.GlassEntries, tc.label)
		if g == nil {
			t.Errorf("glass %q missing", tc.label)
			continue
		}
		if g.DispersionFormula != tc.form {
			t.Errorf("glass %q formula = %q, want %q", tc.label, g.DispersionFormula, tc.form)
		}
		n, err := glass.CalcRefractiveIndex(g, 0.000550)
		if err != nil {
			t.Errorf("glass %q index: %v", tc.label, err)
			continue
		}
		if math.Abs(n-tc.n550) > 1e-12 {
			t.Errorf("glass %q n(550nm) = %.15g, want %.15g", tc.label, n, tc.n550)
		}
	}
}

func TestParseRayOpticsUnsupportedWarnings(t *testing.T) {
	profiles := map[string]any{
		"p0": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p1": roaProfile("Spherical", map[string]any{"cv": 0.01}),
		"p2": roaProfile("RadialPolynomial", map[string]any{"cv": 0.02, "ec": 0.5, "coefs": []float64{0, 0.001}}),
		"p3": roaProfile("Spherical", map[string]any{"cv": 0.0}),
	}
	ifcs := []map[string]any{
		roaSurface("p0", map[string]any{"interact_mode": "dummy"}),
		roaSurface("p1", map[string]any{"max_aperture": 4.0}),
		roaSurface("p2", map[string]any{
			"max_aperture":    3.0,
			"clear_apertures": []any{roaTyped("Rectangular", map[string]any{"width": 4.0, "height": 3.0})},
			"edge_apertures":  []any{roaTyped("Edge", map[string]any{})},
		}),
		roaSurface("p3", map[string]any{"interact_mode": "dummy"}),
	}
	gaps := []map[string]any{
		roaGap(1e10, nil),
		roaGap(-5.0, nil),
		roaGap(10.0, roaMedium("MysteryMedium", map[string]any{"n": 1.5})),
	}
	ospec := map[string]any{
		"pupil": roaTyped("PupilSpec", map[string]any{
			"_key":  []string{"aperture", "image", "epd"},
			"value": 5.0,
		}),
		"field_of_view": roaTyped("FieldSpec", map[string]any{
			"_key":          []string{"field", "image", "angle"},
			"_value":        2.0,
			"is_wide_angle": true,
			"fields": []any{
				roaTyped("Field", map[string]any{"_x": 0.0, "_y": 2.0, "wt": 1.0}),
			},
		}),
	}
	result, err := ParseRayOptics(roaDoc(t, ifcs, gaps, ospec, profiles, "mm"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"negative thickness -5 made positive",
		"clear aperture (Rectangular) is not supported",
		"edge apertures are not supported",
		"material type \"MysteryMedium\" is not supported",
		"wide-angle field aiming is not represented",
		"field type (image, angle) is not supported",
		"pupil type (image, epd) is not supported",
	}
	for _, w := range want {
		if !hasWarning(result.Warnings, w) {
			t.Errorf("warnings = %v\nmissing %q", result.Warnings, w)
		}
	}
	if len(result.Warnings) != len(want) {
		t.Errorf("warnings = %v, want %d warnings", result.Warnings, len(want))
	}
	if len(result.Surfaces) != 3 {
		t.Fatalf("surfaces = %d, want 3", len(result.Surfaces))
	}
	if s := result.Surfaces[0]; s.Thickness != 5 || s.Diameter != 8 {
		t.Errorf("surface 1 = %+v, want thickness 5 diameter 8", s)
	}
	if s := result.Surfaces[1]; s.Type != types.RadialPolynomial || s.Curvature != 0.02 || s.Conic != -0.5 ||
		s.Diameter != 6 || len(s.Coefficients) != 2 || s.Coefficients[1] != 0.001 {
		t.Errorf("surface 2 = %+v, want radial_polynomial cv .02 conic -.5 coefs [0 .001] diameter 6", s)
	}
	if result.Fields[0].AngleDeg != 2 {
		t.Errorf("fallback field angle = %g, want 2", result.Fields[0].AngleDeg)
	}
	if result.EntrancePupilDiameter != 0 || result.FNO != 0 || result.NumericalAperture != 0 {
		t.Errorf("unsupported pupil should be ignored, got %+v", result)
	}
}

// traceRayOpticsFixture precomputes the imported surfaces and traces a +Z ray
// from origin through path, returning the per-surface intersections.
func traceRayOpticsFixture(t *testing.T, result *ParseResult, path []int, origin types.Vec3) []types.SurfaceResult {
	t.Helper()
	surface.Precompute(result.Surfaces)
	gc := glass.NewCatalog()
	for _, g := range result.GlassEntries {
		gc.Add(g)
	}
	eng := ray.NewEngine(gc, nil)
	r := types.Ray{
		ID:         "probe",
		Wavelength: 0.0005875618,
		Path:       path,
		Initial: types.RayState{
			Origin:    origin,
			Direction: types.Vec3{X: 0, Y: 0, Z: 1},
		},
	}
	res := eng.TraceRay(r, result.Surfaces, false)
	if res.Error != "" {
		t.Fatalf("trace failed: %s", res.Error)
	}
	if len(res.Surfaces) != len(path) {
		t.Fatalf("trace returned %d surface records, want %d", len(res.Surfaces), len(path))
	}
	return res.Surfaces
}

func assertTracePoint(t *testing.T, got types.SurfaceResult, want types.Vec3, tol float64) {
	t.Helper()
	for _, axis := range []struct {
		name string
		g, w float64
	}{
		{"x", got.Position.X, want.X},
		{"y", got.Position.Y, want.Y},
		{"z", got.Position.Z, want.Z},
	} {
		if math.Abs(axis.g-axis.w) > tol {
			t.Errorf("surface %d %s = %.10f, want %.10f (tol %g)", got.SurfaceID, axis.name, axis.g, axis.w, tol)
		}
	}
}

// TestParseRayOpticsFolded reads a centered two-mirror system saved by
// RayOptics 0.9.12. It checks the fold conversion: mirror surfaces become
// reflect: true with the canonical fold step, positive thicknesses, folded
// beam-frame curvature signs, and the ray trace matches RayOptics.
func TestParseRayOpticsFolded(t *testing.T) {
	data, err := os.ReadFile("testdata/rayoptics-folded.roa")
	if err != nil {
		t.Fatal(err)
	}
	result, err := ParseRayOptics(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	if len(result.Surfaces) != 3 {
		t.Fatalf("surfaces = %d, want 3", len(result.Surfaces))
	}
	foldStep := types.DecenterStep{Tilt: types.Vec3{Y: 180}, Scope: types.ScopeBoth}
	for _, i := range []int{0, 1} {
		s := result.Surfaces[i]
		if !s.Reflect || len(s.Decenter) == 0 || s.Decenter[len(s.Decenter)-1] != foldStep {
			t.Errorf("surface %d = reflect %v decenter %+v, want reflect + canonical fold step", s.ID, s.Reflect, s.Decenter)
		}
	}
	if math.Abs(result.Surfaces[0].Thickness-22.00000027666667) > 1e-9 ||
		math.Abs(result.Surfaces[1].Thickness-30) > 1e-9 ||
		result.Surfaces[2].Thickness != 0 {
		t.Errorf("thicknesses = %g/%g/%g, want +22/+30/0", result.Surfaces[0].Thickness, result.Surfaces[1].Thickness, result.Surfaces[2].Thickness)
	}
	// The primary is in the odd-reflection beam frame (curvature flips sign);
	// the secondary is in the even frame (unchanged).
	if math.Abs(result.Surfaces[0].Curvature-0.013727272717823692) > 1e-15 {
		t.Errorf("primary curvature = %.15g, want +0.013727272717823692", result.Surfaces[0].Curvature)
	}
	if math.Abs(result.Surfaces[1].Curvature-(-0.017998163738521585)) > 1e-15 {
		t.Errorf("secondary curvature = %.15g, want -0.017998163738521585", result.Surfaces[1].Curvature)
	}
	if result.StopSurface != 1 || result.ImageSurface != 3 {
		t.Errorf("stop/image = %d/%d, want 1/3", result.StopSurface, result.ImageSurface)
	}

	// A parallel ray from the object side hits the primary at y=1, reflects to
	// the secondary at z=-22, and focuses at the image plane z=8. The expected
	// points are from RayOptics 0.9.12 tracing the same fixture.
	surface.Precompute(result.Surfaces)
	if got := result.Surfaces[0].LocalToGlobal; math.Abs(got[0][0]-(-1)) > 1e-12 || math.Abs(got[2][2]-(-1)) > 1e-12 {
		t.Errorf("primary folded pose = %v, want Ry(180)", got)
	}
	if got := result.Surfaces[1].LocalToGlobal; math.Abs(got[2][3]-(-22.00000027666667)) > 1e-9 || math.Abs(got[0][0]-1) > 1e-12 {
		t.Errorf("secondary folded pose = %v, want identity at z=-22", got)
	}
	got := traceRayOpticsFixture(t, result, []int{1, 2, 3}, types.Vec3{Y: 1, Z: -100})
	want := []types.Vec3{
		{Y: 1, Z: -0.00686396},
		{Y: 0.39597896, Z: -22.00141134},
		{Y: -0.00010765, Z: 8},
	}
	for i := range want {
		assertTracePoint(t, got[i], want[i], 2e-5)
	}
}

// TestParseRayOpticsDecenter reads a refractive system with a decenter and a
// dec-and-return surface. The imported decenter steps reproduce the RayOptics
// global poses, so the ray intersections match RayOptics.
func TestParseRayOpticsDecenter(t *testing.T) {
	data, err := os.ReadFile("testdata/rayoptics-decenter.roa")
	if err != nil {
		t.Fatal(err)
	}
	result, err := ParseRayOptics(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	if len(result.Surfaces) != 4 {
		t.Fatalf("surfaces = %d, want 4", len(result.Surfaces))
	}
	if len(result.Surfaces[0].Decenter) < 2 {
		t.Errorf("surface 1 decenter = %+v, want shift plus tilt steps", result.Surfaces[0].Decenter)
	}
	if d := result.Surfaces[0].Decenter[0].Shift; math.Abs(d.X-0.5) > 1e-12 || math.Abs(d.Y-(-0.3)) > 1e-12 {
		t.Errorf("surface 1 shift = %+v, want (0.5,-0.3)", d)
	}
	if len(result.Surfaces[1].Decenter) == 0 {
		t.Error("surface 2 (dec and return) has no decenter steps")
	}
	// Surface 1's persistent decenter continues on the following interfaces
	// (surface 2 returns to the surface-1 frame), so the imported steps must
	// keep that tilt rather than reset to the original axis.
	if len(result.Surfaces[2].Decenter) == 0 {
		t.Error("surface 3 lost the persistent decenter/tilt of surface 1")
	}
	// Reference intersections from RayOptics 0.9.12 tracing the same fixture.
	got := traceRayOpticsFixture(t, result, []int{1, 2, 3, 4}, types.Vec3{Y: 1, Z: -100})
	want := []types.Vec3{
		{X: 0, Y: 1, Z: 0.00910396},
		{X: 0.00408756, Y: 0.97188413, Z: 3.98256244},
		{X: 0.03269558, Y: 0.85112397, Z: 10.00133101},
		{X: 0.10233344, Y: 0.42475435, Z: 34.99476158},
	}
	for i := range want {
		assertTracePoint(t, got[i], want[i], 2e-5)
	}
}

// TestParseRayOpticsBend reads a tilted fold mirror represented with
// DecenterData('bend') and checks that the fold conversion reflects the ray
// and follows the rotated axis. Reference points are from RayOptics 0.9.12.
func TestParseRayOpticsBend(t *testing.T) {
	data, err := os.ReadFile("testdata/rayoptics-bend.roa")
	if err != nil {
		t.Fatal(err)
	}
	result, err := ParseRayOptics(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	if len(result.Surfaces) != 3 {
		t.Fatalf("surfaces = %d, want 3", len(result.Surfaces))
	}
	if !result.Surfaces[0].Reflect {
		t.Error("surface 1 should be a fold mirror")
	}
	if len(result.Surfaces[0].Decenter) < 2 || result.Surfaces[0].Decenter[len(result.Surfaces[0].Decenter)-1] != (types.DecenterStep{Tilt: types.Vec3{Y: 180}, Scope: types.ScopeBoth}) {
		t.Errorf("surface 1 decenter = %+v, want physical tilt then fold step", result.Surfaces[0].Decenter)
	}
	got := traceRayOpticsFixture(t, result, []int{1, 2, 3}, types.Vec3{Y: 1, Z: -10})
	want := []types.Vec3{
		{Y: 1, Z: 0},
		{X: 1, Y: 1, Z: 0},
		{X: 6, Y: 1, Z: 0},
	}
	for i := range want {
		assertTracePoint(t, got[i], want[i], 2e-5)
	}
}

func TestRayOpticsDecenterEulerAndReverse(t *testing.T) {
	// rot_mat omitted (null): RayOptics' euler2rot3d convention for euler
	// [0.01, 0.02, 0.03] degrees, from RayOptics 0.9.12.
	raw := []byte(`{"__instance_type__":["rayoptics.elem.surface","DecenterData"],"attributes":{` +
		`"_dtype":"decenter",` +
		`"dec":{"__ndarray__":[1.0,2.0,0.0],"dtype":"float64","shape":[3]},` +
		`"euler":{"__ndarray__":[0.01,0.02,0.03],"dtype":"float64","shape":[3]},` +
		`"rot_mat":null}}`)
	d, err := parseRayOpticsDecenter(raw, 2.0, 1, func(string, ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	if d.dec.X != 2 || d.dec.Y != 4 || d.dec.Z != 0 {
		t.Errorf("scaled dec = %+v, want (2,4,0)", d.dec)
	}
	wantRot := [3][3]float64{
		{0.9999998019986892, -0.000523598719774243, -0.00034906584331009674},
		{0.0005236596671728974, 0.999999847659396, 0.0001745329136801831},
		{0.00034897440492303396, -0.0001747156708257666, 0.9999999238456466},
	}
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			if math.Abs(d.rot[i][j]-wantRot[i][j]) > 1e-14 {
				t.Errorf("euler rot[%d][%d] = %.16g, want %.16g", i, j, d.rot[i][j], wantRot[i][j])
			}
		}
	}

	d.dtype = "reverse"
	beforeRot, beforeT := d.tformBeforeSurf()
	if beforeRot != types.NewIdentity() || beforeT != (types.Vec3{}) {
		t.Errorf("reverse before surface = %v/%+v, want identity/zero", beforeRot, beforeT)
	}
	afterRot, afterT := d.tformAfterSurf()
	if afterT != (types.Vec3{X: -2, Y: -4}) {
		t.Errorf("reverse after translation = %+v, want (-2,-4,0)", afterT)
	}
	if math.Abs(afterRot[0][1]-d.rot[1][0]) > 1e-15 || math.Abs(afterRot[1][0]-d.rot[0][1]) > 1e-15 {
		t.Errorf("reverse after rotation is not the transpose:\n%v", afterRot)
	}
}

func TestParseRayOpticsLegacyVignettingAndThinLens(t *testing.T) {
	profiles := map[string]any{
		"p0": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p2": roaProfile("Spherical", map[string]any{"cv": 0.0}),
	}
	thinLens := roaTyped("ThinLens", map[string]any{
		"interact_mode": "transmit",
		"max_aperture":  1.875,
		"_power":        0.2,
		"ref_index":     1.5,
		"bending":       0.0,
		"phase_element": roaTyped("HolographicElement", map[string]any{"ref_wl": 550.0}),
	})
	ifcs := []map[string]any{
		roaSurface("p0", map[string]any{"interact_mode": "dummy"}),
		thinLens,
		roaSurface("p2", map[string]any{"interact_mode": "dummy"}),
	}
	gaps := []map[string]any{
		roaGap(15.0, nil),
		roaGap(7.5, nil),
	}
	// Fields carry only the legacy ZEMAX-style vignetting attributes.
	ospec := map[string]any{
		"pupil": roaTyped("PupilSpec", map[string]any{
			"_key":  []string{"aperture", "object", "epd"},
			"value": 3.75,
		}),
		"field_of_view": roaTyped("FieldSpec", map[string]any{
			"_key":          []string{"field", "object", "angle"},
			"_value":        10.0,
			"is_relative":   false,
			"is_wide_angle": false,
			"fields": []any{
				roaTyped("Field", map[string]any{"_x": 0.0, "_y": 0.0, "wt": 1.0}),
				roaTyped("Field", map[string]any{
					"_x": 0.0, "_y": 10.0, "wt": 1.0,
					"vdx": 0.1, "vdy": -0.05, "vcx": 0.2, "vcy": 0.3, "van": 0.02,
				}),
			},
		}),
	}
	result, err := ParseRayOptics(roaDoc(t, ifcs, gaps, ospec, profiles, "mm"))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	if len(result.Surfaces) != 2 {
		t.Fatalf("surfaces = %d, want 2", len(result.Surfaces))
	}
	s := result.Surfaces[0]
	if s.Type != types.ThinLens || s.FocalLength != 5 || math.Abs(s.DesignWavelength-0.00055) > 1e-15 ||
		s.Thickness != 7.5 || s.Diameter != 3.75 {
		t.Errorf("thin lens = %+v, want focal_length 5 design_wavelength .00055 thickness 7.5 diameter 3.75", s)
	}
	if v := result.Fields[1].Vignetting; v == nil ||
		math.Abs(v.DecenterX-0.1) > 1e-12 || math.Abs(v.DecenterY-(-0.05)) > 1e-12 ||
		math.Abs(v.CompressionX-0.2) > 1e-12 || math.Abs(v.CompressionY-0.3) > 1e-12 ||
		math.Abs(v.Tangent-0.02) > 1e-12 {
		t.Errorf("legacy vignetting = %+v, want dx .1 dy -.05 cx .2 cy .3 tangent .02", v)
	}

	// Reference intersections from RayOptics 0.9.12 tracing the same model at
	// the d-line: an on-axis ray and an oblique ray through the ideal lens.
	cases := []struct {
		name string
		in   types.RayState
		want []types.Vec3
	}{
		{
			name: "axis",
			in:   types.RayState{Origin: types.Vec3{Y: 1, Z: -15}, Direction: types.Vec3{Z: 1}},
			want: []types.Vec3{{Y: 1, Z: 0}, {Y: -0.60698752, Z: 7.5}},
		},
		{
			name: "oblique",
			in:   types.RayState{Origin: types.Vec3{Y: 1, Z: -15}, Direction: types.Vec3{Y: 0.02, Z: 1}},
			want: []types.Vec3{{Y: 1.3, Z: 0}, {Y: -0.62677126, Z: 7.5}},
		},
	}
	surface.Precompute(result.Surfaces)
	for _, tc := range cases {
		work := append([]types.Surface(nil), result.Surfaces...)
		eng := ray.NewEngine(nil, nil)
		r := types.Ray{ID: tc.name, Wavelength: 0.0005875618, Path: []int{1, 2}, Initial: tc.in}
		res := eng.TraceRay(r, work, false)
		if res.Error != "" {
			t.Fatalf("%s: trace failed: %s", tc.name, res.Error)
		}
		for i := range tc.want {
			assertTracePoint(t, res.Surfaces[i], tc.want[i], 2e-5)
		}
	}

	// Paraxial thin-lens power and reverse trace (front cardinal point).
	fo := paraxial.Compute(types.System{Surfaces: result.Surfaces}, types.DefaultWavelength, glass.NewCatalog(), 0, nil)
	if math.Abs(fo.FocalLength-5) > 1e-12 || math.Abs(fo.SecondPrincipalFocus-5) > 1e-12 ||
		math.Abs(fo.FirstPrincipalFocus-(-5)) > 1e-12 {
		t.Errorf("first order = EFL %g BFD %g front focus %g, want EFL 5 BFD 5 front focus -5",
			fo.FocalLength, fo.SecondPrincipalFocus, fo.FirstPrincipalFocus)
	}
}

func TestParseRayOpticsRadialPolynomialTrace(t *testing.T) {
	profiles := map[string]any{
		"p0": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p2": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p1": roaProfile("RadialPolynomial", map[string]any{
			"cv": 0.02, "ec": 0.5,
			"coefs": []float64{0, 0, -0.0008, 0.00002, -1e-7, 0, 0, 0, 0, 0},
		}),
	}
	ifcs := []map[string]any{
		roaSurface("p0", map[string]any{"interact_mode": "dummy"}),
		roaSurface("p1", map[string]any{"max_aperture": 5.0}),
		roaSurface("p2", map[string]any{"interact_mode": "dummy"}),
	}
	gaps := []map[string]any{
		roaGap(50.0, nil),
		roaGap(20.0, roaMedium("SchottGlass", map[string]any{
			"gname": "N-BK7",
			"coefs": []float64{1.03961212, 0.231792344, 1.01046945, 0.00600069867, 0.0200179144, 103.560653},
		})),
	}
	result, err := ParseRayOptics(roaDoc(t, ifcs, gaps, nil, profiles, "mm"))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	if len(result.Surfaces) != 2 {
		t.Fatalf("surfaces = %d, want 2", len(result.Surfaces))
	}
	s := result.Surfaces[0]
	if s.Type != types.RadialPolynomial || s.Curvature != 0.02 || s.Conic != -0.5 ||
		len(s.Coefficients) != 10 || s.Coefficients[2] != -0.0008 || s.Coefficients[4] != -1e-7 || s.Diameter != 10 {
		t.Errorf("radial surface = %+v, want radial_polynomial cv .02 conic -.5 coefs[2] -.0008 coefs[4] -1e-7 dia 10", s)
	}

	// Reference intersections from RayOptics 0.9.12 tracing the same model at
	// the d-line; the radial sag uses odd and even terms beyond the base conic.
	cases := []struct {
		name string
		in   types.RayState
		want []types.Vec3
	}{
		{
			name: "axis",
			in:   types.RayState{Origin: types.Vec3{Y: 1, Z: -50}, Direction: types.Vec3{Z: 1}},
			want: []types.Vec3{{Y: 1, Z: 0.00922040}, {Y: 0.87957191, Z: 20}},
		},
		{
			name: "oblique",
			in:   types.RayState{Origin: types.Vec3{Y: 1, Z: -50}, Direction: types.Vec3{Y: 0.02, Z: 1}},
			want: []types.Vec3{{Y: 2.00067892, Z: 0.03394588}, {Y: 2.05254700, Z: 20}},
		},
		{
			name: "negative",
			in:   types.RayState{Origin: types.Vec3{Y: 0.5, Z: -50}, Direction: types.Vec3{Y: -0.03, Z: 1}},
			want: []types.Vec3{{Y: -1.00027676, Z: 0.00922529}, {Y: -1.27497919, Z: 20}},
		},
	}
	surface.Precompute(result.Surfaces)
	for _, tc := range cases {
		work := append([]types.Surface(nil), result.Surfaces...)
		eng := ray.NewEngine(glass.NewCatalog(), nil)
		for _, g := range result.GlassEntries {
			eng.Glass.Add(g)
		}
		r := types.Ray{ID: tc.name, Wavelength: 0.0005875618, Path: []int{1, 2}, Initial: tc.in}
		res := eng.TraceRay(r, work, false)
		if res.Error != "" {
			t.Fatalf("%s: trace failed: %s", tc.name, res.Error)
		}
		for i := range tc.want {
			assertTracePoint(t, res.Surfaces[i], tc.want[i], 2e-5)
		}
	}
}

func TestParseRayOpticsLegacyRadialPolynomialCoefs(t *testing.T) {
	profiles := map[string]any{
		"p0": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p1": roaProfile("RadialPolynomial", map[string]any{
			"cv": 0.02, "ec": 0.5, "coefs": []float64{},
			"coef1": 0.0, "coef2": 0.0, "coef3": -0.0008, "coef4": 0.00002,
			"coef5": 0.0, "coef6": 0.0, "coef7": 0.0, "coef8": 0.0, "coef9": 0.0, "coef10": 0.0,
		}),
		"p2": roaProfile("Spherical", map[string]any{"cv": 0.0}),
	}
	ifcs := []map[string]any{
		roaSurface("p0", map[string]any{"interact_mode": "dummy"}),
		roaSurface("p1", nil),
		roaSurface("p2", map[string]any{"interact_mode": "dummy"}),
	}
	gaps := []map[string]any{roaGap(1e10, nil), roaGap(1.0, nil)}
	result, err := ParseRayOptics(roaDoc(t, ifcs, gaps, nil, profiles, "mm"))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	s := result.Surfaces[0]
	if s.Type != types.RadialPolynomial || len(s.Coefficients) != 10 ||
		s.Coefficients[2] != -0.0008 || s.Coefficients[3] != 0.00002 {
		t.Errorf("legacy radial coefficients = %v, want coef3/4 mapped to indices 2/3", s.Coefficients)
	}
}

func TestParseRayOpticsDiffractiveElement(t *testing.T) {
	profiles := map[string]any{
		"p0": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p1": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p2": roaProfile("Spherical", map[string]any{"cv": 0.0}),
	}
	diff := roaTyped("Surface", map[string]any{
		"interact_mode": "transmit",
		"max_aperture":  5.0,
		"profile_id":    "p1",
		"phase_element": roaTyped("DiffractiveElement", map[string]any{
			"label":            "",
			"coefficients":     []float64{0.01, 0.0},
			"ref_wl":           550.0,
			"order":            1,
			"phase_fct_module": "rayoptics.oprops.doe",
			"phase_fct_name":   "radial_phase_fct",
		}),
	})
	ifcs := []map[string]any{
		roaSurface("p0", map[string]any{"interact_mode": "dummy"}),
		diff,
		roaSurface("p2", map[string]any{"interact_mode": "dummy"}),
	}
	gaps := []map[string]any{roaGap(10.0, nil), roaGap(10.0, nil)}
	result, err := ParseRayOptics(roaDoc(t, ifcs, gaps, nil, profiles, "mm"))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	s := result.Surfaces[0]
	if s.Type != types.PhaseFresnel || math.Abs(s.DesignWavelength-0.00055) > 1e-15 ||
		s.DiffractionOrder != 1 || s.NormRadius != 1 || len(s.PhaseCoefficients) != 2 {
		t.Errorf("diffractive surface = %+v, want phase_fresnel design .00055 order 1 normR 1 two coefficients", s)
	}
	if want := -2 * math.Pi * 0.01 / 0.00055; math.Abs(s.PhaseCoefficients[0]-want) > 1e-12 {
		t.Errorf("diffractive phase coefficient = %g, want %g", s.PhaseCoefficients[0], want)
	}
	// Reference intersections from RayOptics 0.9.12 tracing the same model at
	// the d-line (the refraction profile is a plane).
	got := traceRayOpticsFixture(t, result, []int{1, 2}, types.Vec3{Y: 1, Z: -10})
	want := []types.Vec3{{Y: 1, Z: 0}, {Y: 1.21370762, Z: 10}}
	for i := range want {
		assertTracePoint(t, got[i], want[i], 2e-5)
	}
	if math.Abs(got[0].Direction.Y-0.0213658836) > 2e-5 || math.Abs(got[0].Direction.Z-0.9997717235) > 2e-5 {
		t.Errorf("diffractive output direction = %+v, want (0, .0213658836, .9997717235)", got[0].Direction)
	}
}

func TestParseRayOpticsDiffractiveElementUnitScale(t *testing.T) {
	profiles := map[string]any{
		"p0": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p1": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p2": roaProfile("Spherical", map[string]any{"cv": 0.0}),
	}
	diff := roaTyped("Surface", map[string]any{
		"interact_mode": "transmit",
		"max_aperture":  5.0 / 25.4,
		"profile_id":    "p1",
		"phase_element": roaTyped("DiffractiveElement", map[string]any{
			"label":            "",
			"coefficients":     []float64{0.01 * 25.4},
			"ref_wl":           550.0,
			"order":            1,
			"phase_fct_module": "rayoptics.oprops.doe",
			"phase_fct_name":   "radial_phase_fct",
		}),
	})
	ifcs := []map[string]any{
		roaSurface("p0", map[string]any{"interact_mode": "dummy"}),
		diff,
		roaSurface("p2", map[string]any{"interact_mode": "dummy"}),
	}
	gaps := []map[string]any{roaGap(10.0/25.4, nil), roaGap(10.0/25.4, nil)}
	result, err := ParseRayOptics(roaDoc(t, ifcs, gaps, nil, profiles, "in"))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	s := result.Surfaces[0]
	if s.Type != types.PhaseFresnel || s.NormRadius != 1 ||
		math.Abs(s.Thickness-10) > 1e-12 {
		t.Fatalf("diffractive surface = %+v", s)
	}
	if want := -2 * math.Pi * 0.01 / 0.00055; math.Abs(s.PhaseCoefficients[0]-want) > 1e-12 {
		t.Errorf("unit-scaled phase coefficient = %g, want %g", s.PhaseCoefficients[0], want)
	}
	got := traceRayOpticsFixture(t, result, []int{1, 2}, types.Vec3{Y: 1, Z: -10})
	want := []types.Vec3{{Y: 1, Z: 0}, {Y: 1.21370762, Z: 10}}
	for i := range want {
		assertTracePoint(t, got[i], want[i], 2e-5)
	}
}

func TestParseRayOpticsHolographicElement(t *testing.T) {
	profiles := map[string]any{
		"p0": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p1": roaProfile("Spherical", map[string]any{"cv": 0.0}),
		"p2": roaProfile("Spherical", map[string]any{"cv": 0.0}),
	}
	hoe := roaTyped("Surface", map[string]any{
		"interact_mode": "transmit",
		"max_aperture":  5.0,
		"profile_id":    "p1",
		"phase_element": roaTyped("HolographicElement", map[string]any{
			"label":       "",
			"ref_pt":      map[string]any{"__ndarray__": []float64{0, 0, -1e10}, "shape": []int{3}},
			"ref_virtual": false,
			"obj_pt":      map[string]any{"__ndarray__": []float64{0, 0, 5}, "shape": []int{3}},
			"obj_virtual": true,
			"ref_wl":      550.0,
		}),
	})
	ifcs := []map[string]any{
		roaSurface("p0", map[string]any{"interact_mode": "dummy"}),
		hoe,
		roaSurface("p2", map[string]any{"interact_mode": "dummy"}),
	}
	gaps := []map[string]any{roaGap(10.0, nil), roaGap(10.0, nil)}
	result, err := ParseRayOptics(roaDoc(t, ifcs, gaps, nil, profiles, "mm"))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", result.Warnings)
	}
	s := result.Surfaces[0]
	if s.Type != types.Sphere || s.Holographic == nil {
		t.Fatalf("holographic surface = %+v, want sphere + HolographicElement", s)
	}
	h := s.Holographic
	if math.Abs(h.RefPt.Z-(-1e10)) > 1 || h.RefVirtual || math.Abs(h.ObjPt.Z-5) > 1e-12 || !h.ObjVirtual ||
		math.Abs(s.DesignWavelength-0.00055) > 1e-15 {
		t.Errorf("holographic element = %+v design %g, want ref -1e10 obj 5 virtual true ref_wl 550nm", h, s.DesignWavelength)
	}
	// Reference intersections from RayOptics 0.9.12 tracing the same model at
	// the d-line.
	got := traceRayOpticsFixture(t, result, []int{1, 2}, types.Vec3{Y: 1, Z: -10})
	want := []types.Vec3{{Y: 1, Z: 0}, {Y: -1.14265003, Z: 10}}
	for i := range want {
		assertTracePoint(t, got[i], want[i], 2e-5)
	}
	if math.Abs(got[0].Direction.Y-(-0.2095097262)) > 2e-5 || math.Abs(got[0].Direction.Z-0.9778065630) > 2e-5 {
		t.Errorf("holographic output direction = %+v, want (0, -.2095097262, .9778065630)", got[0].Direction)
	}
}

func TestParseRayOpticsInvalidDocuments(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"invalid JSON", "{", "invalid RayOptics JSON"},
		{"missing model", "{}", "missing optical_model"},
		{"missing seq_model", `{"optical_model":{"attributes":{}}}`, "missing seq_model"},
		{"no surfaces", `{"optical_model":{"attributes":{"seq_model":{"attributes":{"ifcs":[]}}}}}`, "no surfaces"},
	}
	for _, tc := range cases {
		_, err := ParseRayOptics(tc.input)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want substring %q", tc.name, err, tc.want)
		}
	}
}
