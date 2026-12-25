package analysis

// KindInfo describes one canonical `rayweave analysis` kind. CLI validation,
// MCP descriptions and schema topics derive their lists from Kinds so adding a
// kind does not require editing several unrelated switch statements.
type KindInfo struct {
	Name string
}

var Kinds = []KindInfo{
	{Name: "distortion"},
	{Name: "color"},
	{Name: "field-curvature"},
	{Name: "relative-illumination"},
	{Name: "encircled-energy"},
	{Name: "seidel"},
	{Name: "spot"},
	{Name: "ray-fan"},
	{Name: "wavefront"},
	{Name: "psf"},
	{Name: "footprint"},
	{Name: "pupil-aberration"},
	{Name: "angle-vs-height"},
}

// KindNames returns the canonical kind names in menu order.
func KindNames() []string {
	out := make([]string, len(Kinds))
	for i, k := range Kinds {
		out[i] = k.Name
	}
	return out
}

// IsKind reports whether name is a canonical analysis kind.
func IsKind(name string) bool {
	for _, k := range Kinds {
		if k.Name == name {
			return true
		}
	}
	return false
}
