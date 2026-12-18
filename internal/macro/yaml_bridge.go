package macro

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// yamlToJSON converts a YAML document into JSON while preserving mapping key
// order (JSON objects preserve insertion order through the Ruby JSON parser).
func yamlToJSON(data []byte) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return "", err
	}
	var root *yaml.Node
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		root = doc.Content[0]
	} else {
		root = &doc
	}
	var buf bytes.Buffer
	if err := writeNodeJSON(&buf, root); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func writeNodeJSON(buf *bytes.Buffer, n *yaml.Node) error {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	if n == nil {
		buf.WriteString("null")
		return nil
	}
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			buf.WriteString("null")
			return nil
		}
		return writeNodeJSON(buf, n.Content[0])
	case yaml.MappingNode:
		buf.WriteByte('{')
		for i := 0; i+1 < len(n.Content); i += 2 {
			if i > 0 {
				buf.WriteByte(',')
			}
			key := n.Content[i]
			for key != nil && key.Kind == yaml.AliasNode {
				key = key.Alias
			}
			if key == nil {
				return fmt.Errorf("yaml mapping key is nil")
			}
			keyStr := key.Value
			b, _ := json.Marshal(keyStr)
			buf.Write(b)
			buf.WriteByte(':')
			if err := writeNodeJSON(buf, n.Content[i+1]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
		return nil
	case yaml.SequenceNode:
		buf.WriteByte('[')
		for i, child := range n.Content {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeNodeJSON(buf, child); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	case yaml.ScalarNode:
		return writeScalarJSON(buf, n)
	default:
		return fmt.Errorf("unsupported YAML node kind %d", n.Kind)
	}
}

func writeScalarJSON(buf *bytes.Buffer, n *yaml.Node) error {
	tag := n.ShortTag()
	val := n.Value
	switch tag {
	case "!!null":
		buf.WriteString("null")
	case "!!bool":
		if strings.EqualFold(val, "true") {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case "!!int":
		if _, err := strconv.ParseInt(val, 0, 64); err == nil {
			buf.WriteString(val)
		} else {
			// Large integers are preserved as JSON numbers; Ruby JSON parses
			// them as arbitrary precision integers.
			buf.WriteString(val)
		}
	case "!!float":
		if _, err := strconv.ParseFloat(val, 64); err != nil {
			return fmt.Errorf("invalid YAML float %q", val)
		}
		buf.WriteString(val)
	case "!!str":
		b, _ := json.Marshal(val)
		buf.Write(b)
	default:
		// Unknown/timestamp/binary tags are treated as plain strings: the
		// macro contract accepts only safe data types.
		b, _ := json.Marshal(val)
		buf.Write(b)
	}
	return nil
}

// jsonToYAML decodes JSON preserving object key order and emits YAML.
func jsonToYAML(data []byte) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	val, err := decodeOrderedJSON(dec)
	if err != nil {
		return "", err
	}
	node, err := jsonValueToNode(val)
	if err != nil {
		return "", err
	}
	out, err := yaml.Marshal(node)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

type orderedObject struct {
	keys []string
	vals []any
}

func decodeOrderedJSON(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			obj := &orderedObject{}
			for dec.More() {
				kTok, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, ok := kTok.(string)
				if !ok {
					return nil, fmt.Errorf("JSON object key is not a string")
				}
				v, err := decodeOrderedJSON(dec)
				if err != nil {
					return nil, err
				}
				obj.keys = append(obj.keys, k)
				obj.vals = append(obj.vals, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return obj, nil
		case '[':
			arr := []any{}
			for dec.More() {
				v, err := decodeOrderedJSON(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return arr, nil
		default:
			return nil, fmt.Errorf("unexpected JSON delimiter %q", t)
		}
	case string, bool, nil, json.Number:
		return t, nil
	default:
		return nil, fmt.Errorf("unexpected JSON token %T", tok)
	}
}

func jsonValueToNode(v any) (*yaml.Node, error) {
	scalar := func(tag, value string) *yaml.Node {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
	}
	switch x := v.(type) {
	case *orderedObject:
		n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for i, k := range x.keys {
			kn := scalar("!!str", k)
			vn, err := jsonValueToNode(x.vals[i])
			if err != nil {
				return nil, err
			}
			n.Content = append(n.Content, kn, vn)
		}
		return n, nil
	case []any:
		n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, item := range x {
			child, err := jsonValueToNode(item)
			if err != nil {
				return nil, err
			}
			n.Content = append(n.Content, child)
		}
		return n, nil
	case string:
		return scalar("!!str", x), nil
	case bool:
		if x {
			return scalar("!!bool", "true"), nil
		}
		return scalar("!!bool", "false"), nil
	case nil:
		return scalar("!!null", "null"), nil
	case json.Number:
		s := x.String()
		if strings.ContainsAny(s, ".eE") {
			return scalar("!!float", s), nil
		}
		return scalar("!!int", s), nil
	case float64:
		return scalar("!!float", strconv.FormatFloat(x, 'g', -1, 64)), nil
	default:
		return nil, fmt.Errorf("unsupported JSON value %T", v)
	}
}
