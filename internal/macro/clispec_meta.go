package macro

import (
	"encoding/json"

	"github.com/onohiroki/rayweaver/internal/clispec"
)

type cliFlagMeta struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Short  string `json:"short,omitempty"`
	Alias  string `json:"alias,omitempty"`
	Repeat bool   `json:"repeat,omitempty"`
}

type cliSpecMeta struct {
	Flags map[string]cliFlagMeta `json:"flags"`
}

func cliKindName(k clispec.Kind) string {
	switch k {
	case clispec.Bool:
		return "bool"
	case clispec.Int:
		return "int"
	case clispec.Float:
		return "float"
	case clispec.String:
		return "string"
	case clispec.FloatList:
		return "float_list"
	case clispec.IntList:
		return "int_list"
	case clispec.StringList:
		return "string_list"
	case clispec.BoolString:
		return "bool_string"
	default:
		return "string"
	}
}

func cliMetaCommandKeys(spec *clispec.Spec) []string {
	switch spec.Command {
	case "seed":
		return []string{"seed", "seed run"}
	case "seed-sweep":
		return []string{"seed sweep"}
	case "seed-select":
		return []string{"seed select"}
	case "seed-merge":
		return []string{"seed merge"}
	case "trace":
		return []string{"trace", "trace single"}
	case "stop":
		return []string{"stop", "stop insert", "stop remove"}
	default:
		return []string{spec.Command}
	}
}

var cliSpecJSONCache string

// cliSpecJSON returns the macro keyword conversion table derived from
// internal/clispec so a new CLI flag cannot drift from the Ruby prelude.
func cliSpecJSON() string {
	if cliSpecJSONCache != "" {
		return cliSpecJSONCache
	}
	out := map[string]cliSpecMeta{}
	addSpec := func(key string, spec *clispec.Spec) {
		flags := map[string]cliFlagMeta{}
		for i := range spec.Flags {
			f := &spec.Flags[i]
			meta := cliFlagMeta{
				Name:   f.Name,
				Kind:   cliKindName(f.Kind),
				Short:  f.Short,
				Alias:  f.Alias,
				Repeat: f.Repeat,
			}
			flags[f.Name] = meta
			if f.Short != "" {
				flags[f.Short] = meta
			}
			if f.Alias != "" {
				flags[f.Alias] = meta
			}
		}
		out[key] = cliSpecMeta{Flags: flags}
	}
	for _, spec := range clispec.All {
		for _, key := range cliMetaCommandKeys(spec) {
			addSpec(key, spec)
		}
	}
	// escape/pso extract are CLI subcommands with a manually parsed --index
	// flag (not present in clispec.All).
	extract := cliSpecMeta{Flags: map[string]cliFlagMeta{
		"index": {Name: "index", Kind: "int"},
	}}
	out["escape extract"] = extract
	out["pso extract"] = extract
	data, _ := json.Marshal(out)
	cliSpecJSONCache = string(data)
	return cliSpecJSONCache
}
