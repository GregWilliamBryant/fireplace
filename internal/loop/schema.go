package loop

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// schema is the part of JSON Schema that the report types need.
type schema struct {
	Type        string             `json:"type"`
	Description string             `json:"description,omitempty"`
	Enum        []any              `json:"enum,omitempty"`
	Items       *schema            `json:"items,omitempty"`
	Properties  map[string]*schema `json:"properties,omitempty"`
	Required    []string           `json:"required,omitempty"`
	// Additional is false on objects, so that unknown fields are rejected.
	Additional *bool `json:"additionalProperties,omitempty"`
}

var reportSchema = schemaOf(reflect.TypeFor[Report]())

// Schema is the JSON schema of the loop report.
func Schema() json.RawMessage {
	data, err := json.Marshal(reportSchema)
	if err != nil {
		panic(err)
	}
	return data
}

// schemaOf panics on a type it cannot describe, which a test would show.
func schemaOf(t reflect.Type) *schema {
	switch t.Kind() {
	case reflect.String:
		return &schema{Type: "string"}
	case reflect.Int:
		return &schema{Type: "integer"}
	case reflect.Slice:
		return &schema{Type: "array", Items: schemaOf(t.Elem())}
	case reflect.Struct:
		s := &schema{Type: "object", Properties: map[string]*schema{}, Additional: new(bool)}
		for i := range t.NumField() {
			f := t.Field(i)
			name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
			p := schemaOf(f.Type)
			p.Description = f.Tag.Get("desc")
			if values, ok := f.Tag.Lookup("enum"); ok {
				for _, v := range strings.Split(values, ",") {
					if p.Type != "integer" {
						p.Enum = append(p.Enum, v)
						continue
					}
					n, err := strconv.Atoi(v)
					if err != nil {
						panic(err)
					}
					// Decoded JSON numbers are float64.
					p.Enum = append(p.Enum, float64(n))
				}
			}
			s.Properties[name] = p
			if !strings.Contains(options, "omitempty") {
				s.Required = append(s.Required, name)
			}
		}
		return s
	}
	panic(fmt.Sprintf("loop: no schema for %s", t))
}

// check validates a decoded JSON value, naming the first field that is wrong.
func (s *schema) check(at string, value any) error {
	ok := false
	switch v := value.(type) {
	case string:
		ok = s.Type == "string"
	case float64:
		ok = s.Type == "integer" && v == math.Trunc(v)
	case []any:
		if ok = s.Type == "array"; ok {
			for i, item := range v {
				if err := s.Items.check(fmt.Sprintf("%s[%d]", at, i), item); err != nil {
					return err
				}
			}
		}
	case map[string]any:
		if ok = s.Type == "object"; ok {
			return s.checkObject(at, v)
		}
	}
	if !ok {
		return fmt.Errorf("%s must be of type %s", at, s.Type)
	}
	if s.Enum != nil && !slices.Contains(s.Enum, value) {
		return fmt.Errorf("%s is %v; it must be one of %v", at, value, s.Enum)
	}
	return nil
}

func (s *schema) checkObject(at string, object map[string]any) error {
	for _, name := range s.Required {
		if _, ok := object[name]; !ok {
			return fmt.Errorf("%s.%s is missing", at, name)
		}
	}
	names := make([]string, 0, len(object))
	for name := range object {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		property, ok := s.Properties[name]
		if !ok {
			return fmt.Errorf("%s.%s is not a field of the report", at, name)
		}
		if err := property.check(at+"."+name, object[name]); err != nil {
			return err
		}
	}
	return nil
}
