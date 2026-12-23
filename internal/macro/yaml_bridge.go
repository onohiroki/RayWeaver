package macro

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// yamlToTaggedJSON converts a YAML document into a JSON-compatible tree whose
// mapping order is preserved explicitly as arrays. The Ruby prelude decodes the
// tags into Hashes in pair order, avoiding Go map iteration/sorting.
//
// Tags: ["map", [[key, value], ...]], ["seq", [value, ...]],
// ["str", s], ["int", decimal], ["float", text], ["bool", b], ["null"].
func yamlToTaggedJSON(data []byte) (string, error) {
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
	if err := writeNodeTaggedJSON(&buf, root); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func writeNodeTaggedJSON(buf *bytes.Buffer, n *yaml.Node) error {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	if n == nil {
		buf.WriteString(`["null"]`)
		return nil
	}
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			buf.WriteString(`["null"]`)
			return nil
		}
		return writeNodeTaggedJSON(buf, n.Content[0])
	case yaml.MappingNode:
		buf.WriteString(`["map",[`)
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
			kb, _ := json.Marshal(key.Value)
			buf.WriteString(`[`)
			buf.Write(kb)
			buf.WriteByte(',')
			if err := writeNodeTaggedJSON(buf, n.Content[i+1]); err != nil {
				return err
			}
			buf.WriteByte(']')
		}
		buf.WriteString(`]]`)
		return nil
	case yaml.SequenceNode:
		buf.WriteString(`["seq",[`)
		for i, child := range n.Content {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeNodeTaggedJSON(buf, child); err != nil {
				return err
			}
		}
		buf.WriteString(`]]`)
		return nil
	case yaml.ScalarNode:
		return writeScalarTaggedJSON(buf, n)
	default:
		return fmt.Errorf("unsupported YAML node kind %d", n.Kind)
	}
}

func writeScalarTaggedJSON(buf *bytes.Buffer, n *yaml.Node) error {
	val := n.Value
	switch n.ShortTag() {
	case "!!null":
		buf.WriteString(`["null"]`)
	case "!!bool":
		if strings.EqualFold(val, "true") {
			buf.WriteString(`["bool",true]`)
		} else {
			buf.WriteString(`["bool",false]`)
		}
	case "!!int":
		dec, err := yamlIntDecimal(val)
		if err != nil {
			return err
		}
		buf.WriteString(`["int",`)
		b, _ := json.Marshal(dec)
		buf.Write(b)
		buf.WriteByte(']')
	case "!!float":
		norm, ok := normalizeYAMLFloat(val)
		if !ok {
			return fmt.Errorf("invalid YAML float %q", val)
		}
		buf.WriteString(`["float",`)
		b, _ := json.Marshal(norm)
		buf.Write(b)
		buf.WriteByte(']')
	case "!!str":
		buf.WriteString(`["str",`)
		b, _ := json.Marshal(val)
		buf.Write(b)
		buf.WriteByte(']')
	default:
		// Unknown/timestamp/binary tags are treated as plain strings: the
		// macro contract accepts only safe data types.
		buf.WriteString(`["str",`)
		b, _ := json.Marshal(val)
		buf.Write(b)
		buf.WriteByte(']')
	}
	return nil
}

// normalizeYAMLFloat converts YAML's non-finite float spellings to the Go /
// Ruby JSON-friendly names accepted by strconv.ParseFloat and Float#to_s.
func normalizeYAMLFloat(val string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case ".inf", "+.inf", "inf", "+inf", "infinity", "+infinity":
		return "Infinity", true
	case "-.inf", "-inf", "-infinity":
		return "-Infinity", true
	case ".nan", "nan":
		return "NaN", true
	}
	if _, err := strconv.ParseFloat(val, 64); err != nil {
		return "", false
	}
	return val, true
}

func yamlIntDecimal(val string) (string, error) {
	clean := strings.ReplaceAll(val, "_", "")
	if i, err := strconv.ParseInt(clean, 0, 64); err == nil {
		return strconv.FormatInt(i, 10), nil
	}
	if b, ok := new(big.Int).SetString(clean, 0); ok {
		return b.String(), nil
	}
	return "", fmt.Errorf("invalid YAML integer %q", val)
}

// taggedJSONToYAML decodes the prelude's order-preserving tagged JSON tree and
// emits normalized YAML.
func taggedJSONToYAML(data []byte) (string, error) {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return "", err
	}
	node, err := taggedValueToNode(raw)
	if err != nil {
		return "", err
	}
	out, err := yaml.Marshal(node)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func taggedValueToNode(v any) (*yaml.Node, error) {
	arr, ok := v.([]any)
	if !ok || len(arr) == 0 {
		return nil, fmt.Errorf("invalid tagged YAML value")
	}
	tag, ok := arr[0].(string)
	if !ok {
		return nil, fmt.Errorf("invalid tagged YAML tag")
	}
	scalar := func(tag, value string) *yaml.Node {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
	}
	switch tag {
	case "null":
		return scalar("!!null", "null"), nil
	case "bool":
		if len(arr) != 2 {
			return nil, fmt.Errorf("invalid tagged bool")
		}
		b, ok := arr[1].(bool)
		if !ok {
			return nil, fmt.Errorf("invalid tagged bool value")
		}
		if b {
			return scalar("!!bool", "true"), nil
		}
		return scalar("!!bool", "false"), nil
	case "int":
		if len(arr) != 2 {
			return nil, fmt.Errorf("invalid tagged int")
		}
		s, ok := arr[1].(string)
		if !ok {
			return nil, fmt.Errorf("invalid tagged int value")
		}
		if _, err := yamlIntDecimal(s); err != nil {
			return nil, err
		}
		return scalar("!!int", s), nil
	case "float":
		if len(arr) != 2 {
			return nil, fmt.Errorf("invalid tagged float")
		}
		s, ok := arr[1].(string)
		if !ok {
			return nil, fmt.Errorf("invalid tagged float value")
		}
		norm, ok := normalizeYAMLFloat(s)
		if !ok {
			return nil, fmt.Errorf("invalid tagged float %q", s)
		}
		switch norm {
		case "Infinity":
			return scalar("!!float", ".inf"), nil
		case "-Infinity":
			return scalar("!!float", "-.inf"), nil
		case "NaN":
			return scalar("!!float", ".nan"), nil
		}
		if !strings.ContainsAny(norm, ".eE") {
			// Keep integral floats visibly floating in YAML.
			norm += ".0"
		}
		return scalar("!!float", norm), nil
	case "str":
		if len(arr) != 2 {
			return nil, fmt.Errorf("invalid tagged string")
		}
		s, ok := arr[1].(string)
		if !ok {
			return nil, fmt.Errorf("invalid tagged string value")
		}
		return scalar("!!str", s), nil
	case "seq":
		if len(arr) != 2 {
			return nil, fmt.Errorf("invalid tagged sequence")
		}
		items, ok := arr[1].([]any)
		if !ok {
			return nil, fmt.Errorf("invalid tagged sequence value")
		}
		n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, item := range items {
			child, err := taggedValueToNode(item)
			if err != nil {
				return nil, err
			}
			n.Content = append(n.Content, child)
		}
		return n, nil
	case "map":
		if len(arr) != 2 {
			return nil, fmt.Errorf("invalid tagged mapping")
		}
		pairs, ok := arr[1].([]any)
		if !ok {
			return nil, fmt.Errorf("invalid tagged mapping value")
		}
		n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, item := range pairs {
			pair, ok := item.([]any)
			if !ok || len(pair) != 2 {
				return nil, fmt.Errorf("invalid tagged mapping entry")
			}
			key, ok := pair[0].(string)
			if !ok {
				return nil, fmt.Errorf("invalid tagged mapping key")
			}
			value, err := taggedValueToNode(pair[1])
			if err != nil {
				return nil, err
			}
			n.Content = append(n.Content, scalar("!!str", key), value)
		}
		return n, nil
	default:
		return nil, fmt.Errorf("unknown tagged YAML kind %q", tag)
	}
}

// validateYAML checks that data is a well-formed YAML document without
// building the tagged JSON representation. It supports lazy Python Documents
// that keep large pipeline outputs as text and parse subtrees on demand.
func validateYAML(data []byte) error {
	var doc yaml.Node
	return yaml.Unmarshal(data, &doc)
}

// yamlGetTagged navigates a YAML document by a sequence of mapping keys and
// sequence indices, then encodes only the selected subtree as tagged JSON.
// It lets Python macros read small fields from huge documents without
// materializing the whole YAML tree in the mruby VM.
func yamlGetTagged(data []byte, path []string) (string, bool, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return "", false, err
	}
	current := &doc
	if current.Kind == yaml.DocumentNode {
		if len(current.Content) == 0 {
			current = nil
		} else {
			current = current.Content[0]
		}
	}
	for _, part := range path {
		if current == nil {
			return "", false, nil
		}
		for current.Kind == yaml.AliasNode {
			current = current.Alias
		}
		switch current.Kind {
		case yaml.MappingNode:
			found := false
			for i := 0; i+1 < len(current.Content); i += 2 {
				key := current.Content[i]
				for key != nil && key.Kind == yaml.AliasNode {
					key = key.Alias
				}
				if key != nil && key.Value == part {
					current = current.Content[i+1]
					found = true
					break
				}
			}
			if !found {
				return "", false, nil
			}
		case yaml.SequenceNode:
			index, err := strconv.Atoi(part)
			if err != nil || index < 0 || index >= len(current.Content) {
				return "", false, nil
			}
			current = current.Content[index]
		default:
			return "", false, nil
		}
	}
	if current == nil {
		return "", false, nil
	}
	var buf bytes.Buffer
	if err := writeNodeTaggedJSON(&buf, current); err != nil {
		return "", false, err
	}
	return buf.String(), true, nil
}
