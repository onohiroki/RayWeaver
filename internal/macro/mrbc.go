package macro

import (
	"context"

	"github.com/onohiroki/go-mrbc/mrbc"
	"github.com/onohiroki/go-mrbvm/mrbvm"
)

func mrbcCompile(ctx context.Context, source []byte, opts mrbvm.CompileOptions) (*mrbvm.Irep, error) {
	return mrbc.Compile(ctx, source, mrbc.Options{
		FilePath:     opts.FilePath,
		LocalNames:   opts.LocalNames,
		LineOffset:   opts.LineOffset,
		Eval:         opts.Eval,
		EvalInMethod: opts.EvalInMethod,
	})
}
