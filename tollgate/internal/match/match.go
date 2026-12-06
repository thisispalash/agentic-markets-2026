// Package match compares a request path to OpenAPI path templates.
package match

import (
	"fmt"
	"strings"
)

// Template is one method and path template.
type Template struct {
	Method string
	Path   string
	segs   []segment
}

type segment struct {
	lit   string
	param bool
}

// Compile splits a template. {param} is one segment.
func Compile(method, path string) Template {
	return Template{Method: method, Path: path, segs: split(path)}
}

// Match reports whether path matches the template.
func (t Template) Match(path string) bool {
	got := split(path)
	if len(got) != len(t.segs) {
		return false
	}
	for i, seg := range t.segs {
		if seg.param {
			if got[i].lit == "" || strings.Contains(got[i].lit, "/") {
				return false
			}
			continue
		}
		if got[i].lit != seg.lit {
			return false
		}
	}
	return true
}

// Static is the number of non-parameter segments.
func (t Template) Static() int {
	n := 0
	for _, seg := range t.segs {
		if !seg.param {
			n++
		}
	}
	return n
}

// Best returns the matching template with the most static segments.
// The bool is false when nothing matches.
func Best(method, path string, tmpls []Template) (Template, bool) {
	best := Template{}
	bestN := -1
	found := false
	for _, t := range tmpls {
		if t.Method != method || !t.Match(path) {
			continue
		}
		n := t.Static()
		if !found || n > bestN {
			best = t
			bestN = n
			found = true
		}
	}
	return best, found
}

// Ambiguous reports two templates that can match one path with the same
// number of static segments.
func Ambiguous(tmpls []Template) error {
	for i := 0; i < len(tmpls); i++ {
		for j := i + 1; j < len(tmpls); j++ {
			a, b := tmpls[i], tmpls[j]
			if a.Method != b.Method || a.Static() != b.Static() {
				continue
			}
			if overlap(a, b) {
				return fmt.Errorf("ambiguous templates %s %s and %s %s", a.Method, a.Path, b.Method, b.Path)
			}
		}
	}
	return nil
}

func overlap(a, b Template) bool {
	if len(a.segs) != len(b.segs) {
		return false
	}
	for i := range a.segs {
		if a.segs[i].param || b.segs[i].param {
			continue
		}
		if a.segs[i].lit != b.segs[i].lit {
			return false
		}
	}
	return true
}

func split(path string) []segment {
	if path == "" {
		return nil
	}
	parts := strings.Split(path, "/")
	if len(parts) > 0 && parts[0] == "" {
		parts = parts[1:]
	}
	out := make([]segment, len(parts))
	for i, p := range parts {
		if len(p) >= 2 && p[0] == '{' && p[len(p)-1] == '}' && !strings.ContainsAny(p[1:len(p)-1], "{}/") {
			out[i] = segment{param: true}
			continue
		}
		out[i] = segment{lit: p}
	}
	return out
}
