package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hiroki/rayweaver/internal/macro"
)

const macroHelpText = `Usage: rayweave macro [OPTIONS] [--] [SCRIPT [ARGV...]]

Run a Ruby or Python macro script with the RayWeaver DSL.

Options:
  -h, --help           show this help
  -r, --require FILE   preload a source or RITE 04.00 bytecode library
                       (repeatable; paths are relative to the current directory)
  --                   stop parsing macro options

With no SCRIPT (or SCRIPT = -), the program is read from stdin. Stdin may be
Ruby source or RITE 04.00 bytecode (detected by the RITE magic). A SCRIPT whose
name ends in .py is compiled to temporary bytecode with py2mrb (set
RAYWEAVER_PY2MRB or have py2mrb in PATH); precompiled Python bytecode is
detected by its RITE META section. Tokens after SCRIPT (or after '-' for
stdin) are passed verbatim to Ruby ARGV or Python sys.argv.

A first argument ending in .rb or .mrb is also accepted without the "macro"
subcommand (useful for shebangs: #!/usr/bin/env rayweave).

Normally stdout carries only the default Document YAML emitted at normal exit;
script print/puts go to stderr until Rayweave.suppress_document_output! /
rayweave.Rayweave.suppress_document_output() opens stdout for report scripts.
`

// isMacroScriptArg reports whether arg should be treated as a macro script by
// extension alone (shebang-friendly shorthand: `rayweave script.rb ...`).
func isMacroScriptArg(arg string) bool {
	switch strings.ToLower(filepath.Ext(arg)) {
	case ".rb", ".mrb":
		return true
	default:
		return false
	}
}

func runMacro(args []string) int {
	var preloads []string
	script := ""
	haveScript := false
	scriptArgs := []string{}
	endOptions := false

	for i := 0; i < len(args); {
		a := args[i]
		if !haveScript && !endOptions {
			switch {
			case a == "-h" || a == "--help":
				fmt.Fprint(os.Stdout, macroHelpText)
				return 0
			case a == "--":
				endOptions = true
				i++
				continue
			case a == "-r" || a == "--require":
				if i+1 >= len(args) {
					fmt.Fprintln(os.Stderr, "rayweave[macro]: option requires a file: "+a)
					return 1
				}
				v := args[i+1]
				if v == "-" {
					fmt.Fprintln(os.Stderr, "rayweave[macro]: -r - is not supported")
					return 1
				}
				preloads = append(preloads, v)
				i += 2
				continue
			case strings.HasPrefix(a, "--require="):
				v := strings.TrimPrefix(a, "--require=")
				if v == "" || v == "-" {
					fmt.Fprintln(os.Stderr, "rayweave[macro]: invalid --require value")
					return 1
				}
				preloads = append(preloads, v)
				i++
				continue
			case strings.HasPrefix(a, "-") && a != "-":
				fmt.Fprintf(os.Stderr, "rayweave[macro]: unknown option %s\n", a)
				return 1
			default:
				script = a
				haveScript = true
				i++
				continue
			}
		}
		if !haveScript {
			// The token after `--` is SCRIPT even when it starts with '-'.
			script = a
			haveScript = true
			i++
			continue
		}
		scriptArgs = append(scriptArgs, a)
		i++
	}
	if !haveScript {
		script = "-"
	}

	err := macro.Run(context.Background(), macro.Options{
		Script:   script,
		Args:     scriptArgs,
		Preloads: preloads,
		Stdin:    os.Stdin,
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
	})
	if err != nil {
		var ee *macro.ExitError
		if errors.As(err, &ee) {
			return ee.Code
		}
		fmt.Fprintf(os.Stderr, "rayweave[macro]: %v\n", err)
		return 1
	}
	return 0
}
