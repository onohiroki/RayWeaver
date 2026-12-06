package seedgpu

import (
	"runtime"
	"sync"
	"time"
)

// The DLS Jacobian evaluates its columns concurrently (parallelColumns in
// internal/dls), and escape runs one optimizer per worker, so at any instant
// several independent merit evaluations want a grid batch. A dispatch of one
// batch costs a fixed Metal submission plus a blocking read-back (about
// 250-480 us on an M4), which is more than a 128-ray CPU grid; paying it per
// batch is why the device was slower than the CPU even with caching.
//
// The scheduler collects the requests that are in flight at the same moment and
// traces them as one batch. Requests that arrive while a dispatch is running
// queue for the next one, so a steady stream of evaluations is batched without
// an artificial barrier. A short grace window lets the first burst of a sweep
// gather before the first dispatch.
const (
	// meritCoalesceWindow is how long the first request of a batch waits for
	// siblings. A sweep's goroutines submit within microseconds of each other;
	// 50 us is long enough to collect them and short next to a dispatch.
	meritCoalesceWindow = 50 * time.Microsecond
	// meritQueueDepth bounds the in-flight requests. A batch never exceeds it.
	meritQueueDepth = 4096
)

type meritScheduler struct {
	dev    *Device
	ch     chan *meritRequest
	target int
}

type meritRequest struct {
	systems   []MeritSystem
	skipAp    bool
	skipAuto  bool
	skipGlass bool
	done      chan struct{}
	res       [][]MeritResult
	err       error
}

var meritSchedCache sync.Map // *wgpu.Device -> *meritScheduler

func (d *Device) meritScheduler() *meritScheduler {
	if v, ok := meritSchedCache.Load(d.device); ok {
		s := v.(*meritScheduler)
		if s.dev.device == d.device {
			return s
		}
	}
	s := &meritScheduler{
		dev:    d,
		ch:     make(chan *meritRequest, meritQueueDepth),
		target: coalesceTarget(),
	}
	actual, loaded := meritSchedCache.LoadOrStore(d.device, s)
	if loaded {
		return actual.(*meritScheduler)
	}
	go s.run()
	return s
}

func coalesceTarget() int {
	n := runtime.GOMAXPROCS(0)
	if n < 2 {
		n = 2
	}
	if n > 16 {
		n = 16
	}
	return n
}

func (s *meritScheduler) submit(req *meritRequest) {
	req.done = make(chan struct{})
	s.ch <- req
	<-req.done
}

// run is the single dispatch goroutine. It batches a burst, dispatches it, and
// repeats; requests that arrive during a dispatch are picked up by the next
// iteration.
func (s *meritScheduler) run() {
	for first := range s.ch {
		batch := []*meritRequest{first}
		if len(batch) < s.target {
			timer := time.NewTimer(meritCoalesceWindow)
		collect:
			for len(batch) < s.target {
				select {
				case r := <-s.ch:
					batch = append(batch, r)
				case <-timer.C:
					break collect
				}
			}
			timer.Stop()
		}
	drain:
		for len(batch) < meritQueueDepth {
			select {
			case r := <-s.ch:
				batch = append(batch, r)
			default:
				break drain
			}
		}
		s.dispatch(batch)
	}
}

// dispatch groups the batch by prescription shape and kernel flags, flattens
// each group into one system slice, and traces it in one dispatch.
func (s *meritScheduler) dispatch(batch []*meritRequest) {
	type groupKey struct {
		nSurf int
		ap    bool
		auto  bool
		glass bool
	}
	groups := make(map[groupKey][]*meritRequest, 4)
	var order []groupKey
	for _, r := range batch {
		k := groupKey{len(r.systems[0].Surfaces), r.skipAp, r.skipAuto, r.skipGlass}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], r)
	}
	for _, k := range order {
		g := groups[k]
		flat := make([]MeritSystem, 0, 8)
		offsets := make([]int, len(g)+1)
		for i, r := range g {
			offsets[i] = len(flat)
			flat = append(flat, r.systems...)
		}
		offsets[len(g)] = len(flat)
		res, err := s.dev.traceMeritBatchDirect(flat, k.ap, k.auto, k.glass)
		if err != nil {
			for _, r := range g {
				r.err = err
				close(r.done)
			}
			continue
		}
		for i, r := range g {
			r.res = res[offsets[i]:offsets[i+1]]
			close(r.done)
		}
	}
}
