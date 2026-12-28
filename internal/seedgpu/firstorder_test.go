package seedgpu

import (
	"math"
	"math/rand"
	"testing"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// firstOrderSinglet is a biconvex singlet in air: f ≈ 100 mm, a real back focus
// just under 100, and two curvature variables (one positive, one negative).
func firstOrderSinglet() FirstOrderSystem {
	return FirstOrderSystem{
		Surfaces: []ParaxialSurface{
			{Radius: 100, Thickness: 5, Index: 1.5},
			{Radius: -100, Thickness: 95, Index: 1},
			{Radius: 0, Thickness: 0, Index: 1},
		},
		Curvature:       []int{0, 1},
		Bounds:          [][2]float64{{0.001, 0.1}, {-0.1, -0.001}},
		Focus:           1,
		FocusLo:         5,
		FocusHi:         200,
		Target:          100,
		BackFocusTarget: 95,
	}
}

// firstOrderCPU traces a solved layout with internal/paraxial, independent of
// the kernel, so the tests check the delivered lens rather than the kernel's
// own numbers.
func firstOrderCPU(surfaces []ParaxialSurface, focus int, focusV float64) (efl, bfd float64) {
	ts := make([]types.Surface, len(surfaces))
	for i := range surfaces {
		tt := surfaces[i].Thickness
		if i == focus {
			tt = focusV
		}
		m := types.Material{ND: 1}
		if surfaces[i].Index > 1 {
			m = types.Material{ND: surfaces[i].Index}
		}
		ts[i] = types.Surface{Type: types.Sphere, Thickness: tt, Material: m}
		if surfaces[i].Radius != 0 {
			ts[i].Curvature = 1 / surfaces[i].Radius
		}
	}
	surface.Precompute(ts)
	pr := paraxial.Compute(types.System{Surfaces: ts}, 587.5618, glass.NewCatalog(), 0, nil)
	return pr.FocalLength, pr.SecondPrincipalFocus
}

// firstOrderSolved rebuilds a solved system with the kernel's curvatures and
// focus applied, and returns the CPU's independent measurement of it.
func firstOrderSolved(sys FirstOrderSystem, g FirstOrderOutput) (efl, bfd float64, surfaces []ParaxialSurface) {
	surfaces = append([]ParaxialSurface{}, sys.Surfaces...)
	for j, at := range sys.Curvature {
		if g.Curvatures[j] == 0 {
			surfaces[at].Radius = 0
		} else {
			surfaces[at].Radius = 1 / g.Curvatures[j]
		}
	}
	return measureFirstOrder(surfaces, sys.Focus, g.Focus)
}

func measureFirstOrder(surfaces []ParaxialSurface, focus int, focusV float64) (efl, bfd float64, _ []ParaxialSurface) {
	e, b := firstOrderCPU(surfaces, focus, focusV)
	return e, b, surfaces
}

// TestFirstOrderRepairsPerturbedStarts repairs a batch of perturbed singlets
// and checks every solved layout against the CPU: the EFL is on target and the
// image plane sits on the back focus.
func TestFirstOrderRepairsPerturbedStarts(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	base := firstOrderSinglet()
	rng := rand.New(rand.NewSource(7))
	const n = 64
	systems := make([]FirstOrderSystem, n)
	for i := range systems {
		s := base
		s.Surfaces = append([]ParaxialSurface{}, base.Surfaces...)
		scale := 0.7 + 0.6*rng.Float64()
		for _, at := range s.Curvature {
			s.Surfaces[at].Radius /= scale
		}
		systems[i] = s
	}
	got, err := dev.FirstOrder(systems)
	if err != nil {
		t.Fatalf("FirstOrder: %v", err)
	}
	if len(got) != n {
		t.Fatalf("got %d results, want %d", len(got), n)
	}
	solved := 0
	for i := range got {
		g := got[i]
		if g.Status != 0 {
			continue
		}
		solved++
		if math.Abs(math.Abs(g.EFL)-100) > 0.05 {
			t.Fatalf("sample %d: kernel EFL %.5f, want ±100", i, g.EFL)
		}
		for j := range g.Curvatures {
			lo, hi := base.Bounds[j][0], base.Bounds[j][1]
			if g.Curvatures[j] < lo-1e-5 || g.Curvatures[j] > hi+1e-5 {
				t.Fatalf("sample %d: curvature %d = %v is outside its bounds", i, j, g.Curvatures[j])
			}
		}
		efl, bfd, _ := firstOrderSolved(systems[i], g)
		if math.Abs(math.Abs(efl)-100) > 0.2 {
			t.Fatalf("sample %d: CPU EFL %.4f after the repair, want ±100", i, efl)
		}
		if math.Abs(bfd-g.Focus) > 0.1 {
			t.Fatalf("sample %d: focus %.4f, CPU back focus %.4f", i, g.Focus, bfd)
		}
	}
	if solved < n/2 {
		t.Fatalf("only %d/%d samples were repaired", solved, n)
	}
	t.Logf("repaired %d/%d perturbed starts", solved, n)
}

// TestFirstOrderLeastSquaresNeedsAShape starts from a very weak singlet (a
// 5 m focal length) and asks for 100 mm: the global scale search only reaches
// 5000/20 = 250 mm, so the reduced least squares has to change the shape. That
// is the branch a thick, widely spaced layout takes when the drawn curvatures
// are far too weak.
func TestFirstOrderLeastSquaresNeedsAShape(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	sys := firstOrderSinglet()
	sys.Surfaces[0].Radius = 5000
	sys.Surfaces[1].Radius = -5000
	sys.Bounds = [][2]float64{{1e-4, 0.1}, {-0.1, -1e-4}}
	got, err := dev.FirstOrder([]FirstOrderSystem{sys})
	if err != nil {
		t.Fatalf("FirstOrder: %v", err)
	}
	g := got[0]
	if g.Status != 0 {
		t.Fatalf("weak start was not repaired: %+v", g)
	}
	if g.Dbg[3] != 2 {
		t.Fatalf("path = %v bestS=%v bestR=%v target=%v, want the least squares (2): %+v", g.Dbg[3], g.Dbg[0], g.Dbg[1], g.Dbg[2], g)
	}
	efl, _, _ := firstOrderSolved(sys, g)
	if math.Abs(math.Abs(efl)-100) > 0.2 {
		t.Fatalf("CPU EFL %.4f after the repair, want ±100", efl)
	}
}

// TestFirstOrderRejectsUnreachable checks that a target no curvature can reach
// is reported as an EFL failure instead of a bogus layout.
func TestFirstOrderRejectsUnreachable(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	sys := firstOrderSinglet()
	sys.Target = 1e5
	got, err := dev.FirstOrder([]FirstOrderSystem{sys})
	if err != nil {
		t.Fatalf("FirstOrder: %v", err)
	}
	if got[0].Status != 1 {
		t.Fatalf("status = %d, want 1 (EFL unreachable): %+v", got[0].Status, got[0])
	}
}

// TestFirstOrderFocusFloor checks the focus branch: a layout whose back focus
// only fits inside the image plane's bounds reports the clamped focus, and one
// whose back focus cannot be carried is a focus failure.
func TestFirstOrderFocusFloor(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	sys := firstOrderSinglet()
	sys.FocusHi = 10 // the back focus is ~98: the plane cannot reach it
	got, err := dev.FirstOrder([]FirstOrderSystem{sys})
	if err != nil {
		t.Fatalf("FirstOrder: %v", err)
	}
	if got[0].Status != 2 {
		t.Fatalf("status = %d, want 2 (focus clamped out of tolerance): %+v", got[0].Status, got[0])
	}
}

// TestFirstOrderRepairsTheRealZoom runs the repair on the 35 mm wide position
// of the six-element fixture (14 surfaces, eight curvature variables, virtual
// pupil), with the focus check off so the fixture's off-focus back airspace is
// not what the test measures.
func TestFirstOrderRepairsTheRealZoom(t *testing.T) {
	dev, err := Open(ModeGPU, false)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer dev.Close()

	cam := loadZoomSystem(t, zoomFixture, 0, 35, nil)
	curv := []int{0, 1, 2, 3, 4, 5, 7, 8}
	sys := FirstOrderSystem{
		Surfaces:  cam.Surfaces,
		Curvature: curv,
		Focus:     -1,
		Target:    35,
	}
	for range curv {
		sys.Bounds = append(sys.Bounds, [2]float64{-0.1, 0.1})
	}
	rng := rand.New(rand.NewSource(11))
	const n = 32
	systems := make([]FirstOrderSystem, n)
	for i := range systems {
		s := sys
		s.Surfaces = append([]ParaxialSurface{}, sys.Surfaces...)
		scale := 0.7 + 0.6*rng.Float64()
		for _, at := range curv {
			if s.Surfaces[at].Radius != 0 {
				s.Surfaces[at].Radius /= scale
			}
		}
		systems[i] = s
	}
	got, err := dev.FirstOrder(systems)
	if err != nil {
		t.Fatalf("FirstOrder: %v", err)
	}
	solved := 0
	for i := range got {
		if got[i].Status != 0 {
			continue
		}
		solved++
		if math.Abs(got[i].EFL-35) > 0.05 {
			t.Fatalf("sample %d: kernel EFL %.5f, want 35", i, got[i].EFL)
		}
		efl, _, _ := firstOrderSolved(systems[i], got[i])
		if math.Abs(math.Abs(efl)-35) > 0.2 {
			t.Fatalf("sample %d: CPU EFL %.4f after the repair, want 35", i, efl)
		}
	}
	if solved < n/3 {
		t.Fatalf("only %d/%d samples were repaired", solved, n)
	}
	paths := map[float64]int{}
	for i := range got {
		paths[got[i].Dbg[3]]++
	}
	t.Logf("repaired %d/%d starts of the six-element fixture (paths %v)", solved, n, paths)
}
