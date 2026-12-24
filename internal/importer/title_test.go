package importer

import (
	"os"
	"strings"
	"testing"
)

func TestSourceTitleExtraction(t *testing.T) {
	data, err := os.ReadFile("testdata/optiland-surface-types.json")
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Replace(string(data), `"name": null`, `"name": "Optiland sample title"`, 1)
	res, err := ParseOptiland(doc)
	if err != nil {
		t.Fatal(err)
	}
	if res.Title != "Optiland sample title" {
		t.Errorf("Optiland title = %q", res.Title)
	}

	ro, err := os.ReadFile("testdata/rayoptics-folded.roa")
	if err != nil {
		t.Fatal(err)
	}
	rr, err := ParseRayOptics(string(ro))
	if err != nil {
		t.Fatal(err)
	}
	if rr.Title == "" {
		t.Error("RayOptics fixture title was not read")
	}

	zr, err := ParseZemax("NAME \"Zemax sample\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if zr.Title != "Zemax sample" {
		t.Errorf("Zemax title = %q", zr.Title)
	}

	cv, err := ParseCodeV("LEN NEW \"Code V sample\" 1.0 3\n")
	if err != nil {
		t.Fatal(err)
	}
	if cv.Title != "Code V sample" {
		t.Errorf("CODE V title = %q", cv.Title)
	}
}
