// Package viewwindow displays a RayWeaver drawing in a native GoGPU window.
// The caller supplies a vector draw callback in logical content coordinates;
// the window redraws it at the current window and DPI resolution on every
// resize/expose, so no fixed bitmap is ever stretched.
package viewwindow

import (
	"fmt"
	"math"

	"github.com/gogpu/gg"
	"github.com/gogpu/gg/integration/ggcanvas"
	"github.com/gogpu/gogpu"
	"github.com/gogpu/gpucontext"
)

// Options describes one viewer window.
type Options struct {
	// Title is the window title.
	Title string
	// Width and Height are the drawing's logical content dimensions.
	Width, Height int
	// Draw paints the drawing in its own logical coordinate space. The
	// viewer applies a fit transform (preserving aspect ratio) before calling
	// it and passes the current window physical resolution through gg.
	Draw func(dc *gg.Context) error
}

const (
	maxInitialWidth  = 1280
	maxInitialHeight = 900
	minWindowWidth   = 320
	minWindowHeight  = 240
)

// InitialSize scales content dimensions to a reasonable initial window
// (preserving aspect ratio and capping large charts).
func InitialSize(width, height int) (int, int) {
	if width <= 0 {
		width = 800
	}
	if height <= 0 {
		height = 600
	}
	w, h := float64(width), float64(height)
	scale := math.Min(1, math.Min(float64(maxInitialWidth)/w, float64(maxInitialHeight)/h))
	nw := int(math.Round(w * scale))
	nh := int(math.Round(h * scale))
	if nw < minWindowWidth {
		// Keep the aspect ratio when a very tall chart would otherwise be a
		// sliver; the fit transform inside the window still shows everything.
		nw = minWindowWidth
	}
	if nh < minWindowHeight {
		nh = minWindowHeight
	}
	return nw, nh
}

func fitTransform(winW, winH, contentW, contentH float64) (scale, offsetX, offsetY float64) {
	if winW <= 0 || winH <= 0 || contentW <= 0 || contentH <= 0 {
		return 1, 0, 0
	}
	scale = math.Min(winW/contentW, winH/contentH)
	offsetX = (winW - contentW*scale) / 2
	offsetY = (winH - contentH*scale) / 2
	return scale, offsetX, offsetY
}

// Show opens the window and blocks until it is closed (window close or Esc).
// It returns any drawing/initialization error.
func Show(opt Options) error {
	if opt.Draw == nil {
		return fmt.Errorf("viewwindow: nil draw callback")
	}
	if opt.Width <= 0 || opt.Height <= 0 {
		return fmt.Errorf("viewwindow: invalid content size %dx%d", opt.Width, opt.Height)
	}
	title := opt.Title
	if title == "" {
		title = "RayWeaver"
	}
	w, h := InitialSize(opt.Width, opt.Height)
	app := gogpu.NewApp(gogpu.DefaultConfig().WithTitle(title).WithSize(w, h))

	var canvas *ggcanvas.Canvas
	var firstErr error
	fail := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
		app.Quit()
	}

	app.EventSource().OnKeyPress(func(key gpucontext.Key, mods gpucontext.Modifiers) {
		if key == gpucontext.KeyEscape {
			app.Quit()
		}
	})

	app.OnDraw(func(dc *gogpu.Context) {
		provider := app.GPUContextProvider()
		if provider == nil {
			return
		}
		winW, winH := dc.Size()
		if winW <= 0 || winH <= 0 {
			return
		}
		if canvas == nil {
			c, err := ggcanvas.New(provider, winW, winH)
			if err != nil {
				fail(fmt.Errorf("create window canvas: %w", err))
				return
			}
			canvas = c
		}
		if err := canvas.Draw(func(cc *gg.Context) {
			cc.ClearWithColor(gg.White)
			fw, fh := cc.Width(), cc.Height()
			scale, ox, oy := fitTransform(float64(fw), float64(fh), float64(opt.Width), float64(opt.Height))
			cc.Push()
			cc.Translate(ox, oy)
			cc.Scale(scale, scale)
			if err := opt.Draw(cc); err != nil {
				fail(err)
			}
			cc.Pop()
		}); err != nil {
			fail(fmt.Errorf("draw window: %w", err))
			return
		}
		if firstErr != nil {
			return
		}
		if err := canvas.Render(dc.RenderTarget()); err != nil {
			fail(fmt.Errorf("present window: %w", err))
		}
	})
	app.OnClose(func() {
		if canvas != nil {
			_ = canvas.Close()
		}
	})

	if err := app.Run(); err != nil && firstErr == nil {
		return err
	}
	return firstErr
}
