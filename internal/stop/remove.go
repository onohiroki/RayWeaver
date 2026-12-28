package stop

import (
	"fmt"
	"math"

	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

// RemoveRequest is one stop-removal run.
type RemoveRequest struct {
	// ConfigIDs and Surfaces are the document's configs in order. Surfaces are
	// not mutated; the converted lists are returned.
	ConfigIDs []string
	Surfaces  [][]types.Surface
	// Reference is the config whose entrance pupil the caller writes at the
	// document level.
	Reference int
	// StopSurface is the physical stop to remove; it must be present in every
	// config.
	StopSurface int
	// EPZ and EPD are the resolved entrance pupil of each config *before* the
	// removal, in mm and measured from that config's first surface vertex (the
	// frame the stop itself created when it became the first surface). These
	// are the pupil the physical stop delivers.
	EPZ []float64
	EPD []float64
	// Wavelength is the reference wavelength of the paraxial trace.
	Wavelength float64
	// Glass is the glass catalogue the paraxial trace resolves materials from.
	Glass *glass.Catalog
}

// RemoveConfigReport is one config's dematerialization result.
type RemoveConfigReport struct {
	ConfigID              string
	Reference             bool
	RemovedSurface        int
	RemovedZ              float64
	RemovedDiameter       float64
	PreviousSurface       int
	NextSurface           int
	MergedThickness       float64
	FrameShiftMM          float64
	EntrancePupilZ        float64
	EntrancePupilDiameter float64
	Magnification         float64
}

// RemoveReport is the dematerialization report.
type RemoveReport struct {
	Reference       int
	ReferenceConfig string
	StopSurface     int
	FrameShiftMM    float64
	Configs         []RemoveConfigReport
	Warnings        []string
}

// Remove deletes the physical stop from every config, folds the air gap it
// occupied back into the surface in front of it (or drops the frame shift when
// it was the first surface), and reports the entrance pupil each config now
// declares. The returned lists are new slices; the request's surfaces are not
// modified.
func Remove(req RemoveRequest) ([][]types.Surface, RemoveReport, error) {
	if req.StopSurface <= 0 {
		return nil, RemoveReport{}, fmt.Errorf("stop_surface is required")
	}
	if len(req.Surfaces) == 0 {
		return nil, RemoveReport{}, fmt.Errorf("no configs to process")
	}
	if req.Reference < 0 || req.Reference >= len(req.Surfaces) {
		return nil, RemoveReport{}, fmt.Errorf("reference config %d is out of range", req.Reference)
	}
	if len(req.EPZ) != len(req.Surfaces) || len(req.EPD) != len(req.Surfaces) {
		return nil, RemoveReport{}, fmt.Errorf("one entrance pupil per config is required (%d configs, %d positions, %d diameters)",
			len(req.Surfaces), len(req.EPZ), len(req.EPD))
	}

	rep := RemoveReport{
		Reference:       req.Reference,
		ReferenceConfig: configLabel(req.ConfigIDs, req.Reference),
		StopSurface:     req.StopSurface,
	}
	frameShift := math.NaN()
	out := make([][]types.Surface, len(req.Surfaces))
	for ci := range req.Surfaces {
		s := clone(req.Surfaces[ci])
		surface.Precompute(s)
		idx := indexOfID(s, req.StopSurface)
		if idx < 0 {
			return nil, RemoveReport{}, fmt.Errorf("config %s has no surface %d (chief.pupil.stop_surface)",
				configLabel(req.ConfigIDs, ci), req.StopSurface)
		}
		if err := checkPlaneStop(s, idx); err != nil {
			return nil, RemoveReport{}, fmt.Errorf("config %s: %v", configLabel(req.ConfigIDs, ci), err)
		}
		stop := s[idx]
		cr := RemoveConfigReport{
			ConfigID:              configLabel(req.ConfigIDs, ci),
			Reference:             ci == req.Reference,
			RemovedSurface:        req.StopSurface,
			RemovedZ:              stop.PhysicalZ,
			RemovedDiameter:       stop.Diameter,
			EntrancePupilDiameter: req.EPD[ci],
		}
		if idx > 0 {
			cr.PreviousSurface = s[idx-1].ID
		}
		if idx+1 < len(s) {
			cr.NextSurface = s[idx+1].ID
		}
		if stop.Role != "stop" {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf(
				"config %s: surface %d carried no role: \"stop\" (the declared pupil named it)", configLabel(req.ConfigIDs, ci), stop.ID))
		}
		if stop.Coating != "" {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf(
				"config %s: surface %d carried coating %q, which is removed with the surface",
				configLabel(req.ConfigIDs, ci), stop.ID, stop.Coating))
		}

		shift := 0.0
		if idx == 0 {
			// The stop was the frame origin: dropping it moves every following
			// surface back by its thickness, and the caller must undo that
			// translation on the absolute-Z inputs.
			shift = stop.Thickness
			rest := make([]types.Surface, len(s)-1)
			copy(rest, s[1:])
			out[ci] = rest
		} else {
			s[idx-1].Thickness += stop.Thickness
			cr.MergedThickness = s[idx-1].Thickness
			rest := make([]types.Surface, 0, len(s)-1)
			rest = append(rest, s[:idx]...)
			rest = append(rest, s[idx+1:]...)
			out[ci] = rest
		}
		if math.IsNaN(frameShift) {
			frameShift = shift
		} else if math.Abs(frameShift-shift) > 1e-9 {
			return nil, RemoveReport{}, fmt.Errorf(
				"configs disagree on the frame shift (%.6f vs %.6f mm): the removed stop is the first surface in only some configs",
				frameShift, shift)
		}
		cr.FrameShiftMM = shift
		cr.EntrancePupilZ = req.EPZ[ci] - shift
		if stop.Diameter > 0 {
			cr.Magnification = req.EPD[ci] / stop.Diameter
		}
		rep.Configs = append(rep.Configs, cr)
	}
	rep.FrameShiftMM = frameShift
	return out, rep, nil
}

// checkPlaneStop rejects a surface that is not a zero-power untilted plane in
// an air gap: removing it would change the optics, not just the pupil
// declaration.
func checkPlaneStop(surfaces []types.Surface, idx int) error {
	s := &surfaces[idx]
	switch {
	case s.Diameter <= 0:
		return fmt.Errorf("surface %d has no fixed clear diameter, so it cannot be the physical stop", s.ID)
	case s.Curvature != 0 || len(s.Coefficients) > 0:
		return fmt.Errorf("surface %d is not a plane (curvature %g); a materialized stop has no optical power",
			s.ID, s.Curvature)
	case s.Type != "" && s.Type != types.Sphere:
		return fmt.Errorf("surface %d is a %s, not a plane stop", s.ID, s.Type)
	case !s.Material.IsAir():
		return fmt.Errorf("surface %d is not in air (material %s); removing it would change the optics",
			s.ID, s.Material.String())
	case idx > 0 && !surfaces[idx-1].Material.IsAir():
		return fmt.Errorf("surface %d follows glass; a physical stop lives in an air gap", s.ID)
	case len(s.Decenter) > 0:
		return fmt.Errorf("surface %d is decentered or tilted; a materialized stop is an untilted plane", s.ID)
	case s.Reflect:
		return fmt.Errorf("surface %d is a mirror", s.ID)
	}
	return nil
}
