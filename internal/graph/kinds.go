package graph

import "strings"

// KindInfo describes one canonical graph sub-command. CLI parsing, schema
// subtopics and help routing derive their kind lists from Kinds.
type KindInfo struct {
	Name     Kind
	Summary  string
	Analysis bool // rendered from canonical analysis_results
}

var Kinds = []KindInfo{
	{Name: KindSpot, Summary: "spot diagrams"},
	{Name: KindTransverse, Summary: "transverse ray fans"},
	{Name: KindLongitudinal, Summary: "longitudinal aberration sheet"},
	{Name: KindMTF, Summary: "MTF curves"},
	{Name: KindPSF, Summary: "PSF maps or profiles"},
	{Name: KindOPD, Summary: "OPD line graphs"},
	{Name: KindOPDMap, Summary: "OPD maps"},
	{Name: KindElementPowers, Summary: "element-power fingerprints"},
	{Name: KindDistortion, Summary: "distortion curve and grid", Analysis: true},
	{Name: KindFieldCurvature, Summary: "field curvature, astigmatism and best focus", Analysis: true},
	{Name: KindColor, Summary: "axial and lateral colour", Analysis: true},
	{Name: KindRelativeIllumination, Summary: "relative illumination", Analysis: true},
	{Name: KindEncircledEnergy, Summary: "encircled energy radii", Analysis: true},
	{Name: KindSeidel, Summary: "per-surface Seidel coefficients", Analysis: true},
	{Name: KindFootprint, Summary: "ray footprint on a selected surface", Analysis: true},
	{Name: KindPupilAberration, Summary: "real-vs-paraxial pupil aberration at the stop", Analysis: true},
	{Name: KindAngleVsHeight, Summary: "incident angle vs surface height (including DOE surfaces)", Analysis: true},
	{Name: KindSheet, Summary: "A4 layout of spot, transverse and longitudinal sections"},
}

// KindNames returns the canonical graph names in menu order.
func KindNames() []string {
	out := make([]string, len(Kinds))
	for i, k := range Kinds {
		out[i] = string(k.Name)
	}
	return out
}

func kindErrorList() string {
	names := KindNames()
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}
