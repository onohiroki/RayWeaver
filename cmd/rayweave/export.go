package main

import (
	"flag"
	"os"

	"github.com/onohiroki/rayweaver/internal/clispec"
	"github.com/onohiroki/rayweaver/internal/exporter"
	"github.com/onohiroki/rayweaver/internal/types"
)

// runExport renders a pipeline YAML document back out as a native lens file
// for another optical design tool: ZEMAX ZMX, CODE V SEQ, OSLO LEN,
// Optiland JSON, RayOptics ROA or a Ruby macro script.
//
// Foreign-format output is exempt from the CLI/YAML precedence rules (like
// `import`): every flag is a pure output setting and nothing is written back
// into the (text) output.
//
// Config selection: ZEMAX and CODE V export every config by default (as ZEMAX
// multi-config / CODE V zoom positions); OSLO and RayOptics export config 0,
// Optiland writes every config as MultiConfiguration. --config
// forces a single config in every case.
//
// Output: with -o/--output FILE the foreign format is written to FILE and the
// input YAML is passed through to stdout unchanged (like `plot -o`), so the
// pipeline keeps flowing; without it the foreign format goes to stdout.
func runExport(data []byte) {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	opts := clispec.Bind(clispec.Export, fs)
	if err := opts.Parse(os.Args[2:]); err != nil {
		errExitf("Error: %v", err)
	}
	configFlag := opts.String("config")
	ndVD := opts.Bool("nd-vd")
	outPath := opts.String("output")

	// The format is the explicit --format flag, else the -o file extension
	// (.zmx / .seq / .len), like plot inferring SVG/PNG from the extension.
	formatName := resolveExportFormat(opts.String("format"), outPath)
	if formatName == "" {
		errExitf("Error: --format is required (zemax|codev|oslo|optiland|rayoptics|ruby), or give -o FILE with a .zmx/.seq/.len/.opt/.roa/.rb extension")
	}

	input := parseYAML[types.Input](data)
	gc, _ := loadCatalogs(&input, opts.String("glass-dir"))
	warn := func(format string, args ...any) {
		errOut(format, args...)
	}

	configs := configIndicesForExport(&input, formatName, &configFlag)
	if configFlag == "" && len(input.Configs) > 1 &&
		(formatName == "oslo" || formatName == "rayoptics") {
		label := formatName
		if formatName == "rayoptics" {
			label = "RayOptics"
		} else {
			label = "OSLO"
		}
		errOut("Warning: %s export supports one config; exporting config %q and dropping %d other config(s) (use --config to select one)",
			label, input.Configs[0].ID, len(input.Configs)-1)
	}

	var out []byte
	var err error
	switch formatName {
	case "zemax":
		out, err = exporter.WriteZemax(&input, configs, gc, warn)
	case "codev":
		out, err = exporter.WriteCodeV(&input, configs, gc, warn, ndVD)
	case "oslo":
		idx := 0
		if len(configs) > 0 {
			idx = configs[0]
		}
		out, err = exporter.WriteOslo(&input, idx, gc, warn)
	case "optiland":
		out, err = exporter.WriteOptiland(&input, configs, gc, warn)
	case "rayoptics":
		idx := 0
		if len(configs) > 0 {
			idx = configs[0]
		}
		out, err = exporter.WriteRayOptics(&input, idx, gc, warn)
	case "ruby":
		out, err = exporter.WriteRuby(data, configs)
	default:
		errExitf("Error: unknown format %q", formatName)
	}
	if err != nil {
		errExitf("Error: export failed: %v", err)
	}
	exportOutput(outPath, out, data)
}

// resolveExportFormat returns the effective export format: the explicit
// --format flag, else the format inferred from the -o output file extension
// (.zmx/.seq/.len/.opt/.roa). It returns "" when neither determines one.
func resolveExportFormat(format, outPath string) string {
	if format != "" {
		return format
	}
	return exporter.FormatFromExt(outPath)
}

// exportOutput writes the exported foreign format. With outPath the format is
// written to the file and the input data (the pipeline YAML) is passed through
// to stdout unchanged (plot -o semantics); without it the foreign format goes
// to stdout.
func exportOutput(outPath string, foreign, data []byte) {
	if outPath == "" {
		os.Stdout.Write(foreign)
		return
	}
	if err := os.WriteFile(outPath, foreign, 0644); err != nil {
		errExitf("Error writing %s: %v", outPath, err)
	}
	os.Stdout.Write(data)
}

// configIndicesForExport resolves the configs to write: with --config a single
// config; otherwise ZEMAX/CODE V/Optiland take every config, OSLO/RayOptics
// the first.
func configIndicesForExport(input *types.Input, format string, configFlag *string) []int {
	if configFlag != nil && *configFlag != "" {
		idx, msg := resolveConfig(input.Configs, *configFlag)
		if idx < 0 {
			errExitf("Error: %s", msg)
		}
		return []int{idx}
	}
	if format == "oslo" || format == "rayoptics" {
		if len(input.Configs) == 0 {
			errExitf("Error: no configs to export")
		}
		return []int{0}
	}
	var configs []int
	for i := range input.Configs {
		configs = append(configs, i)
	}
	if len(configs) == 0 {
		if format == "ruby" {
			// A Ruby macro can rebuild a config-less document too (for example
			// a coating or mirror demo), so do not require configs here.
			return nil
		}
		errExitf("Error: no configs to export")
	}
	return configs
}
