package main

import (
	"github.com/onohiroki/rayweaver/internal/optimize"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// firstOrderProbe evaluates the first pass's EFL and back focus from a layout
// whose only varying quantities are the repair curvatures and the focus
// airspace. The repair runs tens of evaluations per sample, and rebuilding the
// whole prescription for each of them — apply the variables, resolve the glass
// indices, classify the elements — is most of its cost. The probe keeps one
// copy of the base surfaces and one resolved index vector and rewrites only the
// curvatures and the focus thickness before each first-order trace.
//
// The traces are the same ones paraxial.Compute uses (FirstOrderWithIndices
// shares its forward trace and sign conventions), so a repaired layout reaches
// the same EFL the gates will measure; only the outputs the repair never reads
// are skipped.
type firstOrderProbe struct {
	surfaces []types.Surface
	indices  []float64
	// scratch is the trace's working set: the repair evaluates thousands of
	// trials of this one layout, so it must not allocate per trial.
	scratch paraxial.FirstOrderScratch
	// curvAt maps each repair variable (in repairVars order) to its surface.
	curvAt []int
	// focusAt is the image-plane airspace's surface index, -1 when the document
	// has no focus variable.
	focusAt int
}

// firstOrderProbe builds the probe for a sample. It reports nil when the first
// config has no geometry or a repair variable cannot be located on a surface;
// the caller then keeps the old rebuild-per-trial path.
func (c *seedContext) firstOrderProbe(opt *optimize.Optimizer, x []float64) *firstOrderProbe {
	if len(c.repairVars) == 0 || c.passFirst < 0 || len(c.repairSurface) != len(c.repairVars) {
		return nil
	}
	id := c.configs[c.passFirst].ID
	geo, _ := opt.FinalConfigsScratch(x)
	base := geo[id]
	if len(base) == 0 {
		return nil
	}
	p := &firstOrderProbe{
		surfaces: append([]types.Surface(nil), base...),
		indices:  paraxial.Indices(base, c.wavelength, c.gc),
		focusAt:  -1,
	}
	if c.focusSurface > 0 {
		for i := range p.surfaces {
			if p.surfaces[i].ID == c.focusSurface {
				p.focusAt = i
				break
			}
		}
	}
	for j := range c.repairVars {
		pos := -1
		for i := range p.surfaces {
			if p.surfaces[i].ID == c.repairSurface[j] {
				pos = i
				break
			}
		}
		if pos < 0 {
			return nil
		}
		p.curvAt = append(p.curvAt, pos)
	}
	return p
}

// eval traces the probe's current layout and returns its EFL and back focus.
func (p *firstOrderProbe) eval() (efl, bfl float64, ok bool) {
	fo := p.scratch.FirstOrder(p.surfaces, p.indices)
	return fo.FocalLength, fo.BackFocalDistance, fo.OK
}

// jacobian returns the curvature derivatives of the EFL and the back focus at
// the probe's current state. ok is false for a layout whose analytic sweep does
// not apply (an asphere, a mirror, no real back focus); the caller then falls
// back to finite differences.
func (p *firstOrderProbe) jacobian() (dEFL, dBFD []float64, ok bool) {
	return p.scratch.Jacobian(p.surfaces, p.indices)
}

func (p *firstOrderProbe) curv(j int) float64 {
	return p.surfaces[p.curvAt[j]].Curvature
}

func (p *firstOrderProbe) setCurv(j int, v float64) {
	surface.SetCurvature(&p.surfaces[p.curvAt[j]], v)
}

func (p *firstOrderProbe) focus() float64 {
	if p.focusAt < 0 {
		return 0
	}
	return p.surfaces[p.focusAt].Thickness
}

func (p *firstOrderProbe) setFocus(v float64) {
	if p.focusAt >= 0 {
		p.surfaces[p.focusAt].Thickness = v
	}
}

// commit writes the probe's curvatures and focus back into the variable vector,
// which is what the caller's FinalConfigs will apply. Nothing else in x was
// touched: the probe started from the fully applied sample.
func (c *seedContext) commitProbe(p *firstOrderProbe, x []float64) {
	if p == nil {
		return
	}
	for j, vi := range c.repairVars {
		x[vi] = p.curv(j)
	}
	if c.focusVar >= 0 && p.focusAt >= 0 {
		x[c.focusVar] = p.focus()
	}
}
