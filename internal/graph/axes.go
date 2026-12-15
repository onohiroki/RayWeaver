package graph

import "math"

// niceCeil rounds a positive magnitude up to 1, 2 or 5 times a power of ten.
func niceCeil(v float64) float64 {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 1
	}
	exp := math.Floor(math.Log10(v))
	base := math.Pow(10, exp)
	f := v / base
	switch {
	case f <= 1+1e-9:
		return base
	case f <= 2+1e-9:
		return 2 * base
	case f <= 5+1e-9:
		return 5 * base
	default:
		return 10 * base
	}
}

// symmetricAxis builds an axis centred on zero with the given unit and label.
// maxAbs is rounded up so the ticks are round numbers.
func symmetricAxis(minAbs float64, label, unit string) Axis {
	limit := niceCeil(minAbs)
	if limit <= 0 {
		limit = 1
	}
	return Axis{
		Label: label,
		Unit:  unit,
		Min:   -limit,
		Max:   limit,
		Ticks: linearTicks(-limit, limit, 4),
	}
}

// linearTicks returns n+1 evenly spaced ticks from min to max.
func linearTicks(min, max float64, n int) []float64 {
	if n < 1 {
		n = 1
	}
	ticks := make([]float64, n+1)
	for i := range ticks {
		ticks[i] = min + (max-min)*float64(i)/float64(n)
	}
	return ticks
}
