// Package strictyaml accepts the JSON-compatible authoring subset used for
// immutable AgentFactory projects and template rule records.
package strictyaml

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

func Decode(raw []byte, limit int, out any) error {
	if len(raw) == 0 || len(raw) > limit {
		return errors.New("absent or oversized YAML body")
	}
	d := yaml.NewDecoder(bytes.NewReader(raw))
	var doc, trailing yaml.Node
	if err := d.Decode(&doc); err != nil {
		return err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode || !errors.Is(d.Decode(&trailing), io.EOF) {
		return errors.New("YAML must have exactly one mapping document")
	}
	v, err := projectYAMLValue(doc.Content[0], "$", 0)
	if err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	j := json.NewDecoder(bytes.NewReader(b))
	j.DisallowUnknownFields()
	return j.Decode(out)
}

// Encode canonical Go field tags as readable YAML, never a second schema.
func Encode(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var d yaml.Node
	if err = yaml.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	var block func(*yaml.Node)
	block = func(n *yaml.Node) {
		n.Style &^= yaml.FlowStyle
		for _, child := range n.Content {
			block(child)
		}
	}
	block(&d)
	return yaml.Marshal(&d)
}

// YAML is data: no aliases, anchors, tags, merge keys, abbreviated scalar
// spellings or non-string keys. JSON field validation then serves both formats.
func projectYAMLValue(n *yaml.Node, path string, depth int) (any, error) {
	fail := func(msg string) (any, error) {
		return nil, fmt.Errorf("YAML %s line %d: %s", path, n.Line, msg)
	}
	if depth > 25 || n.Anchor != "" || n.Alias != nil || n.Style&yaml.TaggedStyle != 0 {
		return fail("anchors, aliases, tags and excessive nesting are not allowed")
	}
	switch n.Kind {
	case yaml.MappingNode:
		out := make(map[string]any, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" || key.Value == "" || key.Anchor != "" || key.Style&yaml.TaggedStyle != 0 ||
				strings.IndexFunc(key.Value, func(c rune) bool { return !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') }) != -1 {
				return fail("use simple lower-case field names; merge and tagged keys are not allowed")
			}
			if _, ok := out[key.Value]; ok {
				return fail("duplicate key " + key.Value)
			}
			v, err := projectYAMLValue(n.Content[i+1], path+"."+key.Value, depth+1)
			if err != nil {
				return nil, err
			}
			out[key.Value] = v
		}
		return out, nil
	case yaml.SequenceNode:
		out := make([]any, len(n.Content))
		for i, item := range n.Content {
			v, err := projectYAMLValue(item, fmt.Sprintf("%s[%d]", path, i), depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	case yaml.ScalarNode:
		switch n.ShortTag() {
		case "!!str":
			return n.Value, nil
		case "!!bool":
			if n.Value == "true" || n.Value == "false" {
				return n.Value == "true", nil
			}
		case "!!int":
			if x, err := strconv.ParseInt(n.Value, 10, 64); err == nil && strconv.FormatInt(x, 10) == n.Value {
				return x, nil
			}
		}
	}
	return fail("use strings, decimal integers or true/false; quote date-like values")
}
