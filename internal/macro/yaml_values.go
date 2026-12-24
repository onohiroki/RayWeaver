package macro

import (
	"context"
	"crypto/sha256"
	"fmt"
	"hash"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/onohiroki/go-mrbvm/mrbvm"
	"gopkg.in/yaml.v3"
)

// yamlToMRBVM parses a YAML document directly into mruby Hash/Array/scalar
// values. Mapping order is preserved and keys are stringified like the old
// tagged-JSON bridge.
func yamlToMRBVM(ctx context.Context, s *mrbvm.State, data []byte) (mrbvm.Value, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return mrbvm.Nil, err
	}
	return yamlNodeToMRBVM(ctx, s, &doc)
}

func yamlNodeToMRBVM(ctx context.Context, s *mrbvm.State, n *yaml.Node) (mrbvm.Value, error) {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	if n == nil {
		return mrbvm.Nil, nil
	}
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return mrbvm.Nil, nil
		}
		return yamlNodeToMRBVM(ctx, s, n.Content[0])
	case yaml.MappingNode:
		entries := make([]mrbvm.HashEntry, 0, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := n.Content[i]
			for key != nil && key.Kind == yaml.AliasNode {
				key = key.Alias
			}
			if key == nil {
				return mrbvm.Nil, fmt.Errorf("yaml mapping key is nil")
			}
			value, err := yamlNodeToMRBVM(ctx, s, n.Content[i+1])
			if err != nil {
				return mrbvm.Nil, err
			}
			entries = append(entries, mrbvm.HashEntry{
				Key:   mrbvm.StringValue(key.Value),
				Value: value,
			})
		}
		return s.NewHash(ctx, entries)
	case yaml.SequenceNode:
		items := make([]mrbvm.Value, len(n.Content))
		for i, child := range n.Content {
			value, err := yamlNodeToMRBVM(ctx, s, child)
			if err != nil {
				return mrbvm.Nil, err
			}
			items[i] = value
		}
		return mrbvm.ArrayValue(items), nil
	case yaml.ScalarNode:
		return yamlScalarToMRBVM(n)
	default:
		return mrbvm.Nil, fmt.Errorf("unsupported YAML node kind %d", n.Kind)
	}
}

func yamlScalarToMRBVM(n *yaml.Node) (mrbvm.Value, error) {
	val := n.Value
	switch n.ShortTag() {
	case "!!null":
		return mrbvm.Nil, nil
	case "!!bool":
		return mrbvm.BoolValue(strings.EqualFold(val, "true")), nil
	case "!!int":
		dec, err := yamlIntDecimal(val)
		if err != nil {
			return mrbvm.Nil, err
		}
		bi, ok := new(big.Int).SetString(dec, 10)
		if !ok {
			return mrbvm.Nil, fmt.Errorf("invalid YAML integer %q", val)
		}
		if bi.IsInt64() {
			return mrbvm.IntValue(bi.Int64()), nil
		}
		return mrbvm.BigIntValue(bi), nil
	case "!!float":
		norm, ok := normalizeYAMLFloat(val)
		if !ok {
			return mrbvm.Nil, fmt.Errorf("invalid YAML float %q", val)
		}
		switch norm {
		case "Infinity":
			return mrbvm.FloatValue(math.Inf(1)), nil
		case "-Infinity":
			return mrbvm.FloatValue(math.Inf(-1)), nil
		case "NaN":
			return mrbvm.FloatValue(math.NaN()), nil
		}
		f, err := strconv.ParseFloat(norm, 64)
		if err != nil {
			return mrbvm.Nil, fmt.Errorf("invalid YAML float %q", val)
		}
		return mrbvm.FloatValue(f), nil
	default:
		// Unknown/timestamp/binary tags are treated as plain strings: the
		// macro contract accepts only safe data types.
		return mrbvm.StringValue(val), nil
	}
}

func yamlScalarNode(tag, value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
}

// mrbvmToYAML converts a Ruby value tree directly into normalized YAML. It
// mirrors the Ruby prelude's old normalize_value + encode_yaml_value contract:
// Symbols become Strings, mapping keys are stringified, and duplicate keys keep
// the first position with the last value.
func mrbvmToYAML(ctx context.Context, s *mrbvm.State, v mrbvm.Value) (string, error) {
	node, err := mrbvmToYAMLNode(ctx, s, v)
	if err != nil {
		return "", err
	}
	out, err := yaml.Marshal(node)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func mrbvmToYAMLNode(ctx context.Context, s *mrbvm.State, v mrbvm.Value) (*yaml.Node, error) {
	switch v.Kind() {
	case mrbvm.KindNil:
		return yamlScalarNode("!!null", "null"), nil
	case mrbvm.KindFalse:
		return yamlScalarNode("!!bool", "false"), nil
	case mrbvm.KindTrue:
		return yamlScalarNode("!!bool", "true"), nil
	case mrbvm.KindInt:
		return yamlScalarNode("!!int", strconv.FormatInt(v.Int(), 10)), nil
	case mrbvm.KindBigInt:
		bi, ok := v.BigInt()
		if !ok {
			return nil, fmt.Errorf("invalid big integer value")
		}
		return yamlScalarNode("!!int", bi.String()), nil
	case mrbvm.KindFloat:
		f := v.Float()
		if math.IsNaN(f) {
			return yamlScalarNode("!!float", ".nan"), nil
		}
		if math.IsInf(f, 1) {
			return yamlScalarNode("!!float", ".inf"), nil
		}
		if math.IsInf(f, -1) {
			return yamlScalarNode("!!float", "-.inf"), nil
		}
		text := v.ToS()
		if !strings.ContainsAny(text, ".eE") {
			text += ".0"
		}
		return yamlScalarNode("!!float", text), nil
	case mrbvm.KindString, mrbvm.KindSymbol:
		return yamlScalarNode("!!str", v.String()), nil
	case mrbvm.KindObject:
		if items, ok := mrbvm.ArrayValues(v); ok {
			node := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			for _, item := range items {
				child, err := mrbvmToYAMLNode(ctx, s, item)
				if err != nil {
					return nil, err
				}
				node.Content = append(node.Content, child)
			}
			return node, nil
		}
		var keys []string
		var values []mrbvm.Value
		positions := make(map[string]int)
		var walkErr error
		if mrbvm.EachHashEntry(v, func(keyValue, value mrbvm.Value) bool {
			key, err := rubyKeyString(ctx, s, keyValue)
			if err != nil {
				walkErr = err
				return false
			}
			if i, exists := positions[key]; exists {
				values[i] = value
				return true
			}
			positions[key] = len(keys)
			keys = append(keys, key)
			values = append(values, value)
			return true
		}) {
			if walkErr != nil {
				return nil, walkErr
			}
			node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			for i := range keys {
				valueNode, err := mrbvmToYAMLNode(ctx, s, values[i])
				if err != nil {
					return nil, err
				}
				node.Content = append(node.Content, yamlScalarNode("!!str", keys[i]), valueNode)
			}
			return node, nil
		}
		name, _ := rubyClassName(ctx, s, v)
		return nil, fmt.Errorf("unsupported YAML value: %s", name)
	default:
		return nil, fmt.Errorf("unsupported YAML value: %s", v.Inspect())
	}
}

func rubyClassName(ctx context.Context, s *mrbvm.State, v mrbvm.Value) (string, error) {
	classVal, err := s.Send(ctx, v, "class")
	if err != nil {
		return v.Inspect(), err
	}
	return classVal.ToS(), nil
}

func rubyKeyString(ctx context.Context, s *mrbvm.State, v mrbvm.Value) (string, error) {
	switch v.Kind() {
	case mrbvm.KindNil:
		return "", nil
	case mrbvm.KindFalse:
		return "false", nil
	case mrbvm.KindTrue:
		return "true", nil
	case mrbvm.KindInt:
		return strconv.FormatInt(v.Int(), 10), nil
	case mrbvm.KindBigInt:
		if bi, ok := v.BigInt(); ok {
			return bi.String(), nil
		}
		return "0", nil
	case mrbvm.KindFloat:
		return v.ToS(), nil
	case mrbvm.KindString, mrbvm.KindSymbol:
		return v.String(), nil
	default:
		out, err := s.Send(ctx, v, "to_s")
		if err != nil {
			return "", err
		}
		if out.Kind() == mrbvm.KindString || out.Kind() == mrbvm.KindSymbol {
			return out.String(), nil
		}
		return out.ToS(), nil
	}
}

// mrbvmYAMLDigest returns a canonical digest of the normalized YAML value
// tree. It replaces the Ruby-side tagged-JSON signature used to detect edits
// against the original source bytes.
func mrbvmYAMLDigest(ctx context.Context, s *mrbvm.State, v mrbvm.Value) (string, error) {
	h := sha256.New()
	if err := digestYAMLValue(ctx, s, h, v); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func digestYAMLValue(ctx context.Context, s *mrbvm.State, h hash.Hash, v mrbvm.Value) error {
	switch v.Kind() {
	case mrbvm.KindNil:
		_, _ = h.Write([]byte("n;"))
		return nil
	case mrbvm.KindFalse:
		_, _ = h.Write([]byte("b0;"))
		return nil
	case mrbvm.KindTrue:
		_, _ = h.Write([]byte("b1;"))
		return nil
	case mrbvm.KindInt:
		_, _ = fmt.Fprintf(h, "i%d;", v.Int())
		return nil
	case mrbvm.KindBigInt:
		bi, ok := v.BigInt()
		if !ok {
			return fmt.Errorf("invalid big integer value")
		}
		_, _ = fmt.Fprintf(h, "i%s;", bi.String())
		return nil
	case mrbvm.KindFloat:
		writeDigestString(h, 'f', v.ToS())
		return nil
	case mrbvm.KindString, mrbvm.KindSymbol:
		writeDigestString(h, 's', v.String())
		return nil
	case mrbvm.KindObject:
		if items, ok := mrbvm.ArrayValues(v); ok {
			_, _ = fmt.Fprintf(h, "a%d[", len(items))
			for _, item := range items {
				if err := digestYAMLValue(ctx, s, h, item); err != nil {
					return err
				}
			}
			_, _ = h.Write([]byte("];"))
			return nil
		}
		var keys []string
		var values []mrbvm.Value
		positions := make(map[string]int)
		var walkErr error
		if mrbvm.EachHashEntry(v, func(keyValue, value mrbvm.Value) bool {
			key, err := rubyKeyString(ctx, s, keyValue)
			if err != nil {
				walkErr = err
				return false
			}
			if i, exists := positions[key]; exists {
				values[i] = value
				return true
			}
			positions[key] = len(keys)
			keys = append(keys, key)
			values = append(values, value)
			return true
		}) {
			if walkErr != nil {
				return walkErr
			}
			_, _ = fmt.Fprintf(h, "h%d{", len(keys))
			for i := range keys {
				writeDigestString(h, 'k', keys[i])
				if err := digestYAMLValue(ctx, s, h, values[i]); err != nil {
					return err
				}
			}
			_, _ = h.Write([]byte("};"))
			return nil
		}
		name, _ := rubyClassName(ctx, s, v)
		return fmt.Errorf("unsupported YAML value: %s", name)
	default:
		return fmt.Errorf("unsupported YAML value: %s", v.Inspect())
	}
}

func writeDigestString(h hash.Hash, tag byte, text string) {
	_, _ = fmt.Fprintf(h, "%c%d:%s;", tag, len(text), text)
}
