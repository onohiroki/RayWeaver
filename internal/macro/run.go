package macro

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/onohiroki/go-mrbvm/mrbvm"
	"github.com/onohiroki/go-mrbvm/sandbox"
)

//go:embed prelude.rb
var preludeSource []byte

// Options controls one macro execution.
type Options struct {
	Script   string   // script path, "-" for explicit stdin, "" for implicit stdin
	Args     []string // Ruby ARGV after the script
	Preloads []string // -r/--require files, in order
	Stdin    io.Reader
	Stdout   io.Writer
	Stderr   io.Writer
	Binary   string // path to the rayweave executable used for child commands
}

// ExitError reports an explicit exit status requested by a macro (Rayweave.exit).
type ExitError struct{ Code int }

func (e *ExitError) Error() string { return fmt.Sprintf("exit status %d", e.Code) }

func compileRuby(ctx context.Context, source []byte, opts mrbvm.CompileOptions) (*mrbvm.Irep, error) {
	return mrbcCompile(ctx, source, opts)
}

func isBytecode(path string, data []byte) bool {
	return filepath.Ext(path) == ".mrb" || bytes.HasPrefix(data, []byte("RITE"))
}

func stripShebang(data []byte) []byte {
	if len(data) >= 2 && data[0] == '#' && data[1] == '!' {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			return data[i:]
		}
		return []byte{}
	}
	return data
}

func runProgram(ctx context.Context, state *mrbvm.State, path string, data []byte) error {
	if isBytecode(path, data) {
		irep, err := state.LoadBytecode(data)
		if err != nil {
			return err
		}
		_, err = state.Execute(ctx, irep)
		return err
	}
	irep, err := compileRuby(ctx, stripShebang(data), mrbvm.CompileOptions{FilePath: path})
	if err != nil {
		return err
	}
	_, err = state.Execute(ctx, irep)
	return err
}

// Run executes one macro script with the embedded RayWeaver DSL runtime.
func Run(ctx context.Context, opts Options) error {
	if opts.Stdin == nil {
		opts.Stdin = os.Stdin
	}
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Binary == "" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		opts.Binary = exe
	}

	stdinProgram := opts.Script == "" || opts.Script == "-"
	var programData []byte
	var vmStdin io.Reader
	displayPath := opts.Script
	scriptDir := ""
	if stdinProgram {
		data, err := io.ReadAll(opts.Stdin)
		if err != nil {
			return err
		}
		programData = data
		displayPath = "-"
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		scriptDir = cwd
		vmStdin = bytes.NewReader(nil)
	} else {
		abs, err := filepath.Abs(opts.Script)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			return err
		}
		programData = data
		scriptDir = filepath.Dir(abs)
		vmStdin = opts.Stdin
	}

	type preloadData struct {
		path string
		data []byte
	}
	var preloads []preloadData
	seenPreload := map[string]bool{}
	for _, p := range opts.Preloads {
		abs, err := filepath.Abs(p)
		if err != nil {
			return fmt.Errorf("preload %s: %w", p, err)
		}
		key := filepath.Clean(abs)
		if resolved, err := filepath.EvalSymlinks(key); err == nil {
			key = resolved
		}
		if seenPreload[key] {
			continue
		}
		seenPreload[key] = true
		data, err := os.ReadFile(key)
		if err != nil {
			return fmt.Errorf("preload %s: %w", p, err)
		}
		preloads = append(preloads, preloadData{path: key, data: data})
	}

	policy := sandbox.New().Permit(sandbox.IO, sandbox.FileRead, sandbox.FileWrite, sandbox.Require, sandbox.Load)
	rt := &Runtime{binary: opts.Binary, stdout: opts.Stdout, stderr: opts.Stderr}
	state := mrbvm.New(mrbvm.Options{
		Stdin:      vmStdin,
		Stdout:     scriptOutputWriter{rt: rt},
		Stderr:     opts.Stderr,
		Compiler:   compileRuby,
		LoadMrblib: true,
		Policy:     policy,
		SourceFS:   newSourceFS(scriptDir),
	})
	defer state.Close()

	registerHost(state, rt)
	state.SetGlobal("$0", mrbvm.StringValue(displayPath))
	argvVals := make([]mrbvm.Value, len(opts.Args))
	for i, a := range opts.Args {
		argvVals[i] = mrbvm.StringValue(a)
	}
	state.DefineConst(nil, "ARGV", mrbvm.ArrayValue(argvVals))
	state.SetGlobal("$RAYWEAVE_SCRIPT_PATH", mrbvm.StringValue(displayPath))
	state.SetGlobal("$RAYWEAVE_SCRIPT_DIR", mrbvm.StringValue(scriptDir))

	sigCh := make(chan os.Signal, 4)
	signal.Notify(sigCh, macroSignals()...)
	defer signal.Stop(sigCh)
	stopSig := make(chan struct{})
	defer close(stopSig)
	go func() {
		for {
			select {
			case sig := <-sigCh:
				if !rt.forwardSignal(sig) {
					os.Exit(signalExitCode(sig))
				}
			case <-stopSig:
				return
			case <-ctx.Done():
				return
			}
		}
	}()

	if err := runProgram(ctx, state, "<prelude>", preludeSource); err != nil {
		return err
	}
	for _, pre := range preloads {
		if err := runProgram(ctx, state, pre.path, pre.data); err != nil {
			return fmt.Errorf("preload %s: %w", pre.path, err)
		}
	}
	mainPath := displayPath
	if !stdinProgram {
		if abs, err := filepath.Abs(opts.Script); err == nil {
			mainPath = abs
		}
	}
	err := runProgram(ctx, state, mainPath, programData)
	if err != nil {
		if code, ok := rt.exitStatus(); ok {
			return &ExitError{Code: code}
		}
		return err
	}
	if code, ok := rt.exitStatus(); ok {
		if code != 0 {
			return &ExitError{Code: code}
		}
		return nil
	}
	if err := runProgram(ctx, state, "<document-output>", []byte("Rayweave.__finish_document_output__\n")); err != nil {
		return err
	}
	return nil
}
