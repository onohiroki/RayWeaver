package escape

import (
	"testing"

	"github.com/onohiroki/rayweaver/internal/seedgpu"
)

// gpuSpy records the device the wrapper hands its inner model, so a test can
// check that the GPU is live only during the exploration phase.
type gpuSpy struct {
	twoWell
	calls int
	last  *seedgpu.Device
}

func (g *gpuSpy) SetGPUDevice(dev *seedgpu.Device) {
	g.calls++
	g.last = dev
}

func TestWrapperEmitsGPUOnlyDuringExploration(t *testing.T) {
	spy := &gpuSpy{}
	w := NewWrapper(spy, testParams())
	w.SetExplorationGPU(&seedgpu.Device{Kind: "metal"})

	w.SetPhase(PhaseEscape)
	if spy.calls != 1 || spy.last == nil {
		t.Fatalf("escape phase: calls=%d last=%v, want the GPU installed once", spy.calls, spy.last)
	}

	w.SetPhase(PhaseGlassSolve)
	if spy.last != nil {
		t.Fatalf("glass phase kept the GPU; it must drop to the CPU float64 path")
	}

	w.SetPhase(PhaseClean)
	if spy.last != nil {
		t.Fatalf("clean phase kept the GPU; it must drop to the CPU float64 path")
	}

	w.SetPhase(PhaseEscape)
	if spy.last == nil {
		t.Fatalf("returning to the escape phase did not restore the GPU")
	}
}

func TestWrapperWithoutExplorationGPUStaysCPU(t *testing.T) {
	spy := &gpuSpy{}
	w := NewWrapper(spy, testParams())
	w.SetPhase(PhaseEscape)
	if spy.calls != 0 || spy.last != nil {
		t.Fatalf("no exploration GPU set, but the wrapper called SetGPUDevice (%d calls)", spy.calls)
	}
}
