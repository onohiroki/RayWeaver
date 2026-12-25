package vignette

// The fit's built-in settings, shared by the `vignette` command's flag defaults
// and every caller that renders a document without a `vignette:` section (the
// seed and escape diagram save). One source keeps the drawn clear apertures
// equal to the ones `rayweave vignette` reports.
const (
	// DefaultIterations is the number of diameter/pupil passes.
	DefaultIterations = 3
	// DefaultClearanceMM is the clearance added to each side of a fitted
	// clear diameter (mm).
	DefaultClearanceMM = 0.2
)
