package optimize

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/types"
)

// TestVergencePupilVariable: a pupil-position variable may be declared as the
// conjugate's reciprocal (vergence, 1/mm) instead of millimetres. The box is
// then in 1/mm, so the infinite conjugate sits at 0 instead of at a pole, and
// every write converts back to the document's finite axial position.
func TestVergencePupilVariable(t *testing.T) {
	o := NewOptimizer(Config{
		Surfaces: zeroPupilSurfaces(),
		Variables: []Variable{
			{Name: "pverge", SurfaceID: 0, Param: types.PupilVergenceParam, Min: 0.01, Max: 0.1},
		},
		Pupil: &types.ResolvedPupil{
			Mode: types.PupilModeEntrancePupilPosition, AxialPosition: 50, Diameter: 12.5,
		},
		MeritTerms: []MeritTerm{{
			FieldAngle: 0.0, FieldWeight: 1.0, Wavelength: 0.00058756, WavWeight: 1.0, Weight: 1.0,
		}},
		NumRays: 16,
	})
	x := o.getInitialState()
	if math.Abs(x[0]-0.02) > 1e-12 {
		t.Fatalf("initial vergence = %v, want 1/50 = 0.02", x[0])
	}

	// Applying 0.04 must put the pupil at 25 mm, not at 0.04 mm.
	models := o.FinalPupilModels([]float64{0.04})
	m, ok := models["config1"]
	if !ok {
		t.Fatalf("no pupil model written back, got %v", models)
	}
	if math.Abs(m.AxialPosition-25) > 1e-12 {
		t.Errorf("axial_position = %v, want 1/0.04 = 25 mm", m.AxialPosition)
	}

	// A vergence of zero is the infinite conjugate: the document's finite
	// position is the model's cap, not an infinity that poisons the trace.
	if z := types.PupilZFromVariable(types.PupilVergenceParam, 0); z != 1e6 {
		t.Errorf("PupilZFromVariable(0) = %v, want the 1 km cap", z)
	}
	if z := types.PupilZFromVariable(types.PupilVergenceParam, -0.05); math.Abs(z+20) > 1e-12 {
		t.Errorf("PupilZFromVariable(-0.05) = %v, want -20 mm (in front of the first surface)", z)
	}
	if v := types.PupilVariableFromZ(types.PupilVergenceParam, 20); math.Abs(v-0.05) > 1e-12 {
		t.Errorf("PupilVariableFromZ(20) = %v, want 0.05", v)
	}
}
