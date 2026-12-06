package types

import (
	"strings"
	"testing"
)

func pos(v float64) *PupilConfig {
	return &PupilConfig{Mode: PupilModeEntrancePupilPosition, AxialPosition: &v}
}

func stopPupil() *PupilConfig {
	return &PupilConfig{Mode: PupilModeApertureStop, StopSurface: 3}
}

func TestValidateInputAcceptsTheNewPupilShapes(t *testing.T) {
	cases := []*Input{
		{Chief: &ChiefInput{Pupil: stopPupil(), Aperture: &ApertureConfig{EntrancePupilDiameter: 10}}},
		{Chief: &ChiefInput{Pupil: stopPupil(), Aperture: &ApertureConfig{FNumber: 4}}},
		{Chief: &ChiefInput{Pupil: stopPupil(), Aperture: &ApertureConfig{NumericalAperture: 0.2}}},
		{Chief: &ChiefInput{Pupil: pos(12), Aperture: &ApertureConfig{EntrancePupilDiameter: 8}}},
		{Chief: &ChiefInput{}},
		{
			Chief:   &ChiefInput{Pupil: stopPupil()},
			Configs: []Config{{ID: "wide", Aperture: &ApertureConfig{FNumber: 2.8}}},
		},
	}
	for i, in := range cases {
		if err := ValidateInput(in); err != nil {
			t.Errorf("case %d: %v", i, err)
		}
	}
}

func TestValidateInputRejectsMalformedPupils(t *testing.T) {
	zero := 0.0
	cases := []struct {
		name string
		in   *Input
		want string
	}{
		{"missing mode", &Input{Chief: &ChiefInput{Pupil: &PupilConfig{StopSurface: 1}}}, "mode is required"},
		{"stop without surface", &Input{Chief: &ChiefInput{Pupil: &PupilConfig{Mode: PupilModeApertureStop}}}, "stop_surface is missing"},
		{"stop with position", &Input{Chief: &ChiefInput{Pupil: &PupilConfig{Mode: PupilModeApertureStop, StopSurface: 1, AxialPosition: &zero}}}, "axial_position is only for"},
		{"position without axis", &Input{Chief: &ChiefInput{Pupil: &PupilConfig{Mode: PupilModeEntrancePupilPosition}}}, "axial_position is missing"},
		{"position with stop", &Input{Chief: &ChiefInput{Pupil: &PupilConfig{Mode: PupilModeEntrancePupilPosition, AxialPosition: &zero, StopSurface: 1}}}, "stop_surface is only for"},
		{"old mode", &Input{Chief: &ChiefInput{Pupil: &PupilConfig{Mode: "virtual_entrance_pupil", AxialPosition: &zero}}}, "was renamed"},
		{"two units", &Input{Chief: &ChiefInput{Aperture: &ApertureConfig{FNumber: 4, EntrancePupilDiameter: 10}}}, "exactly one"},
		{"zero units", &Input{Chief: &ChiefInput{Aperture: &ApertureConfig{}}}, "exactly one"},
		{"old stop key", &Input{Chief: &ChiefInput{LegacyStopSurface: 4}}, "chief.stop_surface was removed"},
		{"old chief pupil_model", &Input{Chief: &ChiefInput{LegacyPupilModel: &LegacyPupilModelSpec{Mode: "virtual_entrance_pupil"}}}, "chief.pupil_model was removed"},
		{"old top-level pupil_model", &Input{LegacyPupilModel: &LegacyPupilModelSpec{}}, "top-level 'pupil_model' was removed"},
		{"old config pupil_model", &Input{Configs: []Config{{LegacyPupilModel: &LegacyPupilModelSpec{}}}}, "configs[0].pupil_model was removed"},
		{
			"position variable on a stop",
			&Input{
				Chief: &ChiefInput{Pupil: stopPupil()},
				Optimization: &OptimizationConfig{Variables: []OptimizationVariable{
					{Name: "epz", Target: VariableTarget{Type: "entrance_pupil", Param: "axial_position"}},
				}},
			},
			"needs chief.pupil or configs[].pupil with mode entrance_pupil_position",
		},
		{
			"old pupil_model variable",
			&Input{
				Chief: &ChiefInput{Pupil: pos(0)},
				Optimization: &OptimizationConfig{Variables: []OptimizationVariable{
					{Name: "vp", Target: VariableTarget{Type: "pupil_model", Param: "axial_position"}},
				}},
			},
			"targets the removed pupil_model",
		},
	}
	for _, tc := range cases {
		err := ValidateInput(tc.in)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want it to contain %q", tc.name, err, tc.want)
		}
	}
}

func TestEffectivePupilPrefersTheConfig(t *testing.T) {
	chief := &ChiefInput{Pupil: stopPupil()}
	cfg := &Config{Pupil: pos(9)}
	if got := cfg.EffectivePupil(chief); got == nil || got.AxialPosition == nil || *got.AxialPosition != 9 {
		t.Errorf("EffectivePupil = %+v, want the config's plane at 9", got)
	}
	plain := &Config{}
	if got := plain.EffectivePupil(chief); got != chief.Pupil {
		t.Errorf("EffectivePupil without a config override = %+v, want chief.pupil", got)
	}
}

func TestValidateInputAcceptsPerConfigPupils(t *testing.T) {
	in := &Input{
		Chief: &ChiefInput{
			Pupil:    &PupilConfig{Mode: PupilModeApertureStop, StopSurface: 1},
			Aperture: &ApertureConfig{FNumber: 4},
		},
		Configs: []Config{
			{ID: "wide", Pupil: pos(6)},
			{ID: "tele"},
			{ID: "macro", Pupil: &PupilConfig{Mode: PupilModeApertureStop, StopSurface: 2}},
		},
	}
	if err := ValidateInput(in); err != nil {
		t.Fatalf("ValidateInput: %v", err)
	}
}

func TestValidateInputRejectsMalformedConfigPupil(t *testing.T) {
	in := &Input{
		Configs: []Config{{ID: "wide", Pupil: &PupilConfig{StopSurface: 2}}},
	}
	err := ValidateInput(in)
	if err == nil || !strings.Contains(err.Error(), "configs[0].pupil.mode is required") {
		t.Fatalf("error = %v, want the config pupil mode error", err)
	}
}

func TestPositionVariableNeedsAStatedPositionAnywhere(t *testing.T) {
	opt := &OptimizationConfig{LocalVariables: []LocalVariableDef{
		{Name: "epz", Config: "wide", Target: VariableTarget{Type: "entrance_pupil", Param: "axial_position"}, Active: true},
	}}
	// Only the config states a plane: the variable is valid.
	in := &Input{
		Chief:        &ChiefInput{Pupil: &PupilConfig{Mode: PupilModeApertureStop, StopSurface: 1}},
		Configs:      []Config{{ID: "wide", Pupil: pos(6)}},
		Optimization: opt,
	}
	if err := ValidateInput(in); err != nil {
		t.Fatalf("ValidateInput: %v", err)
	}
	// With only aperture_stop pupils the variable has nothing to drive.
	in.Configs[0].Pupil = nil
	if err := ValidateInput(in); err == nil {
		t.Fatal("a position variable without any entrance_pupil_position must fail")
	}
}

func TestApertureUnit(t *testing.T) {
	if u, err := (&ApertureConfig{FNumber: 4}).Unit(); err != nil || u != "f_number" {
		t.Errorf("Unit = %q, %v", u, err)
	}
	if _, err := (&ApertureConfig{FNumber: -1}).Unit(); err == nil {
		t.Error("a negative F-number must be rejected")
	}
}
