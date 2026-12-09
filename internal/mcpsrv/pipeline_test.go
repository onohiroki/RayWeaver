package mcpsrv

import (
	"reflect"
	"testing"
)

// TestStageArgsKeepsStopActionFirst pins the argv order for a stop stage: the
// CLI requires the action as the first argument, so the shared flags must come
// after it ("rayweave stop insert --glass-dir D" parses; "rayweave stop
// --glass-dir D insert" errors).
func TestStageArgsKeepsStopActionFirst(t *testing.T) {
	s := &server{cfg: Config{GlassDir: "/glass"}}
	cases := []struct {
		name string
		st   pipelineStage
		want []string
	}{
		{
			name: "stop remove",
			st:   pipelineStage{Command: "stop", Args: []string{"remove", "--dry-run"}},
			want: []string{"remove", "--glass-dir", "/glass", "--dry-run"},
		},
		{
			name: "stop insert",
			st:   pipelineStage{Command: "stop", Args: []string{"insert"}},
			want: []string{"insert", "--glass-dir", "/glass"},
		},
		{
			name: "stop without an action",
			st:   pipelineStage{Command: "stop"},
			want: []string{"--glass-dir", "/glass"},
		},
		{
			name: "other stage",
			st:   pipelineStage{Command: "chief", Args: []string{"--marginal-rays"}},
			want: []string{"--glass-dir", "/glass", "--marginal-rays"},
		},
	}
	for _, tc := range cases {
		if got := s.stageArgs(tc.st); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: stageArgs = %v, want %v", tc.name, got, tc.want)
		}
	}
}
