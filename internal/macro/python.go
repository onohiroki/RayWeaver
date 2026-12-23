package macro

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/onohiroki/go-mrbc/bytecode"
	"github.com/onohiroki/go-mrbvm/mrbvm"
)

//go:embed py/pylib.mrb
var pythonRuntimeBytes []byte

//go:embed py/rayweave.mrb
var pythonRayweaveBytes []byte

//go:embed py/python_finish.mrb
var pythonFinishBytes []byte

//go:embed py/python_host.rb
var pythonHostSource []byte

//go:embed py/python_postload.rb
var pythonPostloadSource []byte

func isPythonSource(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".py")
}

func classifyPythonBytecode(data []byte) (bool, bytecode.Metadata, error) {
	payload, found, err := bytecode.ReadMetadata(data)
	if err != nil {
		return false, bytecode.Metadata{}, err
	}
	if !found {
		// Older py2mrb output before META was added still carries PY2M.
		if len(data) >= 16 && string(data[12:16]) == "PY2M" {
			return true, bytecode.Metadata{}, nil
		}
		return false, bytecode.Metadata{}, nil
	}
	meta, err := bytecode.ParseMetadata(payload)
	if err != nil {
		return false, bytecode.Metadata{}, err
	}
	python := meta.Language == "python" || meta.Compiler == "py2mrb" || meta.RequiresRuntime("pylib")
	return python, meta, nil
}

func findPy2mrb() (string, error) {
	if configured := os.Getenv("RAYWEAVER_PY2MRB"); configured != "" {
		return configured, nil
	}
	found, err := exec.LookPath("py2mrb")
	if err != nil {
		return "", fmt.Errorf("python macro requires py2mrb in PATH (or set RAYWEAVER_PY2MRB): %w", err)
	}
	return found, nil
}

func compilePythonSource(ctx context.Context, path string) ([]byte, error) {
	tool, err := findPy2mrb()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "rayweave-py2mrb-*")
	if err != nil {
		return nil, fmt.Errorf("py2mrb: %w", err)
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "program.mrb")
	cmd := exec.CommandContext(ctx, tool, "-no-runtime", "-o", out, path)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if detail == "" {
			detail = err.Error()
		}
		return nil, fmt.Errorf("py2mrb: %s", detail)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return nil, fmt.Errorf("py2mrb: cannot read output: %w", err)
	}
	return data, nil
}

func executeBytecode(ctx context.Context, state *mrbvm.State, name string, data []byte) error {
	irep, err := state.LoadBytecode(data)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if _, err := state.Execute(ctx, irep); err != nil {
		return err
	}
	return nil
}

func runRubySource(ctx context.Context, state *mrbvm.State, name string, source []byte) error {
	irep, err := compileRuby(ctx, source, mrbvm.CompileOptions{FilePath: name})
	if err != nil {
		return err
	}
	_, err = state.Execute(ctx, irep)
	return err
}

func setupPythonRuntime(ctx context.Context, state *mrbvm.State) error {
	if err := runRubySource(ctx, state, "<python-host>", pythonHostSource); err != nil {
		return fmt.Errorf("python host setup: %w", err)
	}
	if err := executeBytecode(ctx, state, "pylib.mrb", pythonRuntimeBytes); err != nil {
		return fmt.Errorf("python runtime: %w", err)
	}
	if err := runRubySource(ctx, state, "<python-postload>", pythonPostloadSource); err != nil {
		return fmt.Errorf("python runtime adapters: %w", err)
	}
	if err := executeBytecode(ctx, state, "rayweave.mrb", pythonRayweaveBytes); err != nil {
		return fmt.Errorf("rayweave module: %w", err)
	}
	return nil
}

func finishPythonMacro(ctx context.Context, state *mrbvm.State) error {
	return executeBytecode(ctx, state, "<python-finish>", pythonFinishBytes)
}

// stripEmbeddedPythonRuntime replaces the embedded pylib child irep with a
// no-op. RayWeaver always preloads its own pylib so the precompiled rayweave
// module can be registered first; executing a second copy of pylib would
// redefine its classes.
func stripEmbeddedPythonRuntime(data []byte) ([]byte, error) {
	irep, err := bytecode.ReadBinary(data)
	if err != nil {
		return nil, err
	}
	if len(irep.Reps) == 0 {
		return data, nil
	}
	code, err := bytecode.EncodeInstruction(nil, bytecode.OpRETNIL)
	if err != nil {
		return nil, err
	}
	irep.Reps[0] = &bytecode.Irep{Nlocals: 1, Nregs: 1, Code: code}
	return bytecode.DumpBinary(irep)
}
