package clispec

// Seed is the flag surface of `rayweave seed`: the random-sampling + top-N
// initial-solution search. It only sets optimization.seed; the search itself
// is implemented in cmd/rayweave/seed.go.
var Seed = Spec{Command: "seed", Flags: []Flag{
	{Name: "samples", Kind: Int, Role: RoleSetting,
		Help: "number of random variable vectors to draw (default optimization.seed.samples, else 1000)"},
	{Name: "top-n", Kind: Int, Role: RoleSetting,
		Help: "number of diverse candidates to keep (default optimization.seed.top_n, else 10)"},
	{Name: "mode", Kind: String, Role: RoleSetting,
		Help: "sampling distribution: uniform (default) or lhs (Latin hypercube)"},
	{Name: "space", Kind: String, Role: RoleSetting,
		Help: "sampling box: bounds (default, the declared min/max) or jitter (nominal ±jitter×range)"},
	{Name: "jitter", Kind: Float, Role: RoleSetting,
		Help: "jitter half-width as a fraction of the variable range (default 0.3; space=jitter only)"},
	{Name: "coarse-rays", Kind: Int, Role: RoleSetting,
		Help: "pupil-grid rays for the throughput gate and the optical-merit score (default 16)"},
	{Name: "min-throughput", Kind: Float, Role: RoleSetting,
		Help: "smallest surviving field fraction a candidate may have (default 0.9)"},
	{Name: "max-track", Kind: Float, Role: RoleSetting,
		Help: "reject candidates whose total track exceeds this many mm (0 = no track gate)"},
	{Name: "diversity", Kind: Float, Role: RoleSetting,
		Help: "minimum normalised distance between kept candidates (default 0.15; 0 disables)"},
	{Name: "seed", Kind: Int, Role: RoleSetting,
		Help: "deterministic sampler seed (default 1)"},
	{Name: "workers", Kind: Int, Role: RoleSetting,
		Help: "evaluation worker count (default GOMAXPROCS)"},
	{Name: "save", Kind: String, Role: RoleOutput,
		Help: "save each kept candidate to FILE0.yaml, FILE1.yaml, ..."},
	{Name: "verbose", Kind: Bool, Role: RoleAction,
		Help: "print a summary of the search to stderr"},
	{Name: "glass-dir", Kind: String, Role: RoleSetting,
		Help: "AGF glass catalog directory"},
}}
