package fsstore

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"

	"github.com/JuanD0958/grimoire/schemas"
)

// Schema names (files in /schemas without the .schema.json suffix).
const (
	SchemaSettings     = "settings"
	SchemaRepositories = "repositories"
	SchemaProject      = "project"
)

var (
	schemaOnce sync.Once
	schemaMap  map[string]*jsonschema.Schema
	schemaErr  error
)

func compiledSchema(name string) (*jsonschema.Schema, error) {
	schemaOnce.Do(func() {
		c := jsonschema.NewCompiler()
		entries, err := fs.ReadDir(schemas.FS, ".")
		if err != nil {
			schemaErr = err
			return
		}
		schemaMap = map[string]*jsonschema.Schema{}
		for _, e := range entries {
			raw, err := schemas.FS.ReadFile(e.Name())
			if err != nil {
				schemaErr = err
				return
			}
			doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
			if err != nil {
				schemaErr = fmt.Errorf("schema %s: %w", e.Name(), err)
				return
			}
			if err := c.AddResource("grimoire:///"+e.Name(), doc); err != nil {
				schemaErr = err
				return
			}
		}
		for _, e := range entries {
			sch, err := c.Compile("grimoire:///" + e.Name())
			if err != nil {
				schemaErr = fmt.Errorf("schema %s: %w", e.Name(), err)
				return
			}
			schemaMap[e.Name()[:len(e.Name())-len(".schema.json")]] = sch
		}
	})
	if schemaErr != nil {
		return nil, schemaErr
	}
	sch, ok := schemaMap[name]
	if !ok {
		return nil, fmt.Errorf("unknown schema %q", name)
	}
	return sch, nil
}

// ValidateYAML validates YAML bytes against the named schema.
func ValidateYAML(schemaName string, data []byte) error {
	sch, err := compiledSchema(schemaName)
	if err != nil {
		return err
	}
	var v any
	if err := yaml.Unmarshal(data, &v); err != nil {
		return err
	}
	// Round-trip through JSON so the validator sees JSON types (times → strings).
	j, err := json.Marshal(normalize(v))
	if err != nil {
		return err
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(j))
	if err != nil {
		return err
	}
	return sch.Validate(inst)
}

// normalize converts map[any]any (possible from yaml) into map[string]any.
func normalize(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			t[k] = normalize(x)
		}
		return t
	case map[any]any:
		m := make(map[string]any, len(t))
		for k, x := range t {
			m[fmt.Sprint(k)] = normalize(x)
		}
		return m
	case []any:
		for i, x := range t {
			t[i] = normalize(x)
		}
		return t
	default:
		return v
	}
}

// ReadYAML reads path, validates it against schemaName, and decodes into out.
func ReadYAML(path, schemaName string, out any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := ValidateYAML(schemaName, data); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := yaml.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// WriteYAML encodes v, validates it against schemaName, and writes it to path
// atomically. If path already exists, comments in it are preserved (Q-08):
// the new values are merged into the existing YAML node tree.
func WriteYAML(path, schemaName string, v any, perm os.FileMode) error {
	var fresh yaml.Node
	if err := fresh.Encode(v); err != nil {
		return err
	}
	doc := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{&fresh}}

	if old, err := os.ReadFile(path); err == nil {
		var existing yaml.Node
		if yaml.Unmarshal(old, &existing) == nil && existing.Kind == yaml.DocumentNode && len(existing.Content) == 1 {
			mergeNode(existing.Content[0], &fresh)
			doc = &existing
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return err
	}
	_ = enc.Close()
	if err := ValidateYAML(schemaName, buf.Bytes()); err != nil {
		return fmt.Errorf("refusing to write invalid %s: %w", path, err)
	}
	return WriteFileAtomic(path, buf.Bytes(), perm)
}

// mergeNode updates dst in place so its values equal src while keeping dst's
// comments. Mappings merge key by key (keys missing from src are removed, new
// keys are appended); everything else is replaced, keeping the old comments.
func mergeNode(dst, src *yaml.Node) {
	if dst.Kind != yaml.MappingNode || src.Kind != yaml.MappingNode {
		head, line, foot := dst.HeadComment, dst.LineComment, dst.FootComment
		style := dst.Style
		*dst = *src
		dst.HeadComment, dst.LineComment, dst.FootComment = head, line, foot
		if src.Kind == yaml.ScalarNode && dst.Kind == yaml.ScalarNode && style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
			dst.Style = style
		}
		return
	}
	index := map[string]int{}
	for i := 0; i+1 < len(dst.Content); i += 2 {
		index[dst.Content[i].Value] = i
	}
	var out []*yaml.Node
	for i := 0; i+1 < len(src.Content); i += 2 {
		k, v := src.Content[i], src.Content[i+1]
		if j, ok := index[k.Value]; ok {
			mergeNode(dst.Content[j+1], v)
			out = append(out, dst.Content[j], dst.Content[j+1])
		} else {
			out = append(out, k, v)
		}
	}
	dst.Content = out
}
