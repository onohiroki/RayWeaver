package seedgpu

import (
	"testing"

	"github.com/gogpu/gputypes"
)

// TestAdapterRank pins the hybrid-GPU rule: a discrete adapter beats an
// integrated one, and the software backend is never ranked as hardware.
func TestAdapterRank(t *testing.T) {
	order := []gputypes.DeviceType{
		gputypes.DeviceTypeDiscreteGPU,
		gputypes.DeviceTypeIntegratedGPU,
		gputypes.DeviceTypeOther,
		gputypes.DeviceTypeCPU,
	}
	for i := 0; i+1 < len(order); i++ {
		if adapterRank(order[i]) <= adapterRank(order[i+1]) {
			t.Fatalf("rank(%v) = %d must exceed rank(%v) = %d",
				order[i], adapterRank(order[i]), order[i+1], adapterRank(order[i+1]))
		}
	}
}

// TestAdapterMatches pins the --gpu-adapter syntax: an index or a substring of
// the name or vendor, case-insensitive.
func TestAdapterMatches(t *testing.T) {
	info := gputypes.AdapterInfo{Name: "NVIDIA GeForce RTX 4060", Vendor: "NVIDIA"}
	cases := []struct {
		choice string
		index  int
		want   bool
	}{
		{"0", 0, true},
		{"1", 0, false},
		{"nvidia", 3, true},
		{"rtx 4060", 1, true},
		{"geforce", 1, true},
		{"amd", 1, false},
	}
	for _, c := range cases {
		if got := adapterMatches(c.choice, c.index, info); got != c.want {
			t.Errorf("adapterMatches(%q, %d) = %v, want %v", c.choice, c.index, got, c.want)
		}
	}
}

// TestListReportsAdapters checks the enumeration the picker works from. It
// skips on a machine with no WebGPU backend at all.
func TestListReportsAdapters(t *testing.T) {
	adapters, err := List()
	if err != nil {
		t.Skipf("no WebGPU instance: %v", err)
	}
	if len(adapters) == 0 {
		t.Skip("no adapters enumerated")
	}
	for _, a := range adapters {
		if a.Name == "" || a.Backend == "" {
			t.Fatalf("adapter %d has no name/backend: %+v", a.Index, a)
		}
		if a.Software && a.Type != "cpu" {
			t.Fatalf("software adapter %d reports type %q", a.Index, a.Type)
		}
	}
}
