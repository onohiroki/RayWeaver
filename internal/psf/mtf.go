package psf

import (
	"math"

	"github.com/onohiroki/rayweaver/internal/fft"
	"github.com/onohiroki/rayweaver/internal/spectral"
	"github.com/onohiroki/rayweaver/internal/types"
)

// mtfPadFactor is the zero-padding factor applied to the image grid before
// the axis FFTs. The PSF window sets the physical frequency resolution
// (df = 1/(M·dx)); without padding a power-of-two grid uses M = N and df is
// too coarse for the reported low-frequency MTF (e.g. ~24 cycles/mm for a
// 128-pixel grid), so evaluated frequencies were linearly interpolated across
// a large gap. Padding by 4× keeps the same window and Nyquist limit while
// giving 4× finer samples along the MTF curve.
const mtfPadFactor = 4

func mtfFFTSize(n int) int {
	m := fft.NextPow2(mtfPadFactor * n)
	if m < 2 {
		m = 2
	}
	return m
}

// ComputeMTF derives the OTF/MTF of a raw (unnormalized) image-plane PSF
// grid via a direct FFT of the sampled point-spread function:
//
//   - zero-pad the intensity grid to mtfPadFactor× the next power of two,
//   - forward FFT (radix-2),
//   - fftshift so DC sits at the array centre,
//   - divide by the DC magnitude,
//   - apply a linear phase correction exp(-2πi·f·c) referencing the phase
//     (and therefore the PTF) to the grid centroid.
//
// The sagittal axis is X (frequency along the grid x direction), the
// tangential axis is Y (the image-height direction). cfg may be nil to use
// the defaults (thresholds 0.50/0.30/0.10, frequency samples = M/2, full
// range up to the Nyquist frequency).
func ComputeMTF(intensity []float64, spec ImageGridSpec, cfg *types.PSFMTFConfig) *types.PSFMTFSummary {
	n := spec.NX
	if n <= 1 || len(intensity) < n*n || spec.DX <= 0 {
		return nil
	}
	m := mtfFFTSize(n)
	dx := spec.DX
	nyquist := 1.0 / (2 * dx)

	cx, cy := gridCentroid(intensity, spec)
	df := 1.0 / (float64(m) * dx)
	sagOTF, tanOTF := projectedAxisOTFs(intensity, spec, m, df, cx, cy)

	dcSag := cmag(sagOTF[0])
	dcTan := cmag(tanOTF[0])
	return &types.PSFMTFSummary{
		Sagittal:   axisFromOTF(sagOTF, df, nyquist, dcSag, cfg),
		Tangential: axisFromOTF(tanOTF, df, nyquist, dcTan, cfg),
	}
}

// projectedAxisOTFs returns the positive-frequency sagittal (X) and
// tangential (Y) OTF samples. Only the two frequency axes are needed, and those
// lines of the 2D OTF are the 1D DFTs of the x/y projections of the PSF, so two
// 1D FFTs replace the full M×M 2D FFT — a large saving once an auto-enlarged
// grid pushes M to 1024 or 2048.
func projectedAxisOTFs(intensity []float64, spec ImageGridSpec, m int, df, cx, cy float64) (sagOTF, tanOTF []complex128) {
	n := spec.NX
	sagProj := make([]complex128, m)
	tanProj := make([]complex128, m)
	for j := 0; j < n; j++ {
		row := intensity[j*n : (j+1)*n]
		var rowSum float64
		for i, v := range row {
			sagProj[i] += complex(v, 0)
			rowSum += v
		}
		tanProj[j] = complex(rowSum, 0)
	}
	fft.FFT1D(sagProj, -1)
	fft.FFT1D(tanProj, -1)
	samples := m - m/2
	sagOTF = make([]complex128, samples)
	tanOTF = make([]complex128, samples)
	for s := 0; s < samples; s++ {
		f := df * float64(s)
		// OTF_c(f) = F[k]·exp(-2πi·f·(origin - c)), where the FFT "origin"
		// is the first pixel's centre (X0 + 0.5·DX) and c is the centroid.
		sagOTF[s] = sagProj[s] * exp2pi(f*(spec.X0+0.5*spec.DX-cx))
		tanOTF[s] = tanProj[s] * exp2pi(f*(spec.Y0+0.5*spec.DY-cy))
	}
	return sagOTF, tanOTF
}

// gridCentroid returns the intensity-weighted centroid (global mm) of a
// row-major square grid.
func gridCentroid(intensity []float64, spec ImageGridSpec) (cx, cy float64) {
	var sw, wx, wy float64
	for j := 0; j < spec.NY; j++ {
		for i := 0; i < spec.NX; i++ {
			w := intensity[j*spec.NX+i]
			if w <= 0 {
				continue
			}
			sw += w
			wx += w * (spec.X0 + (float64(i)+0.5)*spec.DX)
			wy += w * (spec.Y0 + (float64(j)+0.5)*spec.DY)
		}
	}
	if sw > 0 {
		return wx / sw, wy / sw
	}
	return spec.X0 + 0.5*spec.DX*float64(spec.NX), spec.Y0 + 0.5*spec.DY*float64(spec.NY)
}

// axisFromOTF turns one axis' positive-frequency OTF samples (index s ↔
// frequency df·s) into the reported curve, threshold crossings and evaluated
// points.
func axisFromOTF(otf []complex128, df, nyquist, dc float64, cfg *types.PSFMTFConfig) types.PSFMTFAxis {
	var ax types.PSFMTFAxis
	if dc <= 0 {
		return ax
	}
	n := len(otf)
	mtf := make([]float64, n)
	for k := 0; k < n; k++ {
		mtf[k] = cmag(otf[k]) / dc
	}

	available := df * float64(n-1) // highest reported positive-frequency sample
	thresh := []float64{0.50, 0.30, 0.10}
	maxFreq := available
	fp := n
	if cfg != nil {
		if len(cfg.Thresholds) > 0 {
			thresh = cfg.Thresholds
		}
		if cfg.MaxFrequency > 0 {
			maxFreq = cfg.MaxFrequency
		}
		if cfg.FrequencyPoints > 0 && cfg.FrequencyPoints < fp {
			fp = cfg.FrequencyPoints
		}
	}
	if maxFreq > available {
		maxFreq = available
	}

	// Curve: uniform samples across [0, maxFreq].
	steps := maxInt(fp-1, 1)
	for k := 0; k < fp; k++ {
		f := maxFreq * float64(k) / float64(steps)
		v := interpMTF(mtf, df, f)
		if v > 1 {
			v = 1
		}
		ax.Curve = append(ax.Curve, types.PSFMTFPoint{
			Frequency: f,
			OTFReal:   otfRealAt(otf, df, f, dc),
			OTFImag:   otfImagAt(otf, df, f, dc),
			MTF:       v,
			PTF:       ptfAt(otf, df, f),
		})
	}

	// Threshold crossings within [0, maxFreq].
	for _, th := range thresh {
		if f, ok := crossingMTF(mtf, df, th, maxFreq); ok {
			ax.Thresholds = append(ax.Thresholds, types.PSFMTFCross{MTF: th, Frequency: f})
		}
	}

	ax.Nyquist = available
	if cfg != nil {
		for _, f := range cfg.Frequencies {
			if f < 0 {
				continue
			}
			if f > available {
				continue // out of range: not reported as a clamped value
			}
			v := interpMTF(mtf, df, f)
			if math.IsNaN(v) {
				continue
			}
			if v > 1 {
				v = 1
			}
			ax.Evaluated = append(ax.Evaluated, types.PSFMTFPoint{
				Frequency: f,
				OTFReal:   otfRealAt(otf, df, f, dc),
				OTFImag:   otfImagAt(otf, df, f, dc),
				MTF:       v,
				PTF:       ptfAt(otf, df, f),
			})
		}
	}
	return ax
}

// interpMTF returns the MTF at frequency f by linear interpolation of the
// positive-frequency samples f_k = df·k (k = 0..n-1). A frequency beyond the
// last sample is out of range and returns NaN: clamping it to the Nyquist
// sample used to report a tiny near-cutoff value as if it were the MTF at the
// requested frequency.
func interpMTF(mtf []float64, df, f float64) float64 {
	if len(mtf) == 0 {
		return math.NaN()
	}
	if f <= 0 {
		return mtf[0]
	}
	lastF := df * float64(len(mtf)-1)
	if f > lastF+1e-12*df {
		return math.NaN()
	}
	idx := f / df
	i := int(idx)
	if i >= len(mtf)-1 {
		return mtf[len(mtf)-1]
	}
	t := idx - float64(i)
	return mtf[i] + t*(mtf[i+1]-mtf[i])
}

// crossingMTF finds the smallest frequency in [0, maxFreq] at which the MTF
// crosses the given level (linear interpolation between adjacent samples).
func crossingMTF(mtf []float64, df, level, maxFreq float64) (float64, bool) {
	if len(mtf) == 0 || level <= 0 {
		return 0, false
	}
	j := 0
	for j+1 < len(mtf) && df*float64(j+1) <= maxFreq && mtf[j+1] >= level {
		j++
	}
	if j+1 >= len(mtf) {
		return 0, false
	}
	if j == 0 && mtf[0] < level {
		return 0, false
	}
	f0 := df * float64(j)
	f1 := df * float64(j+1)
	if f1 > maxFreq {
		f1 = maxFreq
	}
	m0, m1 := mtf[j], mtf[j+1]
	if m0 == m1 {
		return 0, false
	}
	fc := f0 + (f1-f0)*(level-m0)/(m1-m0)
	if fc < 0 || fc > maxFreq {
		return 0, false
	}
	return fc, true
}

func otfRealAt(otf []complex128, df, f, dc float64) float64 {
	return real(otfComplexAt(otf, df, f)) / dc
}

func otfImagAt(otf []complex128, df, f, dc float64) float64 {
	return imag(otfComplexAt(otf, df, f)) / dc
}

func ptfAt(otf []complex128, df, f float64) float64 {
	c := otfComplexAt(otf, df, f)
	return math.Atan2(imag(c), real(c))
}

func otfComplexAt(otf []complex128, df, f float64) complex128 {
	if len(otf) == 0 {
		return 0
	}
	if f <= 0 {
		return otf[0]
	}
	idx := f / df
	i := int(idx)
	if i >= len(otf)-1 {
		return otf[len(otf)-1]
	}
	t := idx - float64(i)
	return otf[i] + complex(real(otf[i+1]-otf[i])*t, imag(otf[i+1]-otf[i])*t)
}

// exp2pi returns exp(-2πi·x).
func exp2pi(x float64) complex128 {
	return complex(math.Cos(-2*math.Pi*x), math.Sin(-2*math.Pi*x))
}

func cmag(c complex128) float64 {
	return math.Hypot(real(c), imag(c))
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ComputePolychromaticMTF computes the polychromatic MTF from per-wavelength
// physical intensity grids using OTF complex-weighted averaging:
//
//	OTF_poly(f) = Σ(w_i * OTF_i(f)) / Σ(w_i)
//	MTF_poly(f) = |OTF_poly(f)|
//
// wavelengths: slice of wavelengths in mm (must match intensities length)
// intensities: per-wavelength physical intensity grids (unnormalized, same spec)
// spec: common image grid specification
// spdCurve: spectral power distribution curve (for SPD weight)
// transmittances: per-wavelength transmittance (window power / ref power)
// cfg: MTF configuration (thresholds, max frequency, etc.)
func ComputePolychromaticMTF(
	wavelengths []float64,
	intensities [][]float64,
	spec ImageGridSpec,
	spdCurve *spectral.Curve,
	transmittances []float64,
	cfg *types.PSFMTFConfig,
) *types.PSFMTFSummary {
	n := spec.NX
	if n <= 1 || len(intensities) == 0 || len(intensities[0]) < n*n || spec.DX <= 0 {
		return nil
	}
	m := mtfFFTSize(n)
	dx := spec.DX
	nyquist := 1.0 / (2 * dx)
	df := 1.0 / (float64(m) * dx)
	samples := m - m/2

	// Compute OTF for each wavelength
	numWl := len(wavelengths)
	sagOTFs := make([][]complex128, numWl)
	tanOTFs := make([][]complex128, numWl)
	dcSags := make([]float64, numWl)
	dcTans := make([]float64, numWl)
	weights := make([]float64, numWl)
	totalWeight := 0.0

	for wi := 0; wi < numWl; wi++ {
		intensity := intensities[wi]
		if len(intensity) < n*n {
			continue
		}

		// Compute spectral weight: SPD × transmittance × Δλ
		spdWeight := spdCurve.IntegratedWeight(wavelengths[wi])
		weight := spdWeight * transmittances[wi]
		if weight <= 0 {
			continue
		}
		weights[wi] = weight
		totalWeight += weight

		// Compute centroid for phase correction
		cx, cy := gridCentroid(intensity, spec)
		sagOTF, tanOTF := projectedAxisOTFs(intensity, spec, m, df, cx, cy)

		dcSags[wi] = cmag(sagOTF[0])
		dcTans[wi] = cmag(tanOTF[0])

		// Normalize OTF to DC=1
		if dcSags[wi] > 0 {
			dc := complex(dcSags[wi], 0)
			for s := range sagOTF {
				sagOTF[s] /= dc
			}
		}
		if dcTans[wi] > 0 {
			dc := complex(dcTans[wi], 0)
			for s := range tanOTF {
				tanOTF[s] /= dc
			}
		}

		sagOTFs[wi] = sagOTF
		tanOTFs[wi] = tanOTF
	}

	if totalWeight <= 0 {
		return nil
	}

	// Weighted average of OTFs (complex)
	sagPolyOTF := make([]complex128, samples)
	tanPolyOTF := make([]complex128, samples)
	for s := 0; s < samples; s++ {
		var sagSum, tanSum complex128
		for wi := 0; wi < numWl; wi++ {
			if weights[wi] <= 0 {
				continue
			}
			w := complex(weights[wi], 0)
			sagSum += sagOTFs[wi][s] * w
			tanSum += tanOTFs[wi][s] * w
		}
		sagPolyOTF[s] = sagSum / complex(totalWeight, 0)
		tanPolyOTF[s] = tanSum / complex(totalWeight, 0)
	}

	// Compute MTF from combined OTF
	// DC is already 1 due to normalization
	sagMTF := make([]float64, samples)
	tanMTF := make([]float64, samples)
	for s := 0; s < samples; s++ {
		sagMTF[s] = cmag(sagPolyOTF[s])
		tanMTF[s] = cmag(tanPolyOTF[s])
	}

	// Build axis summaries using the combined MTF
	sagAxis := axisFromMTF(sagMTF, sagPolyOTF, df, nyquist, cfg)
	tanAxis := axisFromMTF(tanMTF, tanPolyOTF, df, nyquist, cfg)

	return &types.PSFMTFSummary{
		Sagittal:          sagAxis,
		Tangential:        tanAxis,
		SpectralCurve:     cfg.SpectralCurve,
		CombinationMethod: cfg.CombinationMethod,
	}
}

// axisFromMTF builds a PSFMTFAxis from pre-computed MTF and OTF arrays.
func axisFromMTF(mtf []float64, otf []complex128, df, nyquist float64, cfg *types.PSFMTFConfig) types.PSFMTFAxis {
	var ax types.PSFMTFAxis
	if len(mtf) == 0 {
		return ax
	}

	available := df * float64(len(mtf)-1) // highest reported positive-frequency sample
	thresh := []float64{0.50, 0.30, 0.10}
	maxFreq := available
	fp := len(mtf)
	if cfg != nil {
		if len(cfg.Thresholds) > 0 {
			thresh = cfg.Thresholds
		}
		if cfg.MaxFrequency > 0 {
			maxFreq = cfg.MaxFrequency
		}
		if cfg.FrequencyPoints > 0 && cfg.FrequencyPoints < fp {
			fp = cfg.FrequencyPoints
		}
	}
	if maxFreq > available {
		maxFreq = available
	}

	// Curve: uniform samples across [0, maxFreq].
	steps := maxInt(fp-1, 1)
	for k := 0; k < fp; k++ {
		f := maxFreq * float64(k) / float64(steps)
		v := interpMTF(mtf, df, f)
		if v > 1 {
			v = 1
		}
		ax.Curve = append(ax.Curve, types.PSFMTFPoint{
			Frequency: f,
			OTFReal:   otfRealAt(otf, df, f, 1.0),
			OTFImag:   otfImagAt(otf, df, f, 1.0),
			MTF:       v,
			PTF:       ptfAt(otf, df, f),
		})
	}

	// Threshold crossings within [0, maxFreq].
	for _, th := range thresh {
		if f, ok := crossingMTF(mtf, df, th, maxFreq); ok {
			ax.Thresholds = append(ax.Thresholds, types.PSFMTFCross{MTF: th, Frequency: f})
		}
	}

	ax.Nyquist = available
	if cfg != nil {
		for _, f := range cfg.Frequencies {
			if f < 0 {
				continue
			}
			if f > available {
				continue // out of range: not reported as a clamped value
			}
			v := interpMTF(mtf, df, f)
			if math.IsNaN(v) {
				continue
			}
			if v > 1 {
				v = 1
			}
			ax.Evaluated = append(ax.Evaluated, types.PSFMTFPoint{
				Frequency: f,
				OTFReal:   otfRealAt(otf, df, f, 1.0),
				OTFImag:   otfImagAt(otf, df, f, 1.0),
				MTF:       v,
				PTF:       ptfAt(otf, df, f),
			})
		}
	}
	return ax
}
