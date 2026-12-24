package contentmeta

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sort"
	"strconv"
	"strings"
)

//go:embed schema.json
var embeddedSchema []byte

// SchemaDescriptorVersion is the table schema descriptor version.
const SchemaDescriptorVersion = 1

const maxSchemaDepth = 16

// Schema is a strict table-shape descriptor inferred from the content
// baseline. Object fields are closed sets; missing required fields and type
// drift are rejected until the schema is deliberately regenerated.
type Schema struct {
	Schema  int               `json:"schema"`
	Version string            `json:"version"`
	Tables  map[string]*Value `json:"tables"`
}

// Value describes one JSON value shape.
type Value struct {
	Type     string            `json:"type"` // object, array, string, number, boolean, null, any
	Fields   map[string]*Value `json:"fields,omitempty"`
	Required []string          `json:"required,omitempty"`
	Values   *Value            `json:"values,omitempty"` // map-like object: arbitrary keys, shared value schema
	Items    *Value            `json:"items,omitempty"`
	Tuple    []*Value          `json:"tuple,omitempty"` // fixed-length heterogeneous array positions
	Nullable bool              `json:"nullable,omitempty"`
}

// mapLikeThreshold switches wide id-keyed tables to a shared value schema so
// schemas stay small instead of listing every row id as a field.
const mapLikeThreshold = 32

// LoadSchema returns the embedded table schema.
func LoadSchema() (Schema, error) {
	schema, err := DecodeSchema(embeddedSchema)
	if err != nil {
		return Schema{}, err
	}
	return schema, nil
}

// DecodeSchema parses and validates a schema descriptor.
func DecodeSchema(raw []byte) (Schema, error) {
	var schema Schema
	if err := json.Unmarshal(raw, &schema); err != nil {
		return Schema{}, fmt.Errorf("contentmeta: decoding schema: %w", err)
	}
	if err := schema.Validate(); err != nil {
		return Schema{}, err
	}
	return schema, nil
}

// Validate checks the schema descriptor itself.
func (s Schema) Validate() error {
	if s.Schema != SchemaDescriptorVersion {
		return fmt.Errorf("contentmeta: unsupported schema descriptor %d", s.Schema)
	}
	if strings.TrimSpace(s.Version) == "" {
		return errors.New("contentmeta: schema version is empty")
	}
	if len(s.Tables) == 0 {
		return errors.New("contentmeta: schema has no tables")
	}
	for path, value := range s.Tables {
		if value == nil {
			return fmt.Errorf("contentmeta: schema table %s is null", path)
		}
		if err := validateValueSchema(value); err != nil {
			return fmt.Errorf("contentmeta: schema table %s: %w", path, err)
		}
	}
	return nil
}

func validateValueSchema(value *Value) error {
	switch value.Type {
	case "object", "array", "tuple", "string", "number", "boolean", "null", "any":
	default:
		return fmt.Errorf("unknown type %q", value.Type)
	}
	if value.Type == "object" {
		for name, field := range value.Fields {
			if field == nil {
				return fmt.Errorf("field %q is null", name)
			}
			if err := validateValueSchema(field); err != nil {
				return fmt.Errorf("field %q: %w", name, err)
			}
		}
		for _, name := range value.Required {
			if _, ok := value.Fields[name]; !ok {
				return fmt.Errorf("required field %q is not declared", name)
			}
		}
		if value.Values != nil {
			if value.Fields != nil || len(value.Required) > 0 {
				return errors.New("map-like object cannot also declare fixed fields")
			}
			if err := validateValueSchema(value.Values); err != nil {
				return fmt.Errorf("values: %w", err)
			}
		}
	}
	if value.Type == "array" && value.Items != nil {
		if err := validateValueSchema(value.Items); err != nil {
			return fmt.Errorf("items: %w", err)
		}
	}
	if value.Type == "tuple" {
		if len(value.Tuple) < 2 {
			return fmt.Errorf("tuple needs at least two positions, got %d", len(value.Tuple))
		}
		for i, item := range value.Tuple {
			if item == nil {
				return fmt.Errorf("tuple position %d is null", i)
			}
			if err := validateValueSchema(item); err != nil {
				return fmt.Errorf("tuple[%d]: %w", i, err)
			}
		}
	}
	return nil
}

// InferSchema builds a deterministic schema from raw snapshot files keyed by
// manifest-relative path.
func InferSchema(version string, files map[string][]byte) (Schema, error) {
	tables := make(map[string]*Value, len(files))
	for path, raw := range files {
		value, err := decodeJSONValue(raw)
		if err != nil {
			return Schema{}, fmt.Errorf("contentmeta: %s: %w", path, err)
		}
		inferred := inferValue(value, 0)
		if inferred == nil {
			return Schema{}, fmt.Errorf("contentmeta: %s: empty top-level value", path)
		}
		tables[path] = inferred
	}
	schema := Schema{Schema: SchemaDescriptorVersion, Version: version, Tables: tables}
	if err := schema.Validate(); err != nil {
		return Schema{}, err
	}
	return schema, nil
}

// Verify validates every snapshot under fsys against the schema.
func (s Schema) Verify(fsys fs.FS) error {
	for path := range s.Tables {
		raw, err := fs.ReadFile(fsys, path)
		if err != nil {
			return fmt.Errorf("contentmeta: reading %s: %w", path, err)
		}
		if err := s.ValidateFile(path, raw); err != nil {
			return err
		}
	}
	return nil
}

// ValidateFile validates one snapshot against its table schema.
func (s Schema) ValidateFile(path string, raw []byte) error {
	expected, ok := s.Tables[path]
	if !ok {
		return fmt.Errorf("contentmeta: %s has no table schema", path)
	}
	value, err := decodeJSONValue(raw)
	if err != nil {
		return fmt.Errorf("contentmeta: %s: %w", path, err)
	}
	if err := validateValue(expected, value, path, "$"); err != nil {
		return fmt.Errorf("contentmeta: %s: %w", path, err)
	}
	return nil
}

func decodeJSONValue(raw []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing data after JSON value")
	}
	return value, nil
}

func inferValue(value any, depth int) *Value {
	switch value.(type) {
	case nil:
		return &Value{Type: "null"}
	case bool:
		return &Value{Type: "boolean"}
	case string:
		return &Value{Type: "string"}
	case json.Number:
		return &Value{Type: "number"}
	}
	if depth >= maxSchemaDepth {
		return &Value{Type: "any"}
	}
	switch v := value.(type) {
	case []any:
		if len(v) == 0 {
			return &Value{Type: "array"}
		}
		var item *Value
		for _, element := range v {
			item = mergeValues(item, inferValue(element, depth+1))
		}
		if item != nil && item.Type == "any" {
			if tuple := inferTuple(v, depth+1); tuple != nil {
				return tuple
			}
		}
		return &Value{Type: "array", Items: item}
	case map[string]any:
		if len(v) == 0 {
			// An empty table is ambiguous: it may be filled with objects, arrays
			// or absent later; keep it as any instead of locking it to a map.
			return &Value{Type: "any"}
		}
		if len(v) > mapLikeThreshold {
			var values *Value
			for _, field := range v {
				values = mergeValues(values, inferValue(field, depth+1))
			}
			return &Value{Type: "object", Values: values}
		}
		fields := make(map[string]*Value, len(v))
		var required []string
		for name, field := range v {
			fields[name] = inferValue(field, depth+1)
		}
		for name := range fields {
			required = append(required, name)
		}
		sort.Strings(required)
		return &Value{Type: "object", Fields: fields, Required: required}
	default:
		return &Value{Type: "any"}
	}
}

// inferTuple describes a fixed-length heterogeneous JSON array position by
// position (for example ["300142", 2] or [1, "2", 5]). It is only used when
// merging the array's elements produces "any".
func inferTuple(elements []any, depth int) *Value {
	if len(elements) < 2 || depth >= maxSchemaDepth {
		return nil
	}
	parts := make([]*Value, len(elements))
	for i, element := range elements {
		parts[i] = inferValue(element, depth)
		if parts[i] == nil || parts[i].Type == "any" {
			return nil
		}
	}
	return &Value{Type: "tuple", Tuple: parts}
}

// MergeValues combines two value schemas, preserving tuple positions and
// nullable/optional branches; exported for the typed generator's map fallback.
func MergeValues(a, b *Value) *Value {
	return mergeValues(a, b)
}

func mergeValues(a, b *Value) *Value {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if a.Type == "null" && b.Type != "null" {
		merged := cloneValue(b)
		merged.Nullable = true
		return merged
	}
	if b.Type == "null" && a.Type != "null" {
		merged := cloneValue(a)
		merged.Nullable = true
		return merged
	}
	if a.Type == "any" || b.Type == "any" {
		return &Value{Type: "any"}
	}
	if a.Type != b.Type {
		return &Value{Type: "any"}
	}
	nullable := a.Nullable || b.Nullable
	switch a.Type {
	case "array":
		return &Value{Type: "array", Items: mergeValues(a.Items, b.Items), Nullable: nullable}
	case "tuple":
		if len(a.Tuple) != len(b.Tuple) {
			return &Value{Type: "any"}
		}
		parts := make([]*Value, len(a.Tuple))
		for i := range a.Tuple {
			parts[i] = mergeValues(a.Tuple[i], b.Tuple[i])
		}
		return &Value{Type: "tuple", Tuple: parts, Nullable: nullable}
	case "object":
		if a.Values != nil || b.Values != nil {
			return &Value{Type: "object", Values: mergeValues(objectValueSchema(a), objectValueSchema(b)), Nullable: nullable}
		}
		total := make(map[string]*Value, len(a.Fields)+len(b.Fields))
		for name, field := range a.Fields {
			total[name] = field
		}
		for name, field := range b.Fields {
			total[name] = mergeValues(total[name], field)
		}
		required := make([]string, 0, len(total))
		for name := range total {
			if containsString(a.Required, name) && containsString(b.Required, name) {
				required = append(required, name)
			}
		}
		sort.Strings(required)
		return &Value{Type: "object", Fields: total, Required: required, Nullable: nullable}
	default:
		merged := cloneValue(a)
		merged.Nullable = nullable
		return merged
	}
}

func cloneValue(value *Value) *Value {
	if value == nil {
		return nil
	}
	copyValue := *value
	return &copyValue
}

func objectValueSchema(value *Value) *Value {
	if value == nil {
		return nil
	}
	if value.Values != nil {
		return value.Values
	}
	var merged *Value
	for _, field := range value.Fields {
		merged = mergeValues(merged, field)
	}
	return merged
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func validateValue(expected *Value, value any, path, where string) error {
	if expected.Type == "any" {
		return nil
	}
	if value == nil {
		if expected.Type == "null" || expected.Nullable {
			return nil
		}
		return fmt.Errorf("%s: got null, want %s", where, expected.Type)
	}
	switch typed := value.(type) {
	case map[string]any:
		if expected.Type != "object" {
			return fmt.Errorf("%s: got object, want %s", where, expected.Type)
		}
		if expected.Values != nil {
			for name, field := range typed {
				if err := validateValue(expected.Values, field, path, where+"."+name); err != nil {
					return err
				}
			}
			return nil
		}
		for name := range typed {
			if _, ok := expected.Fields[name]; !ok {
				return fmt.Errorf("%s.%s: unexpected field", where, name)
			}
		}
		for _, name := range expected.Required {
			if _, ok := typed[name]; !ok {
				return fmt.Errorf("%s.%s: missing required field", where, name)
			}
		}
		for name, field := range typed {
			if err := validateValue(expected.Fields[name], field, path, where+"."+name); err != nil {
				return err
			}
		}
		return nil
	case []any:
		if expected.Type == "tuple" {
			if len(typed) != len(expected.Tuple) {
				return fmt.Errorf("%s: got %d tuple elements, want %d", where, len(typed), len(expected.Tuple))
			}
			for i, item := range typed {
				if err := validateValue(expected.Tuple[i], item, path, where+"["+strconv.Itoa(i)+"]"); err != nil {
					return err
				}
			}
			return nil
		}
		if expected.Type != "array" {
			return fmt.Errorf("%s: got array, want %s", where, expected.Type)
		}
		if expected.Items == nil {
			return nil
		}
		for i, item := range typed {
			if err := validateValue(expected.Items, item, path, where+"["+strconv.Itoa(i)+"]"); err != nil {
				return err
			}
		}
		return nil
	case string:
		if expected.Type != "string" {
			return fmt.Errorf("%s: got string, want %s", where, expected.Type)
		}
		return nil
	case bool:
		if expected.Type != "boolean" {
			return fmt.Errorf("%s: got boolean, want %s", where, expected.Type)
		}
		return nil
	case json.Number:
		if expected.Type != "number" {
			return fmt.Errorf("%s: got number, want %s", where, expected.Type)
		}
		if _, err := strconv.ParseFloat(typed.String(), 64); err != nil {
			return fmt.Errorf("%s: invalid number %q", where, typed.String())
		}
		return nil
	default:
		return fmt.Errorf("%s: unsupported value %T", where, value)
	}
}
