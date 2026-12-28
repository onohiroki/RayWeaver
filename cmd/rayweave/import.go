package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"sort"

	"github.com/onohiroki/rayweaver/internal/chief"
	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/dls"
	"github.com/onohiroki/rayweaver/internal/glass"
	"github.com/onohiroki/rayweaver/internal/importer"
	"github.com/onohiroki/rayweaver/internal/paraxial"
	"github.com/onohiroki/rayweaver/internal/ray"
	"github.com/onohiroki/rayweaver/internal/surface"
	"github.com/onohiroki/rayweaver/internal/types"
)

func runImport(data []byte) {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	opts := clispec.Bind(clispec.Import, fs)
	if err := opts.Parse(os.Args[2:]); err != nil {
		errExitf("Error: %v", err)
	}
	format := opts.String("format")

	if format == "" {
		errExitf("Error: --format is required (zemax|oslo|codev|optiland|rayoptics)")
	}

	var result *importer.ParseResult
	var err error
	switch format {
	case "zemax":
		result, err = importer.ParseZemax(string(data))
	case "oslo":
		result, err = importer.ParseOslo(string(data))
	case "codev":
		result, err = importer.ParseCodeV(string(data))
	case "optiland":
		result, err = importer.ParseOptiland(string(data))
	case "rayoptics":
		result, err = importer.ParseRayOptics(string(data))
	default:
		errExitf("Error: unknown format %q", format)
	}
	if err != nil {
		errExitf("Error: parse error: %v", err)
	}
	if len(result.Surfaces) == 0 {
		errExitf("Error: no surfaces found in input")
	}
	for _, w := range result.Warnings {
		errOut("Warning: %s", w)
	}

	var mfrOrder []string
	glassDir := opts.String("glass-dir")
	glassFiles := opts.Strings("glass-file")
	if glassDir != "" || len(glassFiles) > 0 {
		var agfGlasses []types.Glass
		if glassDir != "" {
			glasses, err := glass.LoadAGFDir(glassDir)
			if err != nil {
				errExitf("Error loading AGF directory: %v", err)
			}
			agfGlasses = append(agfGlasses, glasses...)
		}
		for _, path := range glassFiles {
			glasses, err := glass.LoadAGFPath(path)
			if err != nil {
				errExitf("Error loading AGF file: %v", err)
			}
			agfGlasses = append(agfGlasses, glasses...)
		}
		mfrOrder = glass.BuildManufacturerOrder(append([]string{glassDir}, glassFiles...)...)
		if len(mfrOrder) == 0 {
			mfrOrder = glass.DefaultManufacturerOrder
		}
		result.GlassEntries = importer.EnhanceGlassEntriesFromAGFMfr(
			result.GlassEntries, agfGlasses, mfrOrder,
		)
	}

	lastID := result.Surfaces[len(result.Surfaces)-1].ID

	gc := glass.NewCatalog()
	for _, g := range result.GlassEntries {
		gc.Add(g)
	}

	// Apply OSLO auto-image-distance solve (WRSP Inf): replace the last
	// empty thickness with the paraxial back focal length.  The paraxial
	// analysis needs precomputed PhysicalZ values, so precompute first,
	// then apply the solve, and precompute again so the image-surface
	// PhysicalZ reflects the computed distance.
	surfaces := result.Surfaces
	surface.Precompute(surfaces)
	if format == "oslo" {
		wl := importedReferenceWavelength(result)
		importer.ApplyImageDistance(result, gc, wl)
		surfaces = result.Surfaces
	}
	surface.Precompute(surfaces)

	stopSurface := result.StopSurface
	if stopSurface <= 0 {
		stopSurface = surfaces[0].ID
	}
	stopReference := result.StopReference

	// Brightness: a file that states an F-number or an entrance-pupil diameter
	// is imported as that specification (chief.aperture), so the stop diameter
	// is re-solved for the imported EFL rather than frozen from a one-time
	// conversion. Files that carry per-surface apertures keep those instead.
	var importedAperture *types.ApertureConfig
	hasDiam := false
	for _, s := range surfaces {
		if s.Diameter > 0 {
			hasDiam = true
			break
		}
	}
	if !hasDiam {
		switch {
		case result.FNO > 0:
			wl := importedReferenceWavelength(result)
			pr := paraxial.Compute(types.System{Surfaces: surfaces}, wl, gc, 0, nil)
			if pr.FocalLength > 0 {
				epDiam := pr.FocalLength / result.FNO
				if !stopReference {
					for i := range surfaces {
						if surfaces[i].ID == stopSurface {
							surfaces[i].Diameter = epDiam
							break
						}
					}
				}
				importedAperture = &types.ApertureConfig{FNumber: result.FNO}
			}
		case result.EntrancePupilDiameter > 0:
			if !stopReference {
				for i := range surfaces {
					if surfaces[i].ID == stopSurface {
						surfaces[i].Diameter = result.EntrancePupilDiameter
						break
					}
				}
			}
			importedAperture = &types.ApertureConfig{EntrancePupilDiameter: result.EntrancePupilDiameter}
		case result.NumericalAperture > 0:
			wl := importedReferenceWavelength(result)
			pr := paraxial.Compute(types.System{Surfaces: surfaces}, wl, gc, 0, nil)
			if efl := math.Abs(pr.FocalLength); efl > 0 {
				epDiam := 2 * efl * result.NumericalAperture
				if !stopReference {
					for i := range surfaces {
						if surfaces[i].ID == stopSurface {
							surfaces[i].Diameter = epDiam
							break
						}
					}
				}
				importedAperture = &types.ApertureConfig{NumericalAperture: result.NumericalAperture}
			}
		}
	}

	if stopReference && importedAperture == nil {
		switch {
		case result.EntrancePupilDiameter > 0:
			importedAperture = &types.ApertureConfig{EntrancePupilDiameter: result.EntrancePupilDiameter}
		case result.FNO > 0:
			importedAperture = &types.ApertureConfig{FNumber: result.FNO}
		case result.NumericalAperture > 0:
			importedAperture = &types.ApertureConfig{NumericalAperture: result.NumericalAperture}
		}
	}

	configIdx := importer.ConfigIndexes(result)
	if len(configIdx) == 0 {
		configIdx = []int{0}
	} else {
		// The base (config 0) is always emitted alongside the override
		// configs. A config index of 1 duplicates the base in the external
		// 1-based numbering (ZEMAX config 1 / CODE V zoom position 1) and is
		// dropped so the config IDs stay unique.
		var extras []int
		for _, c := range configIdx {
			if c > 1 {
				extras = append(extras, c)
			}
		}
		configIdx = append([]int{0}, extras...)
	}

	// Per-config ray tracking: chief rays are resolved on the first config
	// (representative); every created config carries its own surfaces,
	// fields and wavelengths so downstream `chief`/`trace`/`optimize`
	// commands select a config with `--config`.
	var configs []types.Config
	for _, c := range configIdx {
		var cfgSurfaces []types.Surface
		if c == 0 {
			cfgSurfaces = surfaces
		} else {
			cfgSurfaces = append([]types.Surface(nil), importer.ConfigSurfaceSet(result, c)...)
		}
		cfgStop := stopSurface
		if c != 0 {
			if id := importer.StopSurfaceFor(result, c); id > 0 {
				cfgStop = id
			}
		}
		cfgAperture := importedAperture
		var cfgApertureOverride *types.ApertureConfig
		if c != 0 {
			if a := importer.ApertureFor(result, c); a != nil {
				cfgAperture = a
			}
			if cfgAperture != nil && !hasSurfaceDiameter(cfgSurfaces) && !stopReference {
				applyImportedApertureDiameter(cfgSurfaces, cfgStop, cfgAperture,
					referenceWavelengthFor(result, c), gc)
			}
			if !sameAperture(cfgAperture, importedAperture) {
				cfgApertureOverride = cfgAperture
			}
		}
		cfgLast := lastID
		if len(cfgSurfaces) > 0 {
			cfgLast = cfgSurfaces[len(cfgSurfaces)-1].ID
		}
		cfgID := opts.String("config-id")
		cfgName := opts.String("config-name")
		if c != 0 {
			cfgID = fmt.Sprintf("config%d", c)
			cfgName = fmt.Sprintf("Config%d", c)
		}
		configs = append(configs, types.Config{
			ID:          cfgID,
			Name:        cfgName,
			Weight:      1.0,
			Active:      true,
			Fields:      importer.ConfigFields(result, c),
			Wavelengths: importer.ConfigWavelengths(result, c),
			RayPaths: []types.RayPath{{
				ObjectSurface: 0,
				ImageSurface:  cfgLast,
				StopSurface:   cfgStop,
			}},
			Surfaces: cfgSurfaces,
			Aperture: cfgApertureOverride,
			Merit: &types.MeritFunction{
				Type: "spot_rms",
				Terms: []types.MeritTerm{{
					Kind:       "spot_rms",
					Field:      0,
					Wavelength: referenceWavelengthFor(result, c),
					Weight:     1.0,
				}},
			},
		})
	}

	output := types.Input{
		Metadata: newMetadata(),
		GlassCatalog: &types.GlassCatalog{
			Entries: result.GlassEntries,
		},
		System: types.System{},
		Optimization: &types.OptimizationConfig{
			Method:          "dls",
			MaxIter:         0,
			Tol:             1e-6,
			Epsilon:         1e-6,
			SharedVariables: []types.SharedVariable{},
			LocalVariables:  []types.LocalVariableDef{},
			Constraints:     []types.ConstraintOperand{},
		},
		Chief: &types.ChiefInput{
			ReferenceSurface: lastID,
			Pupil: &types.PupilConfig{
				Mode:          types.PupilModeApertureStop,
				StopSurface:   stopSurface,
				StopReference: stopReference,
			},
			Aperture:            importedAperture,
			NumRays:             128,
			ReferenceWavelength: importedReferenceWavelength(result),
			ChiefRayDefinition:  chiefRayDefinitionForImport(stopReference),
		},
		Configs: configs,
	}

	outputOut := types.Output{
		Input: output,
	}
	if opts.String("glass-dir") != "" {
		outputOut.GlassCatalog.Directory = opts.String("glass-dir")
	}
	if len(mfrOrder) > 0 {
		outputOut.GlassCatalog.ManufacturerOrder = mfrOrder
	}
	withOutputMetadata(&outputOut.Input, "import", subcmdArgs())
	if result.Title != "" {
		outputOut.Metadata.Title = result.Title
	}

	// Chief rays are computed on the representative (first) config.
	chiefSurfaces := configs[0].Surfaces
	chiefFields := make([]types.FieldDef, len(result.Fields))
	for i, f := range result.Fields {
		chiefFields[i] = types.FieldDef{
			Angle:           f.AngleDeg,
			ImageHeight:     f.ImageHeight,
			ImageHeightMode: f.ImageHeightMode,
			Height:          f.Height,
			ObjectZ:         f.ObjectZ,
			Direction:       f.Direction,
			Vignetting:      f.Vignetting,
		}
	}

	if !opts.Bool("no-chief") && len(result.Fields) > 0 {
		wavelength := importedReferenceWavelength(result)
		pol := types.NewCircularJones(true)

		var pt *types.PassThroughTarget
		var prepared *types.ResolvedPupil
		rayDefinition := ""
		if stopReference {
			p := prepareConfigPupil(&outputOut.Input, &outputOut.Configs[0], chiefFields, wavelength, gc)
			prepared = &p
			chiefSurfaces = outputOut.Configs[0].Surfaces
			rayDefinition = chief.RayDefinitionParaxialEntrancePupil
		} else {
			pt = &types.PassThroughTarget{
				Surface:    stopSurface,
				Coordinate: types.Vec3{},
			}
			surface.Precompute(chiefSurfaces)
		}

		selectedSys := types.System{Surfaces: chiefSurfaces, StopSurface: stopSurface}
		if prepared != nil {
			selectedSys.Pupil = prepared
		}

		chiefResults := chief.DetermineChiefRaysGridMode(
			selectedSys,
			chiefFields,
			lastID,
			128,
			gc,
			pol,
			wavelength,
			true,
			types.GridPolar,
			pt,
			nil,
			nil,
			prepared,
			0, 0,
			rayDefinition,
		)

		outputOut.ChiefRays = make([]types.ChiefRayResult, 0, len(chiefResults))
		rayList := make([]types.Ray, 0, len(chiefResults)*2)
		path := dls.BuildPath(chiefSurfaces)
		marginalEngine := ray.NewEngine(gc, nil)

		// A field whose declared image_height the imported system cannot form
		// would be imported at the closest reachable angle, i.e. as a chief ray
		// for a field the document does not ask for, so it is skipped (and
		// reported) rather than handed to the pipeline.
		warnFieldSkips("", chief.FieldSolutions(chiefResults))

		for fi, r := range chiefResults {
			if !r.FieldSolution.Resolved {
				continue
			}
			cr := types.ChiefRayResult{
				FieldAngle:    r.FieldAngle,
				ChiefRay:      r.ChiefRay,
				ImageHeight:   r.ImageHeight,
				EntrancePupil: r.EntrancePupil,
				SpotStats:     r.SpotStats,
			}
			if len(r.GridPoints) > 0 {
				cr.GridPoints = r.GridPoints
			}
			outputOut.ChiefRays = append(outputOut.ChiefRays, cr)

			rayList = append(rayList, chief.MarginalRays(fi, r, stopSurface, surfaces, marginalEngine, wavelength, path, pol)...)
		}

		outputOut.Rays = &types.RayInput{
			Polarization: pol,
			Rays:         rayList,
		}

		outputOut.Chief.ReferenceSurface = lastID
		outputOut.Chief.Pupil = &types.PupilConfig{
			Mode:          types.PupilModeApertureStop,
			StopSurface:   stopSurface,
			StopReference: stopReference,
		}
		outputOut.Chief.Aperture = importedAperture
		outputOut.Chief.NumRays = 128
		outputOut.Chief.Fields = chiefFields
		outputOut.Chief.PassThrough = pt
		outputOut.Chief.ChiefRayDefinition = chiefRayDefinitionForImport(stopReference)
	}

	writeYAML(&outputOut)
}

func chiefRayDefinitionForImport(stopReference bool) string {
	if stopReference {
		return chief.RayDefinitionParaxialEntrancePupil
	}
	return ""
}

func hasSurfaceDiameter(surfaces []types.Surface) bool {
	for i := range surfaces {
		if surfaces[i].Diameter > 0 {
			return true
		}
	}
	return false
}

// applyImportedApertureDiameter sizes a config's stop diameter from its
// aperture specification when that config brings no per-surface diameters.
func applyImportedApertureDiameter(surfaces []types.Surface, stopID int, a *types.ApertureConfig, wl float64, gc *glass.Catalog) {
	if a == nil || stopID <= 0 {
		return
	}
	ep := 0.0
	switch {
	case a.EntrancePupilDiameter > 0:
		ep = a.EntrancePupilDiameter
	case a.FNumber > 0:
		pr := paraxial.Compute(types.System{Surfaces: surfaces}, wl, gc, 0, nil)
		if pr.FocalLength > 0 {
			ep = pr.FocalLength / a.FNumber
		}
	case a.NumericalAperture > 0:
		pr := paraxial.Compute(types.System{Surfaces: surfaces}, wl, gc, 0, nil)
		if efl := math.Abs(pr.FocalLength); efl > 0 {
			ep = 2 * efl * a.NumericalAperture
		}
	}
	if ep <= 0 {
		return
	}
	for i := range surfaces {
		if surfaces[i].ID == stopID {
			surfaces[i].Diameter = ep
			return
		}
	}
}

func sameAperture(a, b *types.ApertureConfig) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.EntrancePupilDiameter == b.EntrancePupilDiameter &&
		a.FNumber == b.FNumber && a.NumericalAperture == b.NumericalAperture
}

// referenceWavelengthFor resolves the primary wavelength of a config,
// preferring its own primary entry when the format stores per-config tables.
func referenceWavelengthFor(result *importer.ParseResult, config int) float64 {
	idx := result.ReferenceWavelengthIdx
	if i, ok := result.ConfigReferenceWavelengthIdx[config]; ok {
		idx = i
	}
	waves := importer.ConfigWavelengths(result, config)
	if idx >= 0 && idx < len(waves) && waves[idx].Value > 0 {
		return waves[idx].Value
	}
	return importedReferenceWavelength(result)
}

func importedReferenceWavelength(result *importer.ParseResult) float64 {
	if result.ReferenceWavelengthIdx >= 0 && result.ReferenceWavelengthIdx < len(result.Wavelengths) {
		if value := result.Wavelengths[result.ReferenceWavelengthIdx].Value; value > 0 {
			return value
		}
	}
	pos := make([]float64, 0, len(result.Wavelengths))
	for _, w := range result.Wavelengths {
		if w.Value > 0 {
			pos = append(pos, w.Value)
		}
	}
	if len(pos) == 0 {
		return types.DefaultWavelength
	}
	sort.Float64s(pos)
	return pos[len(pos)/2]
}
