// Package yamlstream writes pipeline YAML while streaming the large point
// arrays (spot points and chief-ray grid points) directly to the output.
//
// gopkg.in/yaml.v3's emitter appends every event of a document to a growing
// slice for the whole Marshal call. A spot/chief document with tens of
// thousands of points therefore allocates hundreds of megabytes and spends most
// of its serialisation time in the emitter. The rest of the document is still
// marshalled by yaml.v3; only slices of SpotPoint and GridPoint are written
// line by line here.
package yamlstream

import (
	"bufio"
	"bytes"
	"io"
	"math"
	"reflect"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/onohiroki/rayweaver/internal/types"
)

var (
	spotPointSliceType = reflect.TypeOf([]types.SpotPoint(nil))
	gridPointSliceType = reflect.TypeOf([]types.GridPoint(nil))
	float64SliceType   = reflect.TypeOf([]float64(nil))
	yamlMarshalerType  = reflect.TypeOf((*yaml.Marshaler)(nil)).Elem()
)

// Options configures optional streaming beyond the point arrays the pipeline
// commands always stream.
type Options struct {
	// StreamFloatSlices writes []float64 sequences element by element. Used by
	// the full PSF --yaml files whose intensity and field-component arrays can
	// hold tens of thousands of floats.
	StreamFloatSlices bool
}

const spaces = "                                                                "

// Encode writes v as YAML to w. Values that contain no streamed point slices
// are delegated to yaml.Marshal unchanged.
func Encode(w io.Writer, v any) error {
	return EncodeWithOptions(w, v, Options{})
}

// EncodeWithOptions is Encode with optional streaming of additional large
// sequences such as []float64 arrays.
func EncodeWithOptions(w io.Writer, v any, opts Options) error {
	enc := &Encoder{
		streamFloats: opts.StreamFloatSlices,
		memo:         make(map[reflect.Type]bool),
		visiting:     make(map[reflect.Type]bool),
	}
	rv := reflect.ValueOf(v)
	if !rv.IsValid() || !enc.containsStream(rv.Type()) {
		data, err := yaml.Marshal(v)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	enc.w = bufio.NewWriterSize(w, 64*1024)
	if err := enc.encodeRoot(v); err != nil {
		return err
	}
	return enc.w.Flush()
}

// Marshal is Encode returning the YAML bytes.
func Marshal(v any) ([]byte, error) {
	return MarshalWithOptions(v, Options{})
}

// MarshalWithOptions is EncodeWithOptions returning the YAML bytes.
func MarshalWithOptions(v any, opts Options) ([]byte, error) {
	var buf bytes.Buffer
	if err := EncodeWithOptions(&buf, v, opts); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Encoder holds the buffered writer and the type-inspection memo used while
// walking an Output document.
type Encoder struct {
	w            *bufio.Writer
	scratch      []byte
	streamFloats bool
	memo         map[reflect.Type]bool
	visiting     map[reflect.Type]bool
}

func (e *Encoder) encodeRoot(v any) error {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() || !e.containsStream(rv.Type()) {
		data, err := yaml.Marshal(v)
		if err != nil {
			return err
		}
		_, err = e.w.Write(data)
		return err
	}
	for rv.Kind() == reflect.Ptr || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			data, err := yaml.Marshal(v)
			if err != nil {
				return err
			}
			_, err = e.w.Write(data)
			return err
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Struct:
		_, err := e.emitStructFields(rv, 0, false)
		return err
	case reflect.Slice, reflect.Array:
		return e.emitSlice(rv, 0)
	default:
		data, err := yaml.Marshal(v)
		if err != nil {
			return err
		}
		_, err = e.w.Write(data)
		return err
	}
}

// containsStream reports whether a value of type t contains one of the point
// slices that should be streamed.
func (e *Encoder) containsStream(t reflect.Type) bool {
	if t == nil {
		return false
	}
	if v, ok := e.memo[t]; ok {
		return v
	}
	if e.visiting[t] {
		return false
	}
	e.visiting[t] = true
	res := e.containsStreamType(t)
	delete(e.visiting, t)
	e.memo[t] = res
	return res
}

func (e *Encoder) containsStreamType(t reflect.Type) bool {
	if t == spotPointSliceType || t == gridPointSliceType {
		return true
	}
	if e.streamFloats && t == float64SliceType {
		return true
	}
	if t.Implements(yamlMarshalerType) {
		return false
	}
	if t.Kind() != reflect.Ptr && t.Kind() != reflect.Interface && reflect.PointerTo(t).Implements(yamlMarshalerType) {
		return false
	}
	switch t.Kind() {
	case reflect.Ptr, reflect.Slice, reflect.Array, reflect.Map:
		return e.containsStream(t.Elem())
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if f.PkgPath != "" {
				continue
			}
			tag := f.Tag.Get("yaml")
			if tag == "-" {
				continue
			}
			if e.containsStream(f.Type) {
				return true
			}
		}
	}
	return false
}

// emitStructFields emits a struct mapping's fields in declaration order. When
// firstInSeq is true the first emitted field is written after a sequence item
// dash at keyIndent-2 and the remaining fields align at keyIndent.
func (e *Encoder) emitStructFields(v reflect.Value, keyIndent int, firstInSeq bool) (bool, error) {
	t := v.Type()
	first := firstInSeq
	emitted := false
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" {
			continue
		}
		tag := f.Tag.Get("yaml")
		if tag == "-" {
			continue
		}
		name, opts := parseTag(tag)
		fv := v.Field(i)
		if opts.has("inline") {
			iv := fv
			for iv.Kind() == reflect.Ptr || iv.Kind() == reflect.Interface {
				if iv.IsNil() {
					break
				}
				iv = iv.Elem()
			}
			if iv.Kind() == reflect.Struct {
				n, err := e.emitStructFields(iv, keyIndent, first)
				if err != nil {
					return false, err
				}
				if n {
					first = false
					emitted = true
				}
			}
			continue
		}
		if opts.has("omitempty") && isZero(fv) {
			continue
		}
		if name == "" {
			name = strings.ToLower(f.Name)
		}
		if err := e.emitField(name, fv, keyIndent, first); err != nil {
			return false, err
		}
		first = false
		emitted = true
	}
	return emitted, nil
}

func (e *Encoder) emitField(key string, v reflect.Value, keyIndent int, firstInSeq bool) error {
	if e.containsStream(v.Type()) {
		// Unwrap pointers/interfaces; a nil value has no content to stream.
		rv := v
		for rv.Kind() == reflect.Ptr || rv.Kind() == reflect.Interface {
			if rv.IsNil() {
				prefix := keyIndent
				if firstInSeq {
					prefix = keyIndent - 2
				}
				e.writeIndent(prefix)
				if firstInSeq {
					_, _ = e.w.WriteString("- ")
				}
				_, _ = e.w.WriteString(key)
				_, _ = e.w.WriteString(": null\n")
				return nil
			}
			rv = rv.Elem()
		}
		if rv.Kind() != reflect.Struct && rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
			// A stream-bearing map or unexpected kind falls back to
			// yaml.Marshal for this field only.
			return e.writeLeafField(key, v, keyIndent, firstInSeq)
		}
		e.writeKeyLine(key, keyIndent, firstInSeq)
		switch rv.Kind() {
		case reflect.Struct:
			_, _ = e.w.WriteString(":\n")
			_, err := e.emitStructFields(rv, keyIndent+4, false)
			return err
		case reflect.Slice, reflect.Array:
			if rv.Len() == 0 {
				_, _ = e.w.WriteString(": []\n")
				return nil
			}
			_, _ = e.w.WriteString(":\n")
			return e.emitSlice(rv, keyIndent+4)
		}
		return nil
	}
	return e.writeLeafField(key, v, keyIndent, firstInSeq)
}

// writeLeafField marshals one key/value pair through yaml.v3 and indents the
// resulting block to the current mapping level. This preserves every custom
// MarshalYAML method for non-point parts of the document.
func (e *Encoder) writeLeafField(key string, v reflect.Value, keyIndent int, firstInSeq bool) error {
	block, err := yaml.Marshal(map[string]any{key: v.Interface()})
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimSuffix(string(block), "\n"), "\n")
	for i, line := range lines {
		if i == 0 {
			if firstInSeq {
				e.writeIndent(keyIndent - 2)
				_, _ = e.w.WriteString("- ")
			} else {
				e.writeIndent(keyIndent)
			}
			_, _ = e.w.WriteString(line)
		} else {
			e.writeIndent(keyIndent)
			_, _ = e.w.WriteString(line)
		}
		_ = e.w.WriteByte('\n')
	}
	return nil
}

func (e *Encoder) emitSlice(v reflect.Value, indent int) error {
	switch v.Type() {
	case spotPointSliceType:
		return e.emitSpotPoints(v.Interface().([]types.SpotPoint), indent)
	case gridPointSliceType:
		return e.emitGridPoints(v.Interface().([]types.GridPoint), indent)
	case float64SliceType:
		if e.streamFloats {
			return e.emitFloat64Slice(v.Interface().([]float64), indent)
		}
	}
	for i := 0; i < v.Len(); i++ {
		item := v.Index(i)
		for item.Kind() == reflect.Ptr || item.Kind() == reflect.Interface {
			if item.IsNil() {
				break
			}
			item = item.Elem()
		}
		if item.Kind() == reflect.Struct && e.containsStream(item.Type()) {
			if _, err := e.emitStructFields(item, indent+2, true); err != nil {
				return err
			}
			continue
		}
		// Fallback for an unexpected non-struct element: marshal it alone.
		block, err := yaml.Marshal(item.Interface())
		if err != nil {
			return err
		}
		lines := strings.Split(strings.TrimSuffix(string(block), "\n"), "\n")
		for i, line := range lines {
			if i == 0 {
				e.writeIndent(indent)
				_, _ = e.w.WriteString("- ")
			} else {
				e.writeIndent(indent + 2)
			}
			_, _ = e.w.WriteString(line)
			_ = e.w.WriteByte('\n')
		}
	}
	return nil
}

func (e *Encoder) emitFloat64Slice(values []float64, indent int) error {
	ind := indentSpaces(indent)
	for _, f := range values {
		e.scratch = e.scratch[:0]
		e.scratch = append(e.scratch, ind...)
		e.scratch = append(e.scratch, "- "...)
		e.scratch = appendFloat(e.scratch, f)
		e.scratch = append(e.scratch, '\n')
		if _, err := e.w.Write(e.scratch); err != nil {
			return err
		}
	}
	return nil
}

func (e *Encoder) emitSpotPoints(points []types.SpotPoint, indent int) error {
	ind := spaces[:min(indent, len(spaces))]
	ind2 := spaces[:min(indent+2, len(spaces))]
	if indent > len(spaces) || indent+2 > len(spaces) {
		// Extremely nested point arrays are not expected, but keep the writer
		// correct for any depth.
		ind = strings.Repeat(" ", indent)
		ind2 = strings.Repeat(" ", indent+2)
	}
	for _, p := range points {
		e.scratch = e.scratch[:0]
		e.scratch = append(e.scratch, ind...)
		e.scratch = append(e.scratch, "- x: "...)
		e.scratch = appendFloat(e.scratch, p.X)
		e.scratch = append(e.scratch, '\n')
		e.scratch = append(e.scratch, ind2...)
		e.scratch = append(e.scratch, `"y": `...)
		e.scratch = appendFloat(e.scratch, p.Y)
		e.scratch = append(e.scratch, '\n')
		if _, err := e.w.Write(e.scratch); err != nil {
			return err
		}
	}
	return nil
}

func (e *Encoder) emitGridPoints(points []types.GridPoint, indent int) error {
	ind := spaces[:min(indent, len(spaces))]
	ind2 := spaces[:min(indent+2, len(spaces))]
	if indent > len(spaces) || indent+2 > len(spaces) {
		ind = strings.Repeat(" ", indent)
		ind2 = strings.Repeat(" ", indent+2)
	}
	for i := range points {
		gp := &points[i]
		e.scratch = e.scratch[:0]
		e.scratch = append(e.scratch, ind...)
		e.scratch = append(e.scratch, "- pupil_x: "...)
		e.scratch = appendFloat(e.scratch, gp.PupilX)
		e.scratch = append(e.scratch, '\n')
		e.scratch = append(e.scratch, ind2...)
		e.scratch = append(e.scratch, "pupil_y: "...)
		e.scratch = appendFloat(e.scratch, gp.PupilY)
		e.scratch = append(e.scratch, '\n')
		e.scratch = append(e.scratch, ind2...)
		e.scratch = append(e.scratch, "image_x: "...)
		e.scratch = appendFloatPtr(e.scratch, gp.ImageX)
		e.scratch = append(e.scratch, '\n')
		e.scratch = append(e.scratch, ind2...)
		e.scratch = append(e.scratch, "image_y: "...)
		e.scratch = appendFloatPtr(e.scratch, gp.ImageY)
		e.scratch = append(e.scratch, '\n')
		e.scratch = append(e.scratch, ind2...)
		e.scratch = append(e.scratch, "intensity: "...)
		e.scratch = appendFloat(e.scratch, gp.Intensity)
		e.scratch = append(e.scratch, '\n')
		if gp.OPL != 0 {
			e.scratch = append(e.scratch, ind2...)
			e.scratch = append(e.scratch, "opl: "...)
			e.scratch = appendFloat(e.scratch, gp.OPL)
			e.scratch = append(e.scratch, '\n')
		}
		if gp.ErrorCode != "" {
			e.scratch = append(e.scratch, ind2...)
			e.scratch = append(e.scratch, "error_code: "...)
			e.scratch = appendYAMLString(e.scratch, gp.ErrorCode)
			e.scratch = append(e.scratch, '\n')
		}
		if gp.ErrorSurface != 0 {
			e.scratch = append(e.scratch, ind2...)
			e.scratch = append(e.scratch, "error_surface: "...)
			e.scratch = strconv.AppendInt(e.scratch, int64(gp.ErrorSurface), 10)
			e.scratch = append(e.scratch, '\n')
		}
		if _, err := e.w.Write(e.scratch); err != nil {
			return err
		}
	}
	return nil
}

func (e *Encoder) writeKeyLine(key string, keyIndent int, firstInSeq bool) {
	if firstInSeq {
		e.writeIndent(keyIndent - 2)
		_, _ = e.w.WriteString("- ")
	} else {
		e.writeIndent(keyIndent)
	}
	_, _ = e.w.WriteString(key)
}

func (e *Encoder) writeIndent(n int) {
	if n <= 0 {
		return
	}
	for n > len(spaces) {
		_, _ = e.w.WriteString(spaces)
		n -= len(spaces)
	}
	_, _ = e.w.WriteString(spaces[:n])
}

func indentSpaces(n int) string {
	if n <= 0 {
		return ""
	}
	if n <= len(spaces) {
		return spaces[:n]
	}
	return strings.Repeat(" ", n)
}

func appendFloat(dst []byte, f float64) []byte {
	switch {
	case math.IsNaN(f):
		return append(dst, ".nan"...)
	case math.IsInf(f, 1):
		return append(dst, ".inf"...)
	case math.IsInf(f, -1):
		return append(dst, "-.inf"...)
	default:
		return strconv.AppendFloat(dst, f, 'g', -1, 64)
	}
}

func appendFloatPtr(dst []byte, p *float64) []byte {
	if p == nil {
		return append(dst, "null"...)
	}
	return appendFloat(dst, *p)
}

func appendYAMLString(dst []byte, s string) []byte {
	if s == "" {
		return append(dst, `""`...)
	}
	plain := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.' || c == '/') {
			plain = false
			break
		}
	}
	if plain && !isOldBool(s) {
		return append(dst, s...)
	}
	return append(dst, strconv.Quote(s)...)
}

func isOldBool(s string) bool {
	switch s {
	case "y", "Y", "yes", "Yes", "YES", "on", "On", "ON",
		"n", "N", "no", "No", "NO", "off", "Off", "OFF":
		return true
	}
	return false
}

type tagOptions []string

func parseTag(tag string) (string, tagOptions) {
	if tag == "" {
		return "", nil
	}
	parts := strings.Split(tag, ",")
	return parts[0], tagOptions(parts[1:])
}

func (o tagOptions) has(name string) bool {
	for _, s := range o {
		if s == name {
			return true
		}
	}
	return false
}

// isZero mirrors yaml.v3's omitempty test.
func isZero(v reflect.Value) bool {
	if !v.IsValid() {
		return true
	}
	if z, ok := v.Interface().(interface{ IsZero() bool }); ok {
		switch v.Kind() {
		case reflect.Ptr, reflect.Interface:
			if v.IsNil() {
				return true
			}
		}
		return z.IsZero()
	}
	switch v.Kind() {
	case reflect.String:
		return len(v.String()) == 0
	case reflect.Interface, reflect.Ptr:
		return v.IsNil()
	case reflect.Slice, reflect.Map:
		return v.Len() == 0
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v.Uint() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Struct:
		for i := v.NumField() - 1; i >= 0; i-- {
			if v.Type().Field(i).PkgPath != "" {
				continue
			}
			if !isZero(v.Field(i)) {
				return false
			}
		}
		return true
	}
	return false
}
