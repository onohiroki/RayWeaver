package macro

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/onohiroki/go-mrbvm/mrbvm"

	"github.com/onohiroki/rayweaver/internal/graph/plot"
)

// Runtime holds host state shared by native functions during one macro run.
type Runtime struct {
	binary string
	stdout io.Writer
	stderr io.Writer

	outputMu          sync.Mutex
	documentOutputOff bool
	pythonBuffer      bytes.Buffer

	activeMu sync.Mutex
	active   *exec.Cmd

	exitMu  sync.Mutex
	exitSet bool
	exitVal int
}

func (rt *Runtime) setActive(cmd *exec.Cmd) {
	rt.activeMu.Lock()
	rt.active = cmd
	rt.activeMu.Unlock()
}

func (rt *Runtime) clearActive(cmd *exec.Cmd) {
	rt.activeMu.Lock()
	if rt.active == cmd {
		rt.active = nil
	}
	rt.activeMu.Unlock()
}

func (rt *Runtime) recordExit(status int) {
	rt.exitMu.Lock()
	rt.exitSet = true
	rt.exitVal = status
	rt.exitMu.Unlock()
}

func (rt *Runtime) exitStatus() (int, bool) {
	rt.exitMu.Lock()
	defer rt.exitMu.Unlock()
	return rt.exitVal, rt.exitSet
}

// scriptOutputWriter routes Ruby stdout to stderr while the default document
// owns stdout, and to stdout only after document output is suppressed.
type scriptOutputWriter struct{ rt *Runtime }

func (w scriptOutputWriter) Write(p []byte) (int, error) {
	if w.rt.documentOutputSuppressed() {
		return w.rt.stdout.Write(p)
	}
	return w.rt.stderr.Write(p)
}

// pythonOutputWriter buffers Python print output until the end of a Python
// macro. If a default Document was emitted, the buffer is moved to stderr so
// stdout carries only YAML; otherwise the buffered report goes to stdout.
// Suppressing document output switches to direct stdout immediately.
type pythonOutputWriter struct{ rt *Runtime }

func (w pythonOutputWriter) Write(p []byte) (int, error) {
	if w.rt.documentOutputSuppressed() {
		return w.rt.stdout.Write(p)
	}
	return w.rt.bufferPythonOutput(p)
}

func (rt *Runtime) bufferPythonOutput(p []byte) (int, error) {
	rt.outputMu.Lock()
	defer rt.outputMu.Unlock()
	return rt.pythonBuffer.Write(p)
}

func (rt *Runtime) takePythonOutput() []byte {
	rt.outputMu.Lock()
	defer rt.outputMu.Unlock()
	if rt.pythonBuffer.Len() == 0 {
		return nil
	}
	data := append([]byte(nil), rt.pythonBuffer.Bytes()...)
	rt.pythonBuffer.Reset()
	return data
}

func (rt *Runtime) flushPythonOutput(w io.Writer) error {
	data := rt.takePythonOutput()
	if len(data) == 0 {
		return nil
	}
	_, err := w.Write(data)
	return err
}

func (rt *Runtime) suppressDocumentOutput() {
	rt.outputMu.Lock()
	rt.documentOutputOff = true
	data := append([]byte(nil), rt.pythonBuffer.Bytes()...)
	rt.pythonBuffer.Reset()
	rt.outputMu.Unlock()
	if len(data) > 0 {
		_, _ = rt.stderr.Write(data)
	}
}

func (rt *Runtime) documentOutputSuppressed() bool {
	rt.outputMu.Lock()
	defer rt.outputMu.Unlock()
	return rt.documentOutputOff
}

func (rt *Runtime) writeDocument(text string) error {
	if err := rt.flushPythonOutput(rt.stderr); err != nil {
		return err
	}
	_, err := io.WriteString(rt.stdout, text)
	return err
}

func (rt *Runtime) forwardSignal(sig os.Signal) bool {
	rt.activeMu.Lock()
	cmd := rt.active
	rt.activeMu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return false
	}
	_ = cmd.Process.Signal(sig)
	return true
}

func plotError(err error) mrbvm.Value {
	return mrbvm.ArrayValue([]mrbvm.Value{
		mrbvm.BoolValue(false), mrbvm.StringValue(err.Error()),
	})
}

func argString(s *mrbvm.State, args []mrbvm.Value, i int, what string) (string, error) {
	if i >= len(args) {
		return "", s.Raise(s.ArgumentErrorClass, "missing "+what)
	}
	if args[i].Kind() != mrbvm.KindString {
		return "", s.Raise(s.TypeErrorClass, what+" must be a String")
	}
	return args[i].String(), nil
}

func registerHost(state *mrbvm.State, rt *Runtime) {
	mod := state.DefineModule("RayweaveNative", nil)

	mod.DefineClassMethod("_clispec_json", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		return mrbvm.StringValue(cliSpecJSON()), nil
	})

	mod.DefineClassMethod("_yaml_load", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		src, err := argString(s, args, 0, "yaml source")
		if err != nil {
			return mrbvm.Nil, err
		}
		v, err := yamlToMRBVM(ctx, s, []byte(src))
		if err != nil {
			return mrbvm.Nil, s.Raise(s.RuntimeErrorClass, err.Error())
		}
		return v, nil
	})

	mod.DefineClassMethod("_yaml_dump", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		if len(args) < 1 {
			return mrbvm.Nil, s.Raise(s.ArgumentErrorClass, "missing YAML value")
		}
		out, err := mrbvmToYAML(ctx, s, args[0])
		if err != nil {
			return mrbvm.Nil, s.Raise(s.TypeErrorClass, err.Error())
		}
		return mrbvm.StringValue(out), nil
	})

	mod.DefineClassMethod("_yaml_digest", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		if len(args) < 1 {
			return mrbvm.Nil, s.Raise(s.ArgumentErrorClass, "missing YAML value")
		}
		sum, err := mrbvmYAMLDigest(ctx, s, args[0])
		if err != nil {
			return mrbvm.Nil, s.Raise(s.TypeErrorClass, err.Error())
		}
		return mrbvm.StringValue(sum), nil
	})

	mod.DefineClassMethod("_yaml_load_tagged", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		src, err := argString(s, args, 0, "yaml source")
		if err != nil {
			return mrbvm.Nil, err
		}
		out, err := yamlToTaggedJSON([]byte(src))
		if err != nil {
			return mrbvm.Nil, s.Raise(s.RuntimeErrorClass, err.Error())
		}
		return mrbvm.StringValue(out), nil
	})

	mod.DefineClassMethod("_yaml_validate", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		src, err := argString(s, args, 0, "yaml source")
		if err != nil {
			return mrbvm.Nil, err
		}
		if err := validateYAML([]byte(src)); err != nil {
			return mrbvm.Nil, s.Raise(s.RuntimeErrorClass, err.Error())
		}
		return mrbvm.True, nil
	})

	mod.DefineClassMethod("_yaml_get_tagged", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		src, err := argString(s, args, 0, "yaml source")
		if err != nil {
			return mrbvm.Nil, err
		}
		pathJSON, err := argString(s, args, 1, "yaml path JSON")
		if err != nil {
			return mrbvm.Nil, err
		}
		var path []string
		if err := json.Unmarshal([]byte(pathJSON), &path); err != nil {
			return mrbvm.Nil, s.Raise(s.ArgumentErrorClass, "invalid yaml path JSON: "+err.Error())
		}
		out, found, err := yamlGetTagged([]byte(src), path)
		if err != nil {
			return mrbvm.Nil, s.Raise(s.RuntimeErrorClass, err.Error())
		}
		if !found {
			return mrbvm.StringValue(""), nil
		}
		return mrbvm.StringValue(out), nil
	})

	mod.DefineClassMethod("_yaml_dump_tagged", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		src, err := argString(s, args, 0, "tagged yaml JSON")
		if err != nil {
			return mrbvm.Nil, err
		}
		out, err := taggedJSONToYAML([]byte(src))
		if err != nil {
			return mrbvm.Nil, s.Raise(s.RuntimeErrorClass, err.Error())
		}
		return mrbvm.StringValue(out), nil
	})

	mod.DefineClassMethod("_cli", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		argvJSON, err := argString(s, args, 0, "argv")
		if err != nil {
			return mrbvm.Nil, err
		}
		stdin, err := argString(s, args, 1, "stdin")
		if err != nil {
			return mrbvm.Nil, err
		}
		stderrPath := ""
		if len(args) > 2 && args[2].IsTruthy() {
			if args[2].Kind() != mrbvm.KindString {
				return mrbvm.Nil, s.Raise(s.TypeErrorClass, "stderr path must be a String or nil")
			}
			stderrPath = args[2].String()
		}
		var argv []string
		if err := json.Unmarshal([]byte(argvJSON), &argv); err != nil {
			return mrbvm.Nil, s.Raise(s.ArgumentErrorClass, "invalid argv JSON: "+err.Error())
		}
		return rt.runCLI(ctx, s, argv, stdin, stderrPath)
	})

	mod.DefineClassMethod("_atomic_write", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		path, err := argString(s, args, 0, "path")
		if err != nil {
			return mrbvm.Nil, err
		}
		data, err := argString(s, args, 1, "data")
		if err != nil {
			return mrbvm.Nil, err
		}
		if err := atomicWriteFile(path, []byte(data)); err != nil {
			return mrbvm.Nil, s.Raise(s.RuntimeErrorClass, err.Error())
		}
		return mrbvm.True, nil
	})

	mod.DefineClassMethod("_glob", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		pattern, err := argString(s, args, 0, "pattern")
		if err != nil {
			return mrbvm.Nil, err
		}
		paths := globPaths(pattern)
		data, _ := json.Marshal(paths)
		return mrbvm.StringValue(string(data)), nil
	})

	mod.DefineClassMethod("_clean", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		paths, err := argString(s, args, 0, "paths")
		if err != nil {
			return mrbvm.Nil, err
		}
		globs, err := argString(s, args, 1, "globs")
		if err != nil {
			return mrbvm.Nil, err
		}
		except, err := argString(s, args, 2, "except")
		if err != nil {
			return mrbvm.Nil, err
		}
		n, err := cleanFiles(paths, globs, except)
		if err != nil {
			return mrbvm.Nil, s.Raise(s.RuntimeErrorClass, err.Error())
		}
		return mrbvm.IntValue(int64(n)), nil
	})

	mod.DefineClassMethod("_mkdir_p", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		path, err := argString(s, args, 0, "path")
		if err != nil {
			return mrbvm.Nil, err
		}
		if err := os.MkdirAll(path, 0o755); err != nil {
			return mrbvm.Nil, s.Raise(s.RuntimeErrorClass, err.Error())
		}
		return mrbvm.True, nil
	})

	mod.DefineClassMethod("_suppress_document_output", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		rt.suppressDocumentOutput()
		return mrbvm.Nil, nil
	})

	mod.DefineClassMethod("_write_document", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		text, err := argString(s, args, 0, "document YAML")
		if err != nil {
			return mrbvm.Nil, err
		}
		if err := rt.writeDocument(text); err != nil {
			return mrbvm.Nil, s.Raise(s.RuntimeErrorClass, err.Error())
		}
		return mrbvm.Nil, nil
	})

	mod.DefineClassMethod("_exit_notify", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		status := int64(0)
		if len(args) > 0 {
			if n, ok := mrbvm.AsInt(args[0]); ok {
				status = n
			}
		}
		rt.recordExit(int(status))
		return mrbvm.Nil, nil
	})

	mod.DefineClassMethod("_plot", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		specJSON, err := argString(s, args, 0, "plot spec JSON")
		if err != nil {
			return mrbvm.Nil, err
		}
		source, err := argString(s, args, 1, "embedded document YAML")
		if err != nil {
			return mrbvm.Nil, err
		}
		outputPath, err := argString(s, args, 2, "output path")
		if err != nil {
			return mrbvm.Nil, err
		}
		scale := 1.0
		if len(args) > 3 && !args[3].IsNil() {
			if f, ok := mrbvm.AsFloat(args[3]); ok {
				scale = f
			} else if n, ok := mrbvm.AsInt(args[3]); ok {
				scale = float64(n)
			} else {
				return plotError(fmt.Errorf("plot scale must be numeric")), nil
			}
		}
		spec, err := plot.Decode([]byte(specJSON))
		if err != nil {
			return plotError(err), nil
		}
		g, err := plot.Build(spec)
		if err != nil {
			return plotError(err), nil
		}
		if outputPath == "" {
			svg, err := plot.RenderSVG(g, []byte(source), source != "")
			if err != nil {
				return plotError(err), nil
			}
			return mrbvm.ArrayValue([]mrbvm.Value{mrbvm.BoolValue(true), mrbvm.StringValue(svg)}), nil
		}
		lower := strings.ToLower(outputPath)
		if strings.HasSuffix(lower, ".png") {
			data, err := plot.RenderPNG(g, scale)
			if err != nil {
				return plotError(err), nil
			}
			if err := atomicWriteFile(outputPath, data); err != nil {
				return plotError(err), nil
			}
			return mrbvm.ArrayValue([]mrbvm.Value{mrbvm.BoolValue(true), mrbvm.BoolValue(true)}), nil
		}
		if strings.HasSuffix(lower, ".svg") {
			svg, err := plot.RenderSVG(g, []byte(source), source != "")
			if err != nil {
				return plotError(err), nil
			}
			if err := atomicWriteFile(outputPath, []byte(svg)); err != nil {
				return plotError(err), nil
			}
			return mrbvm.ArrayValue([]mrbvm.Value{mrbvm.BoolValue(true), mrbvm.BoolValue(true)}), nil
		}
		return plotError(fmt.Errorf("output path must end with .svg or .png")), nil
	})

	mod.DefineClassMethod("_csv_parse", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		text, err := argString(s, args, 0, "csv text")
		if err != nil {
			return mrbvm.Nil, err
		}
		colSep, err := argString(s, args, 1, "col_sep")
		if err != nil {
			return mrbvm.Nil, err
		}
		quoteChar, err := argString(s, args, 2, "quote_char")
		if err != nil {
			return mrbvm.Nil, err
		}
		rowSep, err := argString(s, args, 3, "row_sep")
		if err != nil {
			return mrbvm.Nil, err
		}
		comma, err := csvSingleRune(colSep, "col_sep")
		if err != nil {
			return mrbvm.Nil, s.Raise(s.ArgumentErrorClass, err.Error())
		}
		quote, err := csvSingleRune(quoteChar, "quote_char")
		if err != nil {
			return mrbvm.Nil, s.Raise(s.ArgumentErrorClass, err.Error())
		}
		if comma == quote {
			return mrbvm.Nil, s.Raise(s.ArgumentErrorClass, "col_sep and quote_char must differ")
		}
		if rowSep != "\n" && rowSep != "\r\n" {
			return mrbvm.Nil, s.Raise(s.ArgumentErrorClass, "row_sep must be \\n or \\r\\n")
		}
		skipBlanks := len(args) > 4 && args[4].IsTruthy()
		rows, err := parseCSV(text, comma, quote, rowSep, skipBlanks)
		if err != nil {
			return mrbvm.Nil, s.Raise(s.RuntimeErrorClass, err.Error())
		}
		data, _ := json.Marshal(rows)
		return mrbvm.StringValue(string(data)), nil
	})

	mod.DefineClassMethod("_csv_generate", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		rowsJSON, err := argString(s, args, 0, "rows JSON")
		if err != nil {
			return mrbvm.Nil, err
		}
		colSep, err := argString(s, args, 1, "col_sep")
		if err != nil {
			return mrbvm.Nil, err
		}
		quoteChar, err := argString(s, args, 2, "quote_char")
		if err != nil {
			return mrbvm.Nil, err
		}
		rowSep, err := argString(s, args, 3, "row_sep")
		if err != nil {
			return mrbvm.Nil, err
		}
		comma, err := csvSingleRune(colSep, "col_sep")
		if err != nil {
			return mrbvm.Nil, s.Raise(s.ArgumentErrorClass, err.Error())
		}
		quote, err := csvSingleRune(quoteChar, "quote_char")
		if err != nil {
			return mrbvm.Nil, s.Raise(s.ArgumentErrorClass, err.Error())
		}
		if comma == quote {
			return mrbvm.Nil, s.Raise(s.ArgumentErrorClass, "col_sep and quote_char must differ")
		}
		if rowSep != "\n" && rowSep != "\r\n" {
			return mrbvm.Nil, s.Raise(s.ArgumentErrorClass, "row_sep must be \\n or \\r\\n")
		}
		var rows [][]string
		if err := json.Unmarshal([]byte(rowsJSON), &rows); err != nil {
			return mrbvm.Nil, s.Raise(s.ArgumentErrorClass, "invalid rows JSON: "+err.Error())
		}
		out, err := generateCSV(rows, comma, quote, rowSep)
		if err != nil {
			return mrbvm.Nil, s.Raise(s.RuntimeErrorClass, err.Error())
		}
		return mrbvm.StringValue(out), nil
	})

	// ENV is a read-only view of the inherited environment.
	env := state.DefineModule("ENV", nil)
	env.DefineClassMethod("[]", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		name, err := argString(s, args, 0, "environment variable name")
		if err != nil {
			return mrbvm.Nil, err
		}
		if v, ok := os.LookupEnv(name); ok {
			return mrbvm.StringValue(v), nil
		}
		return mrbvm.Nil, nil
	})
	env.DefineClassMethod("[]=", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		return mrbvm.Nil, s.Raise(s.RuntimeErrorClass, "ENV is read-only")
	})
	env.DefineClassMethod("delete", func(ctx context.Context, s *mrbvm.State, self mrbvm.Value, args []mrbvm.Value, block mrbvm.Value) (mrbvm.Value, error) {
		return mrbvm.Nil, s.Raise(s.RuntimeErrorClass, "ENV is read-only")
	})
}

func (rt *Runtime) runCLI(ctx context.Context, s *mrbvm.State, argv []string, stdin, stderrPath string) (mrbvm.Value, error) {
	var stderrFile *os.File
	if stderrPath != "" {
		f, err := os.OpenFile(stderrPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			// Let the prelude raise Rayweave::DocumentError with path/reason.
			return mrbvm.ArrayValue([]mrbvm.Value{
				mrbvm.BoolValue(false),
				mrbvm.StringValue(err.Error()),
			}), nil
		}
		stderrFile = f
		defer stderrFile.Close()
	}
	var outBuf, errBuf bytes.Buffer
	errWriters := []io.Writer{&errBuf, rt.stderr}
	if stderrFile != nil {
		errWriters = append(errWriters, stderrFile)
	}
	cmd := exec.CommandContext(ctx, rt.binary, argv...)
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Stdout = &outBuf
	cmd.Stderr = io.MultiWriter(errWriters...)
	rt.setActive(cmd)
	err := cmd.Run()
	rt.clearActive(cmd)
	if err != nil && cmd.ProcessState == nil {
		return mrbvm.Nil, s.Raise(s.RuntimeErrorClass, fmt.Sprintf("cannot run %s: %v", rt.binary, err))
	}
	status, sig := processStatus(cmd.ProcessState)
	return mrbvm.ArrayValue([]mrbvm.Value{
		mrbvm.BoolValue(true),
		mrbvm.StringValue(outBuf.String()),
		mrbvm.StringValue(errBuf.String()),
		mrbvm.IntValue(int64(status)),
		mrbvm.IntValue(int64(sig)),
	}), nil
}
