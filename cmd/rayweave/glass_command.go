package main

import (
	"fmt"
	"os"
)

// runGlassCommand dispatches the top-level glass family. It is deliberately
// separate from `seed`: the glass commands read the lens and its optimization
// variables, not a seed campaign, and they work equally well on an optimized
// lens.
func runGlassCommand(data []byte) {
	args := os.Args[2:]
	if len(args) == 0 {
		glassUsage()
		os.Exit(2)
	}
	stderrJSONL = true
	switch args[0] {
	case "rank":
		runSeedGlassRank(data, args[1:])
	case "sweep":
		runSeedGlassSweep(data, args[1:])
	case "select":
		runSeedGlassSelect(data, args[1:])
	case "assign":
		runSeedGlassAssign(data, args[1:])
	case "merge":
		runSeedGlassMerge(data, args[1:])
	default:
		stderrJSONL = false
		glassUsage()
		os.Exit(2)
	}
}

func glassUsage() {
	fmt.Fprint(os.Stderr, `usage: rayweave glass rank|sweep|select|assign|merge [options] < system.yaml

  rank    rank catalog glasses for each model-glass slot and write the
          candidate list into the document
  sweep   evaluate real-glass combinations as a campaign and write the
          augmented document to stdout
  select  apply one selected sweep combination to stdout (and --save lenses)
  assign  apply explicit SLOT=GLASS assignments, leaving other slots as model
  merge   union the candidates of several sweep result documents

Run 'rayweave help glass rank|sweep|select|assign|merge' for the detailed options.
`)
}
