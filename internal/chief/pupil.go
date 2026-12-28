package chief

import (
	"fmt"
	"math"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// probeStopDiameter is the paraxial probe aperture used to solve a stop's
// clear diameter from an entrance-pupil diameter. The entrance-pupil radius is
// linear in the stop radius, so the magnification is the probe's entrance-pupil
// radius divided by the probe's stop radius.
const probeStopDiameter = 2.0

// PupilRequest is one config's entrance-pupil preparation input. Aperture is
// the effective specification (the config override applied); it is nil when
// the document states no brightness.
type PupilRequest struct {
	Chief *types.ChiefInput
	// Pupil is the effective declaration (a config override wins over
	// chief.pupil). Nil falls back to Chief.Pupil.
	Pupil            *types.PupilConfig
	Aperture         *types.ApertureConfig
	Surfaces         []types.Surface
	Fields           []types.FieldDef
	ReferenceSurface int
	NumRays          int
	Wavelength       float64
	Glass            *glass.Catalog
}

// PreparePupil resolves the config's entrance pupil from the declared pupil
// (position) and aperture (brightness). It is the single place that decides
// the pupil, so chief, paraxial, constraints, PSF and the optimiser cannot
// disagree:
//
//   - chief.pupil absent: derive the position from the estimated aperture
//     plane; a declared aperture only sets the diameter.
//   - aperture_stop: the position is the stop's paraxial image; a declared
//     aperture solves the stop's clear diameter so the delivered EPD matches.
//   - entrance_pupil_position: the position is axial_position; the aperture
//     diameter is used as-is.
//
// The returned surface slice is the request's own when nothing changed, or a
// copy with the solved stop diameter. The request's slice is never mutated.
func PreparePupil(req PupilRequest) (types.ResolvedPupil, []types.Surface, error) {
	if req.Glass == nil {
		req.Glass = glass.NewCatalog()
	}
	surfaces := req.Surfaces
	if len(surfaces) > 0 {
		surface.Precompute(surfaces)
	}
	wl := req.Wavelength
	if wl <= 0 {
		wl = types.DefaultWavelength
	}
	aperture := req.Aperture
	if aperture.IsZero() {
		aperture = nil
	}
	p := req.Pupil
	if p == nil && req.Chief != nil {
		p = req.Chief.Pupil
	}

	switch {
	case p == nil:
		derived, ok := DeriveEntrancePupil(types.System{Surfaces: surfaces}, req.Fields,
			req.ReferenceSurface, req.NumRays, req.Glass, wl)
		if !ok {
			if aperture != nil {
				return types.ResolvedPupil{}, nil, fmt.Errorf("cannot derive an entrance-pupil position (no beam-limiting aperture): declare chief.pupil with mode entrance_pupil_position and axial_position")
			}
			return types.ResolvedPupil{}, nil, fmt.Errorf("cannot derive an entrance pupil (no beam-limiting aperture): declare chief.pupil and chief.aperture")
		}
		rp := types.ResolvedPupil{
			Mode:          types.PupilModeDerived,
			AxialPosition: derived.AxialPosition,
			Diameter:      derived.Diameter,
		}
		if aperture != nil {
			epd, err := ApertureDiameter(aperture, surfaces, wl, req.Glass)
			if err != nil {
				return types.ResolvedPupil{}, nil, err
			}
			rp.Diameter = epd
		}
		return rp, req.Surfaces, nil

	case p.Mode == types.PupilModeEntrancePupilPosition:
		if p.AxialPosition == nil {
			return types.ResolvedPupil{}, nil, fmt.Errorf("chief.pupil.mode entrance_pupil_position requires axial_position")
		}
		if aperture == nil {
			return types.ResolvedPupil{}, nil, fmt.Errorf("chief.pupil.mode entrance_pupil_position has no physical stop to derive the diameter from: declare chief.aperture")
		}
		epd, err := ApertureDiameter(aperture, surfaces, wl, req.Glass)
		if err != nil {
			return types.ResolvedPupil{}, nil, err
		}
		return types.ResolvedPupil{
			Mode:          types.PupilModeEntrancePupilPosition,
			AxialPosition: *p.AxialPosition,
			Diameter:      epd,
		}, req.Surfaces, nil

	case p.Mode == types.PupilModeApertureStop:
		stopID := p.StopSurface
		if stopID <= 0 {
			return types.ResolvedPupil{}, nil, fmt.Errorf("chief.pupil.mode aperture_stop requires stop_surface")
		}
		idx := -1
		for i := range surfaces {
			if surfaces[i].ID == stopID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return types.ResolvedPupil{}, nil, fmt.Errorf("chief.pupil.stop_surface %d is not present in this config", stopID)
		}
		if p.StopReference {
			if aperture == nil {
				return types.ResolvedPupil{}, nil, fmt.Errorf("chief.pupil.stop_reference requires chief.aperture to define the entrance-pupil diameter")
			}
			epd, err := ApertureDiameter(aperture, surfaces, wl, req.Glass)
			if err != nil {
				return types.ResolvedPupil{}, nil, err
			}
			// The stop is only an aiming/aberration reference. Its location is
			// the paraxial image of a probe at the stop plane; its clear
			// diameter is deliberately cleared so the trace does not clip there.
			probe := append([]types.Surface(nil), surfaces...)
			probe[idx].Diameter = probeStopDiameter
			surface.Precompute(probe)
			loc, _, ok := paraxial.EntrancePupil(probe, stopID, wl, req.Glass)
			if !ok {
				return types.ResolvedPupil{}, nil, fmt.Errorf("cannot locate the entrance pupil for chief.pupil.stop_surface %d", stopID)
			}
			solved := append([]types.Surface(nil), surfaces...)
			solved[idx].Diameter = 0
			surface.Precompute(solved)
			return types.ResolvedPupil{
				Mode:          types.PupilModeApertureStop,
				StopSurface:   stopID,
				AxialPosition: loc,
				Diameter:      epd,
			}, solved, nil
		}
		if surfaces[idx].Diameter <= 0 {
			return types.ResolvedPupil{}, nil, fmt.Errorf("chief.pupil.stop_surface %d has no fixed diameter: a stop needs a fixed clear diameter (a surface without one is fit-managed)", stopID)
		}
		if aperture == nil {
			loc, radius, ok := paraxial.EntrancePupil(surfaces, stopID, wl, req.Glass)
			if !ok || radius <= 0 {
				return types.ResolvedPupil{}, nil, fmt.Errorf("cannot image chief.pupil.stop_surface %d as an entrance pupil: give the stop a positive diameter or declare chief.aperture", stopID)
			}
			return types.ResolvedPupil{
				Mode:          types.PupilModeApertureStop,
				StopSurface:   stopID,
				AxialPosition: loc,
				Diameter:      2 * radius,
			}, req.Surfaces, nil
		}
		epd, err := ApertureDiameter(aperture, surfaces, wl, req.Glass)
		if err != nil {
			return types.ResolvedPupil{}, nil, err
		}
		solved, loc, err := SolveStopDiameter(surfaces, idx, epd, wl, req.Glass)
		if err != nil {
			return types.ResolvedPupil{}, nil, err
		}
		return types.ResolvedPupil{
			Mode:          types.PupilModeApertureStop,
			StopSurface:   stopID,
			AxialPosition: loc,
			Diameter:      epd,
		}, solved, nil

	default:
		return types.ResolvedPupil{}, nil, fmt.Errorf("chief.pupil.mode %q is unknown: want aperture_stop or entrance_pupil_position", p.Mode)
	}
}

// apertureDiameter converts the brightness specification to an entrance-pupil
// diameter. The F-number and the numerical aperture are the infinite-conjugate
// image-space values the paraxial result reports (|EFL|/EPD and 1/(2·F/#)), so
// they need a finite EFL; an afocal system must state the diameter.
func ApertureDiameter(a *types.ApertureConfig, surfaces []types.Surface, wl float64, gc *glass.Catalog) (float64, error) {
	if a == nil {
		return 0, fmt.Errorf("no aperture specification")
	}
	unit, err := a.Unit()
	if err != nil {
		return 0, err
	}
	switch unit {
	case "entrance_pupil_diameter":
		return a.EntrancePupilDiameter, nil
	case "f_number":
		efl := math.Abs(paraxial.Compute(types.System{Surfaces: surfaces}, wl, gc, 0, nil).FocalLength)
		if efl <= 0 {
			return 0, fmt.Errorf("chief.aperture.f_number needs a finite EFL (this system is afocal): state entrance_pupil_diameter instead")
		}
		return efl / a.FNumber, nil
	default: // numerical_aperture
		efl := math.Abs(paraxial.Compute(types.System{Surfaces: surfaces}, wl, gc, 0, nil).FocalLength)
		if efl <= 0 {
			return 0, fmt.Errorf("chief.aperture.numerical_aperture needs a finite EFL (this system is afocal): state entrance_pupil_diameter instead")
		}
		return 2 * efl * a.NumericalAperture, nil
	}
}

// solveStopDiameter scales the stop's clear diameter so the front group
// delivers epd, and returns the solved surfaces together with the
// entrance-pupil location. The stop radius images linearly, so one probe
// diameter is enough (a zero diameter stop is probed at probeStopDiameter).
func SolveStopDiameter(surfaces []types.Surface, stopIdx int, epd float64, wl float64, gc *glass.Catalog) ([]types.Surface, float64, error) {
	if epd <= 0 {
		return nil, 0, fmt.Errorf("entrance-pupil diameter must be positive (got %g mm)", epd)
	}
	work := append([]types.Surface(nil), surfaces...)
	probe := probeStopDiameter
	if work[stopIdx].Diameter > 0 {
		probe = work[stopIdx].Diameter
	}
	work[stopIdx].Diameter = probe
	surface.Precompute(work)
	loc, radius, ok := paraxial.EntrancePupil(work, work[stopIdx].ID, wl, gc)
	if !ok || radius <= 0 {
		return nil, 0, fmt.Errorf("cannot image the stop surface as an entrance pupil: no usable front-group magnification")
	}
	mag := radius / (probe / 2)
	if math.IsNaN(mag) || math.IsInf(mag, 0) || mag <= 0 {
		return nil, 0, fmt.Errorf("stop magnification is not positive/finite")
	}
	solvedDiameter := epd / mag
	if math.IsNaN(solvedDiameter) || math.IsInf(solvedDiameter, 0) || solvedDiameter <= 0 {
		return nil, 0, fmt.Errorf("solved stop diameter is not positive/finite")
	}
	solved := append([]types.Surface(nil), surfaces...)
	solved[stopIdx].Diameter = solvedDiameter
	surface.Precompute(solved)
	return solved, loc, nil
}
