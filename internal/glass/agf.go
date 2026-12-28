package glass

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/onohiroki/rayweaver/internal/types"
)

var knownManufacturers = []string{"HOYA", "HIKARI", "OHARA", "SUMITA", "SCHOTT", "CDGM"}

// DefaultManufacturerOrder is the default glass manufacturer search priority
// used when no explicit manufacturer_order is specified in the YAML or CLI.
var DefaultManufacturerOrder = []string{"SCHOTT", "OHARA", "HOYA", "CDGM", "HIKARI", "SUMITA"}

// Warnf reports a non-fatal warning to stderr. The cmd/rayweave binary
// overrides it (via errOut) so warnings are attributed to the active
// subcommand in a pipeline.
var Warnf = func(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}

func ParseAGF(data []byte, sourceName ...string) ([]types.Glass, error) {
	data = decodeAGFContent(data)
	text := normalizeLineEndings(string(data))

	lines := strings.Split(text, "\n")

	srcName := ""
	if len(sourceName) > 0 {
		srcName = sourceName[0]
	}
	manufacturer := detectManufacturer(lines, srcName)

	var glasses []types.Glass
	var current *types.Glass

	for _, line := range lines {
		line = strings.TrimSpace(line)

		if line == "" || strings.HasPrefix(line, "CC") || strings.HasPrefix(line, "CA") || strings.HasPrefix(line, "CU") {
			continue
		}

		if strings.HasPrefix(line, "CT") {
			continue
		}

		if strings.HasPrefix(line, "CD") {
			rest := strings.TrimSpace(line[2:])
			if current != nil && rest != "" {
				parts := strings.Fields(rest)
				for _, p := range parts {
					if v, err := strconv.ParseFloat(p, 64); err == nil {
						current.Coefficients = append(current.Coefficients, v)
					}
				}
				if len(current.Coefficients) > 0 && current.DispersionFormula == "" {
					current.DispersionFormula = types.Sellmeier1
				}
			}
			continue
		}

		if strings.HasPrefix(line, "ED") {
			continue
		}

		if strings.HasPrefix(line, "NM") {
			if current != nil {
				glasses = append(glasses, *current)
			}
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				name := fields[1]
				current = &types.Glass{
					Type:    types.GlassTypeCatalog,
					Key:     name,
					Name:    name,
					Aliases: []string{},
				}
				if len(fields) >= 3 {
					current.DispersionFormula = agfDispersionFormula(fields[2])
				}
				if len(fields) >= 6 {
					if nd, err := strconv.ParseFloat(fields[4], 64); err == nil {
						current.ND = nd
					}
				}
				if len(fields) >= 7 {
					if vd, err := strconv.ParseFloat(fields[5], 64); err == nil {
						current.VD = vd
					}
				}
			}
			continue
		}

		if strings.HasPrefix(line, "NAME") {
			if current != nil {
				glasses = append(glasses, *current)
			}
			name := strings.TrimSpace(line[4:])
			current = &types.Glass{
				Type:    types.GlassTypeCatalog,
				Key:     name,
				Name:    name,
				Aliases: []string{},
			}
			continue
		}

		if current == nil {
			continue
		}

		if strings.HasPrefix(line, "MANUFACTURER") {
			current.Manufacturer = strings.TrimSpace(line[12:])
			continue
		}
		if strings.HasPrefix(line, "MAN") {
			current.Manufacturer = strings.TrimSpace(line[3:])
			continue
		}

		if strings.HasPrefix(line, "ND") {
			val := strings.TrimSpace(line[2:])
			if v, err := strconv.ParseFloat(val, 64); err == nil {
				current.ND = v
			}
			continue
		}

		if strings.HasPrefix(line, "VD") {
			val := strings.TrimSpace(line[2:])
			if v, err := strconv.ParseFloat(val, 64); err == nil {
				current.VD = v
			}
			continue
		}

		if strings.HasPrefix(line, "CO") {
			parts := strings.Fields(line)
			for _, p := range parts {
				if v, err := strconv.ParseFloat(p, 64); err == nil {
					current.Coefficients = append(current.Coefficients, v)
				}
			}
			if len(current.Coefficients) > 0 && current.DispersionFormula == "" {
				current.DispersionFormula = types.Sellmeier1
			}
			continue
		}

		if strings.HasPrefix(line, "RANGE") {
			parts := strings.Fields(strings.TrimSpace(line[5:]))
			if len(parts) >= 2 {
				// AGF spectral range values are in µm; store in mm (the
				// internal wavelength unit).
				if v, err := strconv.ParseFloat(parts[0], 64); err == nil {
					current.WavelengthMin = v / 1000
				}
				if v, err := strconv.ParseFloat(parts[1], 64); err == nil {
					current.WavelengthMax = v / 1000
				}
			}
			continue
		}

		if strings.HasPrefix(line, "ALIAS") {
			alias := strings.TrimSpace(line[5:])
			if alias != "" {
				normalized := strings.ReplaceAll(alias, " ", "")
				current.Aliases = append(current.Aliases, normalized)
			}
			continue
		}
		if strings.HasPrefix(line, "GC") {
			alias := strings.TrimSpace(line[2:])
			if alias != "" {
				normalized := strings.ReplaceAll(alias, " ", "")
				current.Aliases = append(current.Aliases, normalized)
			}
			continue
		}
	}

	if current != nil {
		glasses = append(glasses, *current)
	}

	for i := range glasses {
		if glasses[i].Manufacturer == "" && manufacturer != "" {
			glasses[i].Manufacturer = manufacturer
		}
	}

	if err := bufio.NewScanner(strings.NewReader(text)).Err(); err != nil {
		return nil, fmt.Errorf("AGF scan error: %w", err)
	}

	return glasses, nil
}

func LoadAGFDir(dir string) ([]types.Glass, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("cannot read AGF directory %s: %w", dir, err)
	}
	var allGlasses []types.Glass
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := strings.ToLower(e.Name())
		if !strings.HasSuffix(name, ".agf") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			Warnf("Warning: cannot read AGF file %s: %v", path, err)
			continue
		}
		glasses, err := ParseAGF(data, filepath.Base(path))
		if err != nil {
			Warnf("Warning: cannot parse AGF file %s: %v", path, err)
			continue
		}
		allGlasses = append(allGlasses, glasses...)
	}
	return allGlasses, nil
}

// LoadAGFPath loads the AGF glasses at path. A directory loads every .agf file
// in it (LoadAGFDir); a single file is parsed directly, so a run can pin one
// manufacturer's catalog without copying it into a directory of its own.
func LoadAGFPath(path string) ([]types.Glass, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read AGF path %s: %w", path, err)
	}
	if info.IsDir() {
		return LoadAGFDir(path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read AGF file %s: %w", path, err)
	}
	glasses, err := ParseAGF(data, filepath.Base(path))
	if err != nil {
		return nil, fmt.Errorf("cannot parse AGF file %s: %w", path, err)
	}
	return glasses, nil
}

// ExtractAGFManufacturer reads a single AGF file and returns the manufacturer
// string detected from its content or filename. Returns "" when the
// manufacturer cannot be determined.
func ExtractAGFManufacturer(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	text := string(decodeAGFContent(data))
	lines := strings.Split(normalizeLineEndings(text), "\n")
	return detectManufacturer(lines, filepath.Base(path)), nil
}

// BuildManufacturerOrder returns the manufacturer names of the AGF catalogs at
// paths, in first-seen order. A path is a directory (every .agf file in it) or
// a single .agf file. Unknown manufacturers are skipped. The returned list is
// suitable for GlassCatalog.ManufacturerOrder.
func BuildManufacturerOrder(paths ...string) []string {
	var order []string
	seen := make(map[string]bool)
	add := func(mfr string) {
		if mfr == "" {
			return
		}
		upper := strings.ToUpper(mfr)
		if !seen[upper] {
			seen[upper] = true
			order = append(order, upper)
		}
	}
	for _, path := range paths {
		if path == "" {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			if mfr, err := ExtractAGFManufacturer(path); err == nil {
				add(mfr)
			}
			continue
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := strings.ToLower(e.Name())
			if !strings.HasSuffix(name, ".agf") {
				continue
			}
			mfr, err := ExtractAGFManufacturer(filepath.Join(path, e.Name()))
			if err != nil || mfr == "" {
				continue
			}
			add(mfr)
		}
	}
	return order
}

func detectManufacturer(lines []string, sourceName string) string {
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "CC") || strings.HasPrefix(trimmed, "CA") {
			upper := strings.ToUpper(trimmed)
			for _, km := range knownManufacturers {
				if strings.Contains(upper, km) {
					return km
				}
			}
		}
	}

	if sourceName != "" {
		upper := strings.ToUpper(sourceName)
		for _, km := range knownManufacturers {
			if strings.Contains(upper, km) {
				return km
			}
		}
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "CC") || strings.HasPrefix(trimmed, "CA") {
			rest := strings.TrimSpace(trimmed[2:])
			if rest != "" {
				tokens := strings.Fields(rest)
				if len(tokens) > 0 {
					return tokens[0]
				}
			}
		}
	}

	if sourceName != "" {
		base := strings.TrimSuffix(sourceName, filepath.Ext(sourceName))
		base = strings.TrimSuffix(base, ".AGF")
		base = strings.TrimSuffix(base, ".agf")
		tokens := strings.FieldsFunc(base, func(r rune) bool {
			return r == '_' || r == '-' || r == ' '
		})
		if len(tokens) > 0 {
			return strings.ToUpper(tokens[0])
		}
	}

	return ""
}

func decodeAGFContent(raw []byte) []byte {
	return types.DecodeBOM(raw)
}

func agfDispersionFormula(code string) types.DispersionFormula {
	switch code {
	case "1":
		return types.Schott
	case "2":
		return types.Sellmeier1
	case "12":
		return types.Extended2
	case "13":
		return types.Extended3
	default:
		return "_unknown"
	}
}

func normalizeLineEndings(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}
