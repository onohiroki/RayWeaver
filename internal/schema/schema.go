// Package schema publishes JSON Schemas for the RayWeaver pipeline YAML
// document. Each subcommand has a partial input schema (the sections it reads)
// and, where it produces a pipeline document, a partial output schema (the
// result sections it writes).
//
// The schemas are generated from the Go types in internal/types so the
// document shape has a single source of truth. A partial schema describes the
// sections listed in the command table: the root allows any other top-level
// section (so a schema can validate the relevant part of a larger document),
// while every listed section is strict inside. Semantic rules (reference
// integrity, units, mutually exclusive combinations) stay with the parser and
// the subcommands.
package schema

import (
	"encoding/json"
	"fmt"
)

// Dialect is the JSON Schema dialect every schema is expressed in.
const Dialect = "https://json-schema.org/draft/2020-12/schema"

// SchemaVersion is the pipeline-YAML schema version the schemas describe. It
// matches metadata.tool.schema_version.
const SchemaVersion = 1

// Schema is the JSON Schema subset RayWeaver emits (draft 2020-12).
type Schema struct {
	Schema               string             `json:"$schema,omitempty"`
	ID                   string             `json:"$id,omitempty"`
	Title                string             `json:"title,omitempty"`
	Description          string             `json:"description,omitempty"`
	Type                 string             `json:"type,omitempty"`
	Properties           map[string]*Schema `json:"properties,omitempty"`
	Required             []string           `json:"required,omitempty"`
	AdditionalProperties any                `json:"additionalProperties,omitempty"`
	Items                *Schema            `json:"items,omitempty"`
	MinItems             *int               `json:"minItems,omitempty"`
	MaxItems             *int               `json:"maxItems,omitempty"`
	Enum                 []string           `json:"enum,omitempty"`
	Const                *string            `json:"const,omitempty"`
	Ref                  string             `json:"$ref,omitempty"`
	Defs                 map[string]*Schema `json:"$defs,omitempty"`
	OneOf                []*Schema          `json:"oneOf,omitempty"`
	AnyOf                []*Schema          `json:"anyOf,omitempty"`
	Minimum              *float64           `json:"minimum,omitempty"`
	Maximum              *float64           `json:"maximum,omitempty"`
	Default              any                `json:"default,omitempty"`

	// RayWeaver annotations. Unknown keywords are annotations in JSON Schema.
	XSchemaVersion int    `json:"x-rayweave-schema-version,omitempty"`
	XCommand       string `json:"x-rayweave-command,omitempty"`
	XKind          string `json:"x-rayweave-kind,omitempty"`
}

func boolPtr(v bool) *bool        { return &v }
func intPtr(v int) *int           { return &v }
func floatPtr(v float64) *float64 { return &v }

// Marshal renders a schema as indented JSON with a trailing newline.
func Marshal(s *Schema) ([]byte, error) {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// SchemaID is the canonical $id of a command's schema.
func (c *Command) SchemaID(kind Kind) string {
	name := c.Topic
	if c.Subtopic != "" {
		name += "/" + c.Subtopic
	}
	return fmt.Sprintf("https://github.com/onohiroki/RayWeaver/schema/v%d/%s/%s.json", SchemaVersion, name, kind)
}
