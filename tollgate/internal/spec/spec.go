// Package spec reads an OpenAPI 3 document's operations.
package spec

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

var slugID = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Methods are the OpenAPI operations tollgate reads.
var Methods = []string{"get", "post", "put", "patch", "delete", "head", "options"}

// Operation is one path template and HTTP method.
type Operation struct {
	Method      string
	Path        string
	OperationID string
	Summary     string
	ExtPrice    *string
	ExtRebate   *int
	ExtPoints   *bool
}

// Parse reads JSON or YAML OpenAPI. A $ref on a path item or an operation
// is an error. Refs are not resolved.
func Parse(data []byte) ([]Operation, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("openapi: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, fmt.Errorf("openapi: empty document")
	}
	root := doc.Content[0]
	paths := mappingGet(root, "paths")
	if paths == nil {
		return nil, fmt.Errorf("openapi: missing paths")
	}
	if paths.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("openapi: paths must be a mapping")
	}
	known := map[string]bool{}
	for _, m := range Methods {
		known[m] = true
	}
	var ops []Operation
	for i := 0; i < len(paths.Content); i += 2 {
		pathNode := paths.Content[i]
		item := paths.Content[i+1]
		if ref := mappingGet(item, "$ref"); ref != nil && ref.Value != "" {
			return nil, fmt.Errorf("openapi $ref %q must be inlined", ref.Value)
		}
		if item.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j < len(item.Content); j += 2 {
			key := strings.ToLower(item.Content[j].Value)
			if !known[key] {
				continue
			}
			opNode := item.Content[j+1]
			if ref := mappingGet(opNode, "$ref"); ref != nil && ref.Value != "" {
				return nil, fmt.Errorf("openapi $ref %q must be inlined", ref.Value)
			}
			op := Operation{
				Method:      strings.ToUpper(key),
				Path:        pathNode.Value,
				OperationID: scalar(opNode, "operationId"),
				Summary:     scalar(opNode, "summary"),
			}
			if n := mappingGet(opNode, "x-tollgate-price"); n != nil {
				v := n.Value
				op.ExtPrice = &v
			}
			if n := mappingGet(opNode, "x-tollgate-rebate-bps"); n != nil {
				bps, err := strconv.Atoi(n.Value)
				if err != nil {
					return nil, fmt.Errorf("openapi %s %s: x-tollgate-rebate-bps: %w", op.Method, op.Path, err)
				}
				op.ExtRebate = &bps
			}
			if n := mappingGet(opNode, "x-tollgate-points"); n != nil {
				b, err := strconv.ParseBool(n.Value)
				if err != nil {
					return nil, fmt.Errorf("openapi %s %s: x-tollgate-points: %w", op.Method, op.Path, err)
				}
				op.ExtPoints = &b
			}
			ops = append(ops, op)
		}
	}
	return ops, nil
}

// AssignSlugs sets Slug on a parallel slice. The slug is the operationId when
// it is a single DNS label. Otherwise it is the path. Collisions get -2, -3, ...
func AssignSlugs(ops []Operation) []string {
	used := map[string]bool{}
	out := make([]string, len(ops))
	for i, op := range ops {
		base := ""
		if slugID.MatchString(op.OperationID) {
			base = op.OperationID
		} else {
			base = PathSlug(op.Path)
		}
		slug := base
		if used[slug] {
			n := 2
			for {
				slug = fmt.Sprintf("%s-%d", base, n)
				if !used[slug] {
					break
				}
				n++
			}
		}
		used[slug] = true
		out[i] = slug
	}
	return out
}

// PathSlug drops braces, lowercases, and collapses non-alphanumerics to one hyphen.
func PathSlug(path string) string {
	path = strings.ReplaceAll(path, "{", "")
	path = strings.ReplaceAll(path, "}", "")
	path = strings.ToLower(path)
	var b strings.Builder
	prev := false
	for _, r := range path {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prev = false
			continue
		}
		if !prev && b.Len() > 0 {
			b.WriteByte('-')
			prev = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "op"
	}
	return s
}

func mappingGet(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func scalar(n *yaml.Node, key string) string {
	v := mappingGet(n, key)
	if v == nil || v.Kind != yaml.ScalarNode {
		return ""
	}
	return v.Value
}
