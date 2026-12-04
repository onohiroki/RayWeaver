package svgmeta

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	Namespace  = "https://github.com/onohiroki/RayWeaver/ns/1"
	FormatYAML = "yaml"
	StyleFlow  = "flow"
	RoleInput  = "input"
)

// PlotMeta records the plot settings that produced an SVG. It is informational;
// auto-applying it on re-input is intentionally not supported.
type PlotMeta struct {
	SchemaVersion   int
	CreatedAt       string
	RayweaveVersion string
	Attrs           map[string]string
}

// Document is the embedded payload extracted from an SVG.
type Document struct {
	YAML        []byte
	Comments    []string
	Plot        PlotMeta
	shaMismatch *hashMismatch
}

type hashMismatch struct {
	want string
	got  string
}

// HashWarning returns a warning message when the embedded document's sha256 did
// not match, or "" when it matched or was absent.
func (d Document) HashWarning() string {
	if d.shaMismatch == nil {
		return ""
	}
	return fmt.Sprintf("embedded document sha256 mismatch (want %s, got %s); the SVG may have been modified after generation", d.shaMismatch.want, d.shaMismatch.got)
}

// LooksLikeXML reports whether data begins with '<' after an optional UTF-8 BOM
// and leading ASCII whitespace. It is the cheap discriminator between a RayWeaver
// YAML/JSON document and an SVG container.
func LooksLikeXML(data []byte) bool {
	b := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	b = bytes.TrimLeft(b, " \t\r\n")
	return len(b) > 0 && b[0] == '<'
}

// SHA256Hex returns the lower-case hex SHA-256 digest of b.
func SHA256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func isXMLChar(r rune) bool {
	// XML 1.0 Char production.
	return r == 0x09 || r == 0x0A || r == 0x0D ||
		(r >= 0x20 && r <= 0xD7FF) ||
		(r >= 0xE000 && r <= 0xFFFD) ||
		(r >= 0x10000 && r <= 0x10FFFF)
}

func utf8DecodeRune(s []byte) (rune, int) {
	if len(s) == 0 {
		return '\uFFFD', 0
	}
	c := s[0]
	if c < 0x80 {
		return rune(c), 1
	}
	var size int
	var min rune
	var r rune
	switch {
	case c&0xE0 == 0xC0:
		size, min, r = 2, 0x80, rune(c&0x1F)
	case c&0xF0 == 0xE0:
		size, min, r = 3, 0x800, rune(c&0x0F)
	case c&0xF8 == 0xF0:
		size, min, r = 4, 0x10000, rune(c&0x07)
	default:
		return '\uFFFD', 1
	}
	if len(s) < size {
		return '\uFFFD', 1
	}
	for j := 1; j < size; j++ {
		cc := s[j]
		if cc&0xC0 != 0x80 {
			return '\uFFFD', 1
		}
		r = r<<6 | rune(cc&0x3F)
	}
	if r < min || r > 0x10FFFF || (r >= 0xD800 && r <= 0xDFFF) {
		return '\uFFFD', 1
	}
	return r, size
}

func sanitizeXMLBytes(s []byte) ([]byte, int) {
	// Replace invalid XML 1.0 chars with U+FFFD. Newline/tab/CR are kept.
	out := make([]byte, 0, len(s))
	replaced := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c == '\t' || c == '\n' || c == '\r' {
			out = append(out, c)
			i++
			continue
		}
		if c < 0x20 {
			out = append(out, []byte(string('\uFFFD'))...)
			replaced++
			i++
			continue
		}
		if c < 0x80 {
			out = append(out, c)
			i++
			continue
		}
		r, size := utf8DecodeRune(s[i:])
		if r == '\uFFFD' && size == 1 {
			out = append(out, []byte(string('\uFFFD'))...)
			replaced++
			i++
			continue
		}
		if !isXMLChar(r) {
			out = append(out, []byte(string('\uFFFD'))...)
			replaced++
			i += size
			continue
		}
		out = append(out, s[i:i+size]...)
		i += size
	}
	return out, replaced
}

// EscapeText escapes text for an XML text node. It replaces only &, <, > (and
// CR, and XML 1.0-invalid control characters). LF and TAB are preserved
// literally so xml:space="preserve" keeps the payload readable.
func EscapeText(s []byte) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		switch c {
		case '&':
			b.WriteString("&amp;")
			i++
			continue
		case '<':
			b.WriteString("&lt;")
			i++
			continue
		case '>':
			b.WriteString("&gt;")
			i++
			continue
		case '\n', '\t':
			b.WriteByte(c)
			i++
			continue
		case '\r':
			b.WriteString("&#13;")
			i++
			continue
		}
		if c < 0x20 {
			b.WriteRune('\uFFFD')
			i++
			continue
		}
		if c < 0x80 {
			b.WriteByte(c)
			i++
			continue
		}
		r, size := utf8DecodeRune(s[i:])
		if (r == '\uFFFD' && size == 1) || !isXMLChar(r) {
			b.WriteRune('\uFFFD')
			i += size
			continue
		}
		b.WriteRune(r)
		i += size
	}
	return b.String()
}

func escapeAttr(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\n':
			b.WriteString("&#10;")
		case '\r':
			b.WriteString("&#13;")
		case '\t':
			b.WriteString("&#9;")
		default:
			if !isXMLChar(r) {
				b.WriteRune('\uFFFD')
			} else {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

type commentCollector struct {
	list []string
}

func (c *commentCollector) add(s string) {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return
	}
	// Head/foot comments may contain multiple lines joined by '\n'.
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimRight(line, "\r")
		line = stripCommentMarker(line)
		c.list = append(c.list, line)
	}
}

// stripCommentMarker removes a leading YAML comment marker ('#' and one optional
// following space). yaml.v3 stores comment text including the marker.
func stripCommentMarker(s string) string {
	if strings.HasPrefix(s, "# ") {
		return s[2:]
	}
	if strings.HasPrefix(s, "#") {
		return s[1:]
	}
	return s
}

// FlowYAML converts YAML bytes to a flow-style YAML form and returns the
// collected comment bodies (without '#', in document order). The conversion is
// deterministic for the same input.
func FlowYAML(data []byte) ([]byte, []string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, fmt.Errorf("parse YAML for flow encoding: %w", err)
	}
	var cc commentCollector
	collectAndNormalize(&doc, &cc)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		_ = enc.Close()
		return nil, nil, fmt.Errorf("encode flow YAML: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, nil, fmt.Errorf("close flow YAML encoder: %w", err)
	}
	return buf.Bytes(), cc.list, nil
}

func collectAndNormalize(n *yaml.Node, cc *commentCollector) {
	if n == nil {
		return
	}
	cc.add(n.HeadComment)
	cc.add(n.LineComment)
	cc.add(n.FootComment)
	n.HeadComment = ""
	n.LineComment = ""
	n.FootComment = ""

	switch n.Kind {
	case yaml.DocumentNode, yaml.MappingNode, yaml.SequenceNode:
		if n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode {
			n.Style = yaml.FlowStyle
		}
		for _, c := range n.Content {
			collectAndNormalize(c, cc)
		}
	case yaml.ScalarNode:
		// Block scalars cannot appear inside flow collections; force them to a
		// quoted scalar style. Keep tags so explicit typing is not lost.
		if n.Style&yaml.LiteralStyle != 0 || n.Style&yaml.FoldedStyle != 0 {
			n.Style = yaml.DoubleQuotedStyle
		}
	case yaml.AliasNode:
		// nothing
	}
}

func isRW(n xml.Name, local string) bool {
	if n.Local != local {
		return false
	}
	// Accept proper namespace, no namespace (tolerant), or the literal prefix
	// produced when xmlns:rw was declared only on a sibling element.
	return n.Space == Namespace || n.Space == "" || n.Space == "rw"
}
func isDoc(n xml.Name) bool      { return isRW(n, "document") }
func isComments(n xml.Name) bool { return isRW(n, "comments") }
func isComment(n xml.Name) bool  { return isRW(n, "comment") }

// Extract reads an SVG/XML container and returns the embedded RayWeaver
// document. It returns an error when the input has no embedded document or the
// document is malformed.
func Extract(data []byte) (Document, error) {
	b := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	dec := xml.NewDecoder(bytes.NewReader(b))

	var (
		found    bool
		doc      Document
		docText  strings.Builder
		inDoc    bool
		inComms  bool
		inComm   bool
		commText strings.Builder
		shaWant  string
		format   string
	)
	for {
		tok, err := dec.Token()
		if err != nil {
			if err == io.EOF {
				break
			}
			return Document{}, fmt.Errorf("parse SVG/XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch {
			case isDoc(t.Name):
				if found {
					return Document{}, fmt.Errorf("SVG contains multiple embedded RayWeaver documents")
				}
				found = true
				inDoc = true
				docText.Reset()
				shaWant = ""
				format = ""
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "sha256":
						shaWant = strings.TrimSpace(a.Value)
					case "format":
						format = a.Value
					}
				}
			case isComments(t.Name):
				inComms = true
			case inComms && isComment(t.Name):
				inComm = true
				commText.Reset()
			case inDoc:
				return Document{}, fmt.Errorf("embedded document contains unexpected element <%s>", t.Name.Local)
			}
		case xml.CharData:
			if inDoc {
				docText.Write([]byte(t))
			} else if inComm {
				commText.Write([]byte(t))
			}
		case xml.EndElement:
			switch {
			case inDoc && isDoc(t.Name):
				inDoc = false
				payload := []byte(docText.String())
				if format != "" && format != FormatYAML {
					return Document{}, fmt.Errorf("embedded document has unsupported format %q (expected %q)", format, FormatYAML)
				}
				if shaWant != "" {
					got := SHA256Hex(payload)
					if !strings.EqualFold(got, shaWant) {
						doc.shaMismatch = &hashMismatch{want: shaWant, got: got}
					}
				}
				doc.YAML = payload
			case inComm && isComment(t.Name):
				inComm = false
				doc.Comments = append(doc.Comments, commText.String())
			case inComms && isComments(t.Name):
				inComms = false
			}
		}
	}
	if !found {
		return Document{}, fmt.Errorf("input is SVG but carries no embedded RayWeaver document (write the SVG with `plot --embed-document`; an SVG optimiser such as svgo removes <metadata> by default)")
	}
	if len(bytes.TrimSpace(doc.YAML)) == 0 {
		return Document{}, fmt.Errorf("embedded RayWeaver document is empty")
	}
	return doc, nil
}

// EncodeMeta renders the <metadata>...</metadata> block containing the embedded
// document, optional comments, and optional plot metadata. sourceYAML is the
// original YAML bytes (comments preserved) as received by plot.
// EncodeMeta renders the <metadata>...</metadata> block containing the embedded
// document, optional comments, and optional plot metadata. sourceYAML is the
// original YAML bytes (comments preserved) as received by plot.
func EncodeMeta(sourceYAML []byte, comments []string, plot PlotMeta) (string, error) {
	flow, extracted, err := FlowYAML(sourceYAML)
	if err != nil {
		return "", err
	}
	// Prefer comments passed in (re-embedding from an SVG input); fall back to
	// comments extracted from sourceYAML.
	useComments := comments
	if len(useComments) == 0 {
		useComments = extracted
	}

	// Sanitize for XML 1.0 and compute hash over the sanitized payload.
	sanitized, replaced := sanitizeXMLBytes(flow)
	if replaced > 0 {
		fmt.Fprintf(os.Stderr, "rayweave[plot]: Warning: embedded document contained %d XML-invalid character(s); replaced with U+FFFD\n", replaced)
	}
	sha := SHA256Hex(sanitized)
	escaped := EscapeText(sanitized)

	var b strings.Builder
	b.WriteString("\n<metadata xmlns:rw=\"")
	b.WriteString(Namespace)
	b.WriteString("\">")
	b.WriteString("\n  <rw:document format=\"")
	b.WriteString(FormatYAML)
	b.WriteString("\" style=\"")
	b.WriteString(StyleFlow)
	b.WriteString("\" role=\"")
	b.WriteString(RoleInput)
	b.WriteString("\" xml:space=\"preserve\" sha256=\"")
	b.WriteString(sha)
	b.WriteString("\">")
	b.WriteString(escaped)
	b.WriteString("</rw:document>")

	if len(useComments) > 0 {
		b.WriteString("\n  <rw:comments>")
		for _, c := range useComments {
			cb, _ := sanitizeXMLBytes([]byte(c))
			b.WriteString("\n    <rw:comment>")
			b.WriteString(EscapeText(cb))
			b.WriteString("</rw:comment>")
		}
		b.WriteString("\n  </rw:comments>")
	}

	if len(plot.Attrs) > 0 || plot.CreatedAt != "" || plot.RayweaveVersion != "" {
		b.WriteString("\n  <rw:plot")
		if plot.SchemaVersion > 0 {
			b.WriteString(" schema-version=\"")
			b.WriteString(strconv.Itoa(plot.SchemaVersion))
			b.WriteString("\"")
		}
		if plot.CreatedAt != "" {
			b.WriteString(" created-at=\"")
			b.WriteString(escapeAttr(plot.CreatedAt))
			b.WriteString("\"")
		}
		if plot.RayweaveVersion != "" {
			b.WriteString(" rayweave-version=\"")
			b.WriteString(escapeAttr(plot.RayweaveVersion))
			b.WriteString("\"")
		}
		// Stable order for deterministic output.
		keys := make([]string, 0, len(plot.Attrs))
		for k := range plot.Attrs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteString(" ")
			b.WriteString(k)
			b.WriteString("=\"")
			b.WriteString(escapeAttr(plot.Attrs[k]))
			b.WriteString("\"")
		}
		b.WriteString("/>")
	}

	b.WriteString("\n</metadata>")
	return b.String(), nil
}
