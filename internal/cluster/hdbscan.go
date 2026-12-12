// Package cluster implements HDBSCAN* (Campello, Moulavi & Sander, 2013) over
// an arbitrary distance function. It is used by `rayweave seed` to group
// first-order lens solutions into families: a density-based method is the right
// tool because the number of families is unknown and the interesting families
// are separated by empty regions of the element-power space.
//
// The implementation is a faithful port of the reference algorithm (condensed
// tree, excess-of-mass selection, cluster-selection epsilon, GLOSH outlier
// scores) but is written for a complete graph without materialising the O(n^2)
// distance matrix: the mutual-reachability MST is built with Prim on the fly,
// so the run needs O(n) memory and O(n^2) distance evaluations.
package cluster

import (
	"math"
	"sort"
)

// Config controls the clustering.
type Config struct {
	// MinClusterSize is the smallest group that can be a cluster; smaller
	// groups are pruned as noise.
	MinClusterSize int
	// MinSamples is the neighbourhood size that sets a point's core distance.
	// Larger values make the density estimate more conservative.
	MinSamples int
	// Epsilon merges clusters whose separation is below it (0 = no merge).
	Epsilon float64
	// AllowSingleCluster lets the root itself be returned as one cluster
	// instead of treating every point as noise when there is only one dense
	// group.
	AllowSingleCluster bool
}

// Distance returns the distance between points i and j. It must be symmetric
// and satisfy d(i,i) == 0; the implementation never calls it with i == j.
type Distance func(i, j int) float64

// Result is the flat clustering of n points.
type Result struct {
	// Labels assigns every point a cluster index in [0, len(Sizes)) or -1 for
	// noise.
	Labels []int
	// Probability is the membership strength (0..1) of each point's cluster.
	Probability []float64
	// Outlier is the GLOSH outlier score (0..1, larger = more outlying).
	Outlier []float64
	// Stability is the raw excess-of-mass stability of each cluster.
	Stability []float64
	// Sizes is the member count of each cluster, indexed by label.
	Sizes []int
	// Noise counts points with label -1.
	Noise int
}

// Run clusters n points.
func Run(n int, dist Distance, cfg Config) Result {
	res := Result{Labels: make([]int, n), Probability: make([]float64, n), Outlier: make([]float64, n)}
	for i := range res.Labels {
		res.Labels[i] = -1
	}
	minSize := cfg.MinClusterSize
	if minSize < 1 {
		minSize = 1
	}
	minSamples := cfg.MinSamples
	if minSamples < 1 {
		minSamples = minSize
	}
	if n == 0 || n < 2 || dist == nil || n < minSize {
		res.Noise = n
		return res
	}

	core := coreDistances(n, dist, minSamples)
	edges := mutualReachabilityMST(n, dist, core)
	link := linkage(n, edges)
	if len(link) != n-1 {
		// A disconnected distance (Inf/NaN) leaves a forest, not a tree; the
		// condensed-tree walk assumes a single root.
		res.Noise = n
		return res
	}
	rows := condense(link, n, minSize)
	if len(rows) == 0 {
		res.Noise = n
		return res
	}
	minParent, maxParent := parentRange(rows, n)
	stab := stability(rows, n, minParent, maxParent)
	deaths := maxLambdas(rows, maxParent)

	selected := excessOfMass(rows, stab, minParent, maxParent, cfg.AllowSingleCluster)
	if cfg.Epsilon > 0 && len(selected) > 1 {
		selected = epsilonSearch(rows, selected, minParent, cfg.Epsilon, cfg.AllowSingleCluster)
	}

	clusterIDs := make([]int, 0, len(selected))
	for id := range selected {
		clusterIDs = append(clusterIDs, id)
	}
	sort.Ints(clusterIDs)
	labelOf := make(map[int]int, len(clusterIDs))
	for i, id := range clusterIDs {
		labelOf[id] = i
	}
	assigned := assignLabels(rows, n, clusterIDs, labelOf, cfg.AllowSingleCluster, cfg.Epsilon)

	res.Labels = assigned
	res.Sizes = make([]int, len(clusterIDs))
	res.Stability = make([]float64, len(clusterIDs))
	for i, id := range clusterIDs {
		res.Stability[i] = stab[id]
	}
	for _, l := range assigned {
		if l >= 0 {
			res.Sizes[l]++
		} else {
			res.Noise++
		}
	}
	res.Probability = probabilities(rows, n, assigned, labelOf, deaths)
	res.Outlier = outlierScores(rows, n, maxParent)
	return res
}

func lambdaOf(d float64) float64 {
	// d == 0 means duplicate points: cap the similarity instead of returning
	// +Inf, which would make Inf-Inf stability differences NaN. A NaN distance
	// (a broken metric) is treated as a duplicate rather than poisoning the
	// whole tree.
	if math.IsNaN(d) || d < 1e-12 {
		d = 1e-12
	}
	if math.IsInf(d, 1) {
		return 0
	}
	return 1 / d
}

// coreDistances returns, for every point, the distance to its minSamples-th
// nearest neighbour (the point itself counts as the first neighbour, so
// minSamples=1 yields 0). A bounded max-heap keeps the k nearest without
// materialising a row of the distance matrix.
func coreDistances(n int, dist Distance, minSamples int) []float64 {
	core := make([]float64, n)
	k := minSamples - 1
	if k <= 0 {
		return core
	}
	if k > n-1 {
		k = n - 1
	}
	h := make([]float64, 0, k)
	for i := 0; i < n; i++ {
		h = h[:0]
		for j := 0; j < n; j++ {
			if i == j {
				continue
			}
			d := dist(i, j)
			if len(h) < k {
				h = append(h, d)
				siftUpMax(h, len(h)-1)
			} else if d < h[0] {
				h[0] = d
				siftDownMax(h, 0)
			}
		}
		core[i] = h[0]
	}
	return core
}

type edge struct {
	a, b int
	w    float64
}

// mutualReachabilityMST builds the minimum spanning tree of the complete graph
// under the mutual reachability distance max(core[i], core[j], d(i,j)).
func mutualReachabilityMST(n int, dist Distance, core []float64) []edge {
	const inf = math.MaxFloat64
	best := make([]float64, n)
	from := make([]int, n)
	in := make([]bool, n)
	for i := range best {
		best[i] = inf
	}
	best[0] = 0
	edges := make([]edge, 0, n-1)
	for iter := 0; iter < n; iter++ {
		v := -1
		for i := 0; i < n; i++ {
			if in[i] {
				continue
			}
			if v < 0 || best[i] < best[v] {
				v = i
			}
		}
		if v < 0 {
			break
		}
		in[v] = true
		if iter > 0 {
			edges = append(edges, edge{a: from[v], b: v, w: best[v]})
		}
		for w := 0; w < n; w++ {
			if in[w] {
				continue
			}
			d := math.Max(core[v], math.Max(core[w], dist(v, w)))
			if d < best[w] {
				best[w] = d
				from[w] = v
			}
		}
	}
	sort.SliceStable(edges, func(i, j int) bool {
		if edges[i].w != edges[j].w {
			return edges[i].w < edges[j].w
		}
		if edges[i].a != edges[j].a {
			return edges[i].a < edges[j].a
		}
		return edges[i].b < edges[j].b
	})
	return edges
}

// linkRow is one row of a single-linkage hierarchy in scipy's format: a merge
// of left and right at distance dist producing a component of size nodes.
type linkRow struct {
	left, right int
	dist        float64
	size        int
}

func linkage(n int, edges []edge) []linkRow {
	uf := newUF(2*n - 1)
	for i := range uf.parent {
		uf.parent[i] = i
		uf.size[i] = 1
	}
	rows := make([]linkRow, 0, n-1)
	for i, e := range edges {
		ra, rb := uf.find(e.a), uf.find(e.b)
		if ra == rb {
			continue
		}
		node := n + i
		rows = append(rows, linkRow{left: ra, right: rb, dist: e.w, size: uf.size[ra] + uf.size[rb]})
		uf.parent[ra] = node
		uf.parent[rb] = node
		uf.size[node] = uf.size[ra] + uf.size[rb]
	}
	return rows
}

type linkedUF struct {
	parent []int
	size   []int
}

func newUF(n int) *linkedUF {
	return &linkedUF{parent: make([]int, n), size: make([]int, n)}
}

func (u *linkedUF) find(x int) int {
	for u.parent[x] != x {
		u.parent[x] = u.parent[u.parent[x]]
		x = u.parent[x]
	}
	return x
}

// condRow is one edge of the condensed tree.
type condRow struct {
	parent int
	child  int
	lambda float64
	size   int
}

func nodeSize(rows []linkRow, n, node int) int {
	if node < n {
		return 1
	}
	return rows[node-n].size
}

func bfsFrom(rows []linkRow, n, root int) []int {
	out := []int{root}
	for i := 0; i < len(out); i++ {
		node := out[i]
		if node >= n {
			r := rows[node-n]
			out = append(out, r.left, r.right)
		}
	}
	return out
}

// condense prunes the hierarchy at minClusterSize and records, for every point,
// the similarity at which it leaves the cluster that contains it.
func condense(rows []linkRow, n, minClusterSize int) []condRow {
	root := 2*n - 2
	relabel := make([]int, 2*n-1)
	relabel[root] = n
	nextLabel := n + 1
	ignore := make([]bool, 2*n-1)
	out := make([]condRow, 0, 2*n)
	for _, node := range bfsFrom(rows, n, root) {
		if ignore[node] || node < n {
			continue
		}
		r := rows[node-n]
		lambda := lambdaOf(r.dist)
		left, right := r.left, r.right
		leftCount := nodeSize(rows, n, left)
		rightCount := nodeSize(rows, n, right)
		switch {
		case leftCount >= minClusterSize && rightCount >= minClusterSize:
			relabel[left] = nextLabel
			nextLabel++
			out = append(out, condRow{parent: relabel[node], child: relabel[left], lambda: lambda, size: leftCount})
			relabel[right] = nextLabel
			nextLabel++
			out = append(out, condRow{parent: relabel[node], child: relabel[right], lambda: lambda, size: rightCount})
		case leftCount < minClusterSize && rightCount < minClusterSize:
			out = appendLeaves(out, rows, n, left, relabel[node], lambda, ignore)
			out = appendLeaves(out, rows, n, right, relabel[node], lambda, ignore)
		case leftCount < minClusterSize:
			relabel[right] = relabel[node]
			out = appendLeaves(out, rows, n, left, relabel[node], lambda, ignore)
		default:
			relabel[left] = relabel[node]
			out = appendLeaves(out, rows, n, right, relabel[node], lambda, ignore)
		}
	}
	return out
}

func appendLeaves(out []condRow, rows []linkRow, n, root, parent int, lambda float64, ignore []bool) []condRow {
	for _, sub := range bfsFrom(rows, n, root) {
		if sub < n {
			out = append(out, condRow{parent: parent, child: sub, lambda: lambda, size: 1})
		}
		ignore[sub] = true
	}
	return out
}

func parentRange(rows []condRow, n int) (int, int) {
	minParent, maxParent := math.MaxInt, 0
	for _, r := range rows {
		if r.parent < minParent {
			minParent = r.parent
		}
		if r.parent > maxParent {
			maxParent = r.parent
		}
	}
	if minParent == math.MaxInt {
		return n, n
	}
	return minParent, maxParent
}

// stability computes the excess-of-mass stability of every cluster: the sum
// over its departing points of (lambda_depart - lambda_birth).
func stability(rows []condRow, n, minParent, maxParent int) map[int]float64 {
	births := make([]float64, maxParent+1)
	born := make([]bool, maxParent+1)
	for i := range births {
		births[i] = math.Inf(1)
	}
	births[minParent] = 0
	born[minParent] = true
	for _, r := range rows {
		if !born[r.child] || r.lambda < births[r.child] {
			births[r.child] = r.lambda
			born[r.child] = true
		}
	}
	out := make(map[int]float64, maxParent-minParent+1)
	for id := minParent; id <= maxParent; id++ {
		out[id] = 0
	}
	for _, r := range rows {
		diff := r.lambda - births[r.parent]
		if math.IsNaN(diff) || math.IsInf(diff, 0) {
			diff = 0
		}
		out[r.parent] += diff * float64(r.size)
	}
	return out
}

func maxLambdas(rows []condRow, maxParent int) []float64 {
	deaths := make([]float64, maxParent+1)
	for _, r := range rows {
		if r.lambda > deaths[r.parent] {
			deaths[r.parent] = r.lambda
		}
	}
	return deaths
}

func childrenMap(rows []condRow) map[int][]int {
	children := make(map[int][]int)
	for _, r := range rows {
		if r.size > 1 {
			children[r.parent] = append(children[r.parent], r.child)
		}
	}
	return children
}

func bfsFromDict(children map[int][]int, root int) []int {
	out := []int{root}
	for i := 0; i < len(out); i++ {
		out = append(out, children[out[i]]...)
	}
	return out
}

// excessOfMass selects clusters bottom-up: a node is selected when its own
// stability exceeds the total stability of the selected clusters below it.
func excessOfMass(rows []condRow, stab map[int]float64, minParent, maxParent int, allowSingle bool) map[int]bool {
	children := childrenMap(rows)
	ids := make([]int, 0, maxParent-minParent+1)
	for id := minParent; id <= maxParent; id++ {
		ids = append(ids, id)
	}
	// Process descending ids (children before parents); the root is the
	// smallest id.
	sort.Sort(sort.Reverse(sort.IntSlice(ids)))
	if !allowSingle {
		// The root is the smallest id and sorts last, so excluding it from the
		// candidate list is dropping the tail.
		ids = ids[:len(ids)-1]
	}
	isCluster := make(map[int]bool, len(ids))
	for _, id := range ids {
		isCluster[id] = true
	}
	for _, node := range ids {
		subtree := 0.0
		for _, ch := range children[node] {
			subtree += stab[ch]
		}
		if subtree > stab[node] {
			isCluster[node] = false
			stab[node] = subtree
		} else {
			for _, sub := range bfsFromDict(children, node) {
				if sub != node {
					isCluster[sub] = false
				}
			}
		}
	}
	selected := make(map[int]bool)
	for id, ok := range isCluster {
		if ok {
			selected[id] = true
		}
	}
	return selected
}

// epsilonSearch merges selected clusters upward while their separation is below
// epsilon, following the reference HDBSCAN cluster_selection_epsilon rule.
func epsilonSearch(rows []condRow, selected map[int]bool, minParent int, epsilon float64, allowSingle bool) map[int]bool {
	children := childrenMap(rows)
	parentOf := make(map[int]int)
	lambdaOfChild := make(map[int]float64)
	for _, r := range rows {
		if r.size > 1 {
			parentOf[r.child] = r.parent
			lambdaOfChild[r.child] = r.lambda
		}
	}
	// If the only EOM cluster is the root, the epsilon rule is skipped.
	if len(selected) == 1 {
		if _, ok := selected[minParent]; ok && allowSingle {
			return selected
		}
	}
	leaves := leafClusters(children, minParent)
	chosen := make(map[int]bool)
	processed := make(map[int]bool)
	for _, leaf := range leaves {
		lam, ok := lambdaOfChild[leaf]
		if !ok {
			continue
		}
		eps := 1 / lam
		if eps < epsilon {
			if processed[leaf] {
				continue
			}
			node := leaf
			for {
				parent, ok := parentOf[node]
				if !ok || parent == minParent {
					if allowSingle {
						node = minParent
					}
					break
				}
				parentLam, ok := lambdaOfChild[parent]
				if !ok {
					break
				}
				if 1/parentLam > epsilon {
					node = parent
					break
				}
				node = parent
			}
			chosen[node] = true
			for _, sub := range bfsFromDict(children, node) {
				if sub != node {
					processed[sub] = true
				}
			}
		} else {
			chosen[leaf] = true
		}
	}
	return chosen
}

func leafClusters(children map[int][]int, root int) []int {
	var leaves []int
	var walk func(int)
	walk = func(node int) {
		ch := children[node]
		if len(ch) == 0 {
			leaves = append(leaves, node)
			return
		}
		for _, c := range ch {
			walk(c)
		}
	}
	walk(root)
	sort.Ints(leaves)
	return leaves
}

// assignLabels walks the condensed tree: a selected cluster is a component
// root, every other row unions its child into its parent. The component root of
// a point is therefore the nearest selected cluster above it (or the root
// cluster, which is noise).
func assignLabels(rows []condRow, n int, clusterIDs []int, labelOf map[int]int, allowSingle bool, epsilon float64) []int {
	uf := newUF(n)
	minParent := n
	maxParent := 0
	for _, r := range rows {
		if r.parent < minParent {
			minParent = r.parent
		}
		if r.parent > maxParent {
			maxParent = r.parent
		}
		if r.child > maxParent {
			maxParent = r.child
		}
	}
	uf.parent = make([]int, maxParent+1)
	for i := range uf.parent {
		uf.parent[i] = i
	}
	isCluster := make(map[int]bool, len(clusterIDs))
	for _, id := range clusterIDs {
		isCluster[id] = true
	}
	for _, r := range rows {
		if isCluster[r.child] {
			continue
		}
		// Parent-first union: the representative is the topmost ancestor, so
		// the point lookup does not depend on union-by-rank tie-breaks.
		uf.parent[uf.find(r.child)] = uf.find(r.parent)
	}

	childLambda := make([]float64, n)
	parentMax := make([]float64, maxParent+1)
	for _, r := range rows {
		if r.child < n {
			childLambda[r.child] = r.lambda
		}
		if r.lambda > parentMax[r.parent] {
			parentMax[r.parent] = r.lambda
		}
	}

	labels := make([]int, n)
	single := len(clusterIDs) == 1
	for p := 0; p < n; p++ {
		c := uf.find(p)
		switch {
		case c < n:
			labels[p] = -1
		case c == minParent:
			ok := false
			if single && allowSingle && isCluster[c] {
				switch {
				case epsilon != 0:
					ok = childLambda[p] >= 1/epsilon
				default:
					ok = childLambda[p] >= parentMax[c]
				}
			}
			if ok {
				labels[p] = labelOf[c]
			} else {
				labels[p] = -1
			}
		default:
			labels[p] = labelOf[c]
		}
	}
	return labels
}

func probabilities(rows []condRow, n int, labels []int, labelOf map[int]int, deaths []float64) []float64 {
	reverse := make(map[int]int, len(labelOf))
	for id, l := range labelOf {
		reverse[l] = id
	}
	out := make([]float64, n)
	for _, r := range rows {
		if r.child >= n {
			continue
		}
		label := labels[r.child]
		if label < 0 {
			continue
		}
		cluster, ok := reverse[label]
		if !ok || cluster >= len(deaths) {
			continue
		}
		maxLambda := deaths[cluster]
		if maxLambda == 0 || math.IsInf(r.lambda, 0) {
			out[r.child] = 1
			continue
		}
		if r.lambda < maxLambda {
			out[r.child] = r.lambda / maxLambda
		} else {
			out[r.child] = 1
		}
	}
	return out
}

// outlierScores computes the GLOSH score: how far below its cluster's densest
// level a point sits.
func outlierScores(rows []condRow, n int, maxParent int) []float64 {
	deaths := maxLambdas(rows, maxParent)
	for i := len(rows) - 1; i >= 0; i-- {
		if deaths[rows[i].child] > deaths[rows[i].parent] {
			deaths[rows[i].parent] = deaths[rows[i].child]
		}
	}
	out := make([]float64, n)
	for _, r := range rows {
		if r.child >= n {
			continue
		}
		if r.parent >= len(deaths) {
			continue
		}
		maxLambda := deaths[r.parent]
		if maxLambda == 0 || math.IsInf(r.lambda, 0) {
			continue
		}
		out[r.child] = (maxLambda - r.lambda) / maxLambda
	}
	return out
}

func siftUpMax(h []float64, i int) {
	for i > 0 {
		p := (i - 1) / 2
		if h[p] >= h[i] {
			return
		}
		h[p], h[i] = h[i], h[p]
		i = p
	}
}

func siftDownMax(h []float64, i int) {
	for {
		l, r := 2*i+1, 2*i+2
		largest := i
		if l < len(h) && h[l] > h[largest] {
			largest = l
		}
		if r < len(h) && h[r] > h[largest] {
			largest = r
		}
		if largest == i {
			return
		}
		h[i], h[largest] = h[largest], h[i]
		i = largest
	}
}
