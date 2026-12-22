package render

import (
	"fmt"
	"image/color"

	"github.com/gogpu/gg"
)

// LensPanelsSize returns the logical canvas size of a plot drawing. One panel
// uses the fixed single-diagram canvas; multiple panels share the multi-config
// layout (one width, stacked height). It is the same layout used by LensSVG /
// MultiLensSVG and the PNG renderers.
func LensPanelsSize(panels []Panel) (int, int) {
	if len(panels) == 0 {
		return 0, 0
	}
	_, vps := multiViewports(panels)
	return vps[0].w, vps[0].h
}

// DrawLensPanelsContext draws the same lens diagram as LensSVG/MultiLensSVG
// directly onto a gg.Context in the drawing's logical pixel coordinates. The
// window viewer wraps this call in a fit transform so every resize redraws the
// vector geometry at the window's physical resolution.
func DrawLensPanelsContext(dc *gg.Context, panels []Panel) error {
	if dc == nil {
		return fmt.Errorf("render: nil graphics context")
	}
	if len(panels) == 0 {
		return fmt.Errorf("render: no panels")
	}
	scenes, vps := multiViewports(panels)
	dc.ClearWithColor(gg.White)
	for i := range scenes {
		drawSceneGG(dc, scenes[i], vps[i])
	}
	return nil
}

func ggSetColor(dc *gg.Context, c color.NRGBA) {
	dc.SetRGBA(float64(c.R)/255, float64(c.G)/255, float64(c.B)/255, float64(c.A)/255)
}

// withWorldTransform applies the viewport mapping of a plot panel: world mm
// to logical canvas pixels, with Y up (SVG) converted to Y down (gg).
func withWorldTransform(dc *gg.Context, vp viewport, fn func()) {
	dc.Push()
	dc.Translate(vp.originX, vp.originY)
	dc.Scale(vp.scale, -vp.scale)
	dc.Translate(-vp.anchorZ, 0)
	fn()
	dc.Pop()
}

func ggPathStroke(dc *gg.Context, pathData string, col color.NRGBA, widthPx float64, vp viewport, dashOn, dashOff float64) {
	if pathData == "" {
		return
	}
	path, err := gg.ParseSVGPath(pathData)
	if err != nil || path == nil {
		return
	}
	ggSetColor(dc, col)
	dc.SetLineWidth(widthPx / vp.scale)
	if dashOn > 0 || dashOff > 0 {
		dc.SetDash(dashOn/vp.scale, dashOff/vp.scale)
	} else {
		dc.ClearDash()
	}
	dc.SetLineCap(gg.LineCapButt)
	dc.SetLineJoin(gg.LineJoinMiter)
	dc.DrawPath(path)
	_ = dc.Stroke()
}

func ggPathFillStroke(dc *gg.Context, pathData string, fill color.NRGBA, stroke color.NRGBA, widthPx float64, vp viewport) {
	if pathData == "" {
		return
	}
	path, err := gg.ParseSVGPath(pathData)
	if err != nil || path == nil {
		return
	}
	dc.DrawPath(path)
	ggSetColor(dc, fill)
	dc.SetFillRule(gg.FillRuleNonZero)
	_ = dc.FillPreserve()
	ggSetColor(dc, stroke)
	dc.SetLineWidth(widthPx / vp.scale)
	dc.ClearDash()
	dc.SetLineCap(gg.LineCapButt)
	dc.SetLineJoin(gg.LineJoinMiter)
	_ = dc.Stroke()
}

// ggScaleAlpha multiplies an NRGBA's alpha by f (used for SVG opacity classes
// such as .lens-body opacity: 0.75 and .ray opacity: 0.7).
func ggScaleAlpha(c color.NRGBA, f float64) color.NRGBA {
	c.A = clampU8(float64(c.A) * f)
	return c
}

func drawSceneGG(dc *gg.Context, sc scene, vp viewport) {
	cfg := sc.cfg
	lw := cfg.LensWidth
	if lw <= 0 {
		lw = 1.5
	}
	rw := cfg.RayWidth
	if rw <= 0 {
		rw = 1.5
	}

	withWorldTransform(dc, vp, func() {
		// Axis (behind everything): dashed 1px line, 50% grey.
		axisLen := sc.maxSurfZ * (1 + sc.rightFrac)
		ggPathStroke(dc, fmt.Sprintf("M 0,0 L %.6f,0", axisLen),
			color.NRGBA{160, 160, 160, 128}, 1.0, vp, 3.0, 3.0)

		// Rays (behind lens bodies).
		for _, rp := range sc.rayPaths {
			ggPathStroke(dc, rp.path, parseRGB(rp.color, 179), rw, vp, 0, 0)
		}

		// Mirror surfaces above rays.
		for i := 0; i < len(cfg.Surfaces); i++ {
			s := cfg.Surfaces[i]
			d := s.ReportDiameter()
			if !s.Reflects() || d <= 0 {
				continue
			}
			h := d / 2
			path := fmt.Sprintf("M %.6f,%.6f", sc.zPos[i]+globalSag(s, h), h)
			n := 20
			for j := 1; j <= n; j++ {
				t := float64(j) / float64(n)
				y := h - 2*h*t
				path += fmt.Sprintf(" L %.6f,%.6f", sc.zPos[i]+globalSag(s, y), y)
			}
			mirrorCol := color.NRGBA{130, 130, 130, 153}
			if col, ok := cfg.resolveAsphereStrokeNRGBA(s); ok {
				mirrorCol = col
				mirrorCol.A = 153
			}
			ggPathStroke(dc, path, mirrorCol, 1.0, vp, 0, 0)
		}

		// Lens bodies, then aspheric edge overlays.
		globalH := globalMaxSemiDiameter(cfg.Surfaces)
		outlineCol := color.NRGBA{180, 180, 180, 191} // .lens-body opacity 0.75
		for _, e := range findElements(cfg.Surfaces, globalH) {
			z1 := sc.zPos[e.r1Idx]
			z2 := sc.zPos[e.r2Idx]
			path := buildElemPath(e, z1, z2)
			fill := color.NRGBA{180, 180, 180, 191}
			if c, ok := cfg.ElementColors[e.Index]; ok {
				if parsed, err := ParseColor(c); err == nil {
					fill = ggScaleAlpha(parsed, 0.75)
				}
			} else if gi, ok := cfg.GlassMap[e.r1Surf.Material.String()]; ok {
				fill = glassFill(gi.ND, gi.VD, 191)
			}
			if path != "" {
				ggPathFillStroke(dc, path, fill, outlineCol, lw, vp)
			}
			if col := cfg.resolveAsphereStroke(e.r1Surf); col != "" {
				if parsed, err := ParseColor(col); err == nil {
					ee := computeElemEdges(e, z1, z2)
					ggPathStroke(dc, surfaceProfilePath(e.r1Surf, ee.h1eff, z1), parsed, lw, vp, 0, 0)
				}
			}
			if col := cfg.resolveAsphereStroke(e.r2Surf); col != "" {
				if parsed, err := ParseColor(col); err == nil {
					ee := computeElemEdges(e, z1, z2)
					ggPathStroke(dc, surfaceProfilePath(e.r2Surf, ee.h2eff, z2), parsed, lw, vp, 0, 0)
				}
			}
		}

		// Aperture stop marker on top.
		for _, p := range buildStopLines(cfg.Surfaces, sc.zPos, cfg.StopSurfaceID) {
			ggPathStroke(dc, p, color.NRGBA{80, 80, 80, 255}, 2.0, vp, 0, 0)
		}
	})
}
