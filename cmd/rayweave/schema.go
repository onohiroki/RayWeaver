package main

import (
	"os"

	"github.com/onohiroki/rayweaver/internal/schema"
)

// runSchema implements the `schema` subcommand:
//
//	rayweave schema                              list the topics
//	rayweave schema <topic> [input|output]       schema of a single-word command
//	rayweave schema <topic> <subtopic> [input|output]
//
// The input schema (the default) describes the YAML sections the command
// reads; output describes the result sections it writes. Both are partial
// schemas: other top-level sections are allowed.
func runSchema(args []string) {
	if len(args) == 0 {
		schema.WriteIndex(os.Stdout)
		return
	}
	for _, a := range args {
		if len(a) > 0 && a[0] == '-' {
			errExitf("Error: schema takes no flags (got %q). Run 'rayweave help schema'.", a)
		}
	}

	kind := schema.Input
	words := args
	if len(words) >= 2 {
		last := words[len(words)-1]
		if last == string(schema.Input) || last == string(schema.Output) {
			kind = schema.Kind(last)
			words = words[:len(words)-1]
		}
	}
	if len(words) == 0 {
		errExitf("Error: schema needs a topic before %s. Run 'rayweave schema' to list topics.", kind)
	}
	if len(words) == 1 && (words[0] == string(schema.Input) || words[0] == string(schema.Output)) {
		errExitf("Error: schema needs a topic before %s. Run 'rayweave schema' to list topics.", words[0])
	}

	cmd, err := schema.Resolve(words...)
	if err != nil {
		errExitf("Error: %v", err)
	}
	data, err := schema.MarshalCommand(cmd, kind)
	if err != nil {
		errExitf("Error: %v", err)
	}
	os.Stdout.Write(data)
}
