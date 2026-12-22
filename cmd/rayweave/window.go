package main

import (
	"os"

	"github.com/gogpu/gg"

	"github.com/hiroki/rayweaver/internal/viewwindow"
)

// closeStdoutForWindow closes stdout after the pipeline output has been
// written so downstream readers receive EOF immediately; the process then
// stays alive only to service the viewer window. Replacing os.Stdout with the
// null device prevents later library code from writing through a recycled fd.
func closeStdoutForWindow() {
	if os.Stdout != nil {
		_ = os.Stdout.Close()
	}
	if devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0); err == nil {
		os.Stdout = devnull
	}
}

// showDrawingWindow opens a vector window for one plot/graph drawing. It is
// called after stdout (or -o) has been written and stdout EOF has been sent.
func showDrawingWindow(title string, width, height int, draw func(*gg.Context) error) {
	closeStdoutForWindow()
	if err := viewwindow.Show(viewwindow.Options{
		Title:  title,
		Width:  width,
		Height: height,
		Draw:   draw,
	}); err != nil {
		errExitf("Error opening window: %v", err)
	}
}
