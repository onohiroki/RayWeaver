package yamlstream

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/onohiroki/rayweaver/internal/types"
)

func sampleOutput() types.Output {
	ix, iy := 1.25, -2.5
	return types.Output{
		Input: types.Input{
			Metadata: &types.Metadata{Tool: types.ToolInfo{Name: "RayWeaver", URL: "https://example.test", SchemaVersion: 1}},
			Configs: []types.Config{{
				ID:   "0",
				Name: "test",
				Surfaces: []types.Surface{{
					ID: 1, Type: types.Sphere, Thickness: 2.5,
					Material: types.Material{Key: "BK7"},
				}},
				ChiefRays: []types.ChiefRayResult{{
					FieldAngle:  0,
					ChiefRay:    types.Ray{Wavelength: 0.00058756},
					ImageHeight: types.Vec3{Y: 1},
					GridPoints:  []types.GridPoint{{PupilX: 0.1, PupilY: 0.2, ImageX: &ix, ImageY: &iy, Intensity: 1, OPL: 4.5}},
				}},
			}},
		},
		ChiefRays: []types.ChiefRayResult{{
			FieldAngle:  16,
			ChiefRay:    types.Ray{Wavelength: 0.00058756, Path: []int{0, 1}},
			ImageHeight: types.Vec3{X: 0, Y: 2, Z: 0},
			GridPoints: []types.GridPoint{
				{PupilX: -0.1, PupilY: 0.2, Intensity: 0, ErrorCode: "aperture_stop", ErrorSurface: 5},
				{PupilX: 0.1, PupilY: -0.2, ImageX: &ix, ImageY: &iy, Intensity: 0.75, OPL: 12.5},
			},
			SpotStats: &types.SpotStats{Centroid: types.Vec3{Y: 2}, RMS_X: 0.1, RMS_Y: 0.2, RMS_R: 0.22},
		}},
		AnalysisResults: []types.AnalysisResult{{
			ID: "spot", Kind: "spot", Spot: &types.SpotResult{
				ReferenceWavelength: 0.00058756,
				WeightsSpecified:    true,
				Fields: []types.SpotFieldResult{{
					FieldIndex:    1,
					FieldAngle:    16,
					ImageHeight:   types.Vec3{Y: 2},
					ParaxialImage: types.Vec3{Y: 2.1},
					Wavelengths: []types.SpotWavelengthResult{{
						Value:     0.00058756,
						Label:     "d",
						Weight:    1,
						SpotStats: types.SpotStats{Centroid: types.Vec3{Y: 2}, RMS_R: 0.22},
						Points:    []types.SpotPoint{{X: 0.1, Y: 2.1}, {X: -0.2, Y: 1.9}},
					}},
				}},
			}}},
	}
}

func TestEncodeSemanticallyMatchesYAML(t *testing.T) {
	doc := sampleOutput()
	wantBytes, err := yaml.Marshal(&doc)
	if err != nil {
		t.Fatal(err)
	}
	var want types.Output
	if err := yaml.Unmarshal(wantBytes, &want); err != nil {
		t.Fatalf("unmarshal yaml.Marshal output: %v\n%s", err, wantBytes)
	}

	gotBytes, err := Marshal(&doc)
	if err != nil {
		t.Fatal(err)
	}
	var got types.Output
	if err := yaml.Unmarshal(gotBytes, &got); err != nil {
		t.Fatalf("unmarshal yamlstream output: %v\n%s", err, gotBytes)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round-trip mismatch\n got: %+v\nwant: %+v\n--- yamlstream ---\n%s", got, want, gotBytes)
	}
	if !bytes.Contains(gotBytes, []byte(`- x: 0.1`)) || !bytes.Contains(gotBytes, []byte(`"y": 2.1`)) {
		t.Errorf("spot point block not streamed:\n%s", gotBytes)
	}
	if !bytes.Contains(gotBytes, []byte("error_code: aperture_stop")) {
		t.Errorf("grid point error code missing:\n%s", gotBytes)
	}
}

func TestEncodeFallbackMatchesYAML(t *testing.T) {
	v := map[string]any{"alpha": []int{1, 2, 3}, "beta": map[string]string{"k": "v"}}
	want, err := yaml.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	if err := Encode(&got, v); err != nil {
		t.Fatal(err)
	}
	if got.String() != string(want) {
		t.Errorf("fallback changed output:\n got: %q\nwant: %q", got.String(), want)
	}
}

func TestEncodeEmptyPointSlices(t *testing.T) {
	doc := types.Output{
		ChiefRays: []types.ChiefRayResult{{FieldAngle: 0}},
		AnalysisResults: []types.AnalysisResult{{
			ID: "spot", Kind: "spot", Spot: &types.SpotResult{
				ReferenceWavelength: 0.00058756,
				Fields:              []types.SpotFieldResult{},
			},
		}},
	}
	out, err := Marshal(&doc)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "grid_points") {
		t.Errorf("empty grid_points should be omitted:\n%s", out)
	}
	if !strings.Contains(string(out), "fields: []") {
		t.Errorf("empty non-omitempty fields should be []:\n%s", out)
	}
	var parsed types.Output
	if err := yaml.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
}

func TestEncodeFloatArrays(t *testing.T) {
	type floatDoc struct {
		Values []float64 `yaml:"values"`
		Empty  []float64 `yaml:"empty,omitempty"`
	}
	doc := floatDoc{Values: []float64{0, 1.5, -2.25, 1e-12, 3.2e20}}
	out, err := MarshalWithOptions(&doc, Options{StreamFloatSlices: true})
	if err != nil {
		t.Fatal(err)
	}
	wantBytes, err := yaml.Marshal(&doc)
	if err != nil {
		t.Fatal(err)
	}
	var got, want floatDoc
	if err := yaml.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal streamed: %v\n%s", err, out)
	}
	if err := yaml.Unmarshal(wantBytes, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("float slice round-trip mismatch: got %+v want %+v", got, want)
	}
	if !bytes.Contains(out, []byte("- -2.25")) {
		t.Errorf("float array not streamed:\n%s", out)
	}
}

func TestEncodeGridPointOptionalFields(t *testing.T) {
	doc := types.Output{ChiefRays: []types.ChiefRayResult{{
		GridPoints: []types.GridPoint{
			{PupilX: 1, PupilY: 2, Intensity: 0, ErrorCode: "missed_surface", ErrorSurface: 3},
			{PupilX: 3, PupilY: 4, Intensity: 1, OPL: 5},
		},
	}}}
	out, err := Marshal(&doc)
	if err != nil {
		t.Fatal(err)
	}
	var parsed types.Output
	if err := yaml.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	want := types.Output{ChiefRays: []types.ChiefRayResult{{GridPoints: doc.ChiefRays[0].GridPoints}}}
	if !reflect.DeepEqual(parsed.ChiefRays[0].GridPoints, want.ChiefRays[0].GridPoints) {
		t.Errorf("grid points mismatch:\n got: %+v\nwant: %+v", parsed.ChiefRays[0].GridPoints, want.ChiefRays[0].GridPoints)
	}
}
