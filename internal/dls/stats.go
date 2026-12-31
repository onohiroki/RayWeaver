package dls

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/types"
)

type IPoint struct {
	X, Y float64
	OPL  float64
	OK   bool
	// Area is the pupil-cell area weight (∝ r/R for the polar grid): the
	// fraction of the entrance-pupil flux each grid ray represents.
	Area float64
	// Intensity is the mean transmitted s/p intensity of the ray
	// ((IntensityS+IntensityP)/2), capturing Fresnel/TMM reflection losses.
	Intensity float64
	// PupilX/PupilY are the relative pupil coordinates (unit aperture coords
	// × radius; centre applied to Origin). Used by DCO and pupil-pair merit
	// kinds for pupil-shift pairing.
	PupilX, PupilY float64
	// Soft marks a point traced by the soft grid: SoftSurvival is its smooth
	// through-system weight S_i ∈ [0,1] and SoftProgress is its cumulative
	// surface progress ρ_i ∈ [0,1]. Both are ignored by the hard spot kinds.
	Soft         bool
	SoftSurvival float64
	SoftProgress float64
	// SoftMinMargin is the smallest signed soft margin recorded on the ray
	// (aperture/glass/miss in mm, TIR in rad; positive = passes). HasSoftMargin
	// is false when the trace recorded no aperture/glass/TIR/miss condition.
	SoftMinMargin float64
	HasSoftMargin bool
}

func Centroid(points []IPoint) (cx, cy float64, count int) {
	for _, p := range points {
		if !p.OK {
			continue
		}
		cx += p.X
		cy += p.Y
		count++
	}
	if count == 0 {
		return 0, 0, 0
	}
	cx /= float64(count)
	cy /= float64(count)
	return cx, cy, count
}

func ComputeSpotRMS(points []IPoint) float64 {
	cx, cy, count := Centroid(points)
	if count == 0 {
		return 1e6
	}

	var sumSq float64
	for _, p := range points {
		if !p.OK {
			continue
		}
		dx := p.X - cx
		dy := p.Y - cy
		sumSq += dx*dx + dy*dy
	}

	return math.Sqrt(sumSq / float64(count))
}

func BuildPath(surfaces []types.Surface) []int {
	return BuildPathInto(nil, surfaces)
}

// BuildPathInto is BuildPath writing into dst when it has enough capacity.
func BuildPathInto(dst []int, surfaces []types.Surface) []int {
	path := append(dst[:0], 0)
	for _, s := range surfaces {
		if s.ID > 0 {
			path = append(path, s.ID)
		}
	}
	return path
}

func SurfaceIndex(surfaces []types.Surface, id int) int {
	for i, s := range surfaces {
		if s.ID == id {
			return i
		}
	}
	return -1
}
