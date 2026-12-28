package constraint

import (
	"math"
	"testing"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

func chiefTestSystem() ([]types.Surface, *glass.Catalog) {
	gc := glass.NewCatalog()
	gc.Add(types.Glass{Type: types.GlassTypeModel, Label: "N-BK7", ND: 1.5168, VD: 64.17})
	surfs := []types.Surface{
		{ID: 1, Type: types.Sphere, Curvature: 0.02, Thickness: 5.0, Material: types.Material{Key: "N-BK7"}, Diameter: 30.0},
		{ID: 2, Type: types.Sphere, Curvature: -0.02, Thickness: 100.0, Material: types.Material{}, Diameter: 30.0},
		{ID: 3, Type: types.Sphere, Curvature: 0, Thickness: 0, Material: types.Material{}, Diameter: 1000.0},
	}
	surface.Precompute(surfs)
	return surfs, gc
}

func TestEvaluateChiefConstraintMeasures(t *testing.T) {
	surfs, gc := chiefTestSystem()
	base := types.ConstraintOperand{Active: true, Measure: types.MeasureChiefImageHeight}
	opts := ChiefRayOptions{FieldDirX: 0, FieldDirY: 1}
	h := EvaluateChiefWithOptions(base, surfs, 10, gc, 1, opts)
	if h <= 0 {
		t.Errorf("chief_image_height = %v, want > 0", h)
	}

	margin := EvaluateChiefWithOptions(types.ConstraintOperand{Active: true, Measure: types.MeasureChiefRayMargin}, surfs, 10, gc, 1, opts)
	if margin <= 0 {
		t.Errorf("chief_ray_margin = %v, want positive on a clear ray", margin)
	}
	progress := EvaluateChiefWithOptions(types.ConstraintOperand{Active: true, Measure: types.MeasureChiefRayProgress}, surfs, 10, gc, 1, opts)
	if math.Abs(progress-1) > 1e-9 {
		t.Errorf("chief_ray_progress = %v, want 1", progress)
	}

	// Clip the second surface: the measures must still be defined and report
	// the failure continuously.
	clipped := append([]types.Surface(nil), surfs...)
	clipped[1].Diameter = 0.5
	surface.Precompute(clipped)
	hClip := EvaluateChiefWithOptions(base, clipped, 10, gc, 1, opts)
	if math.IsNaN(hClip) || hClip <= 0 {
		t.Errorf("clipped chief_image_height = %v, want a finite virtual height", hClip)
	}
	marginClip := EvaluateChiefWithOptions(types.ConstraintOperand{Active: true, Measure: types.MeasureChiefRayMargin}, clipped, 10, gc, 1, opts)
	if marginClip >= 0 {
		t.Errorf("clipped chief_ray_margin = %v, want negative", marginClip)
	}
	progressClip := EvaluateChiefWithOptions(types.ConstraintOperand{Active: true, Measure: types.MeasureChiefRayProgress}, clipped, 10, gc, 1, opts)
	if progressClip >= 1 {
		t.Errorf("clipped chief_ray_progress = %v, want < 1", progressClip)
	}
}
