package spec

import (
	"strings"
	"testing"
)

const demo = `
openapi: 3.0.3
info:
  title: demo
  version: "1"
paths:
  /weather:
    get:
      operationId: weather
      summary: Current weather
  /items/{item_id}:
    get:
      operationId: getItem
      summary: One item
  /health:
    get:
      summary: Health
`

func TestParseThreeOperations(t *testing.T) {
	ops, err := Parse([]byte(demo))
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 3 {
		t.Fatalf("ops %d", len(ops))
	}
	if ops[0].Method != "GET" || ops[0].Path != "/weather" || ops[0].OperationID != "weather" {
		t.Fatalf("weather %+v", ops[0])
	}
	if ops[1].Method != "GET" || ops[1].Path != "/items/{item_id}" {
		t.Fatalf("item path %s", ops[1].Path)
	}
	if ops[2].Path != "/health" {
		t.Fatalf("health %+v", ops[2])
	}
	slugs := AssignSlugs(ops)
	if slugs[0] != "weather" || slugs[1] != "items-item-id" || slugs[2] != "health" {
		t.Fatalf("slugs %v", slugs)
	}
}

func TestParseJSON(t *testing.T) {
	ops, err := Parse([]byte(`{"paths":{"/health":{"get":{"operationId":"health"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 || ops[0].Path != "/health" || ops[0].Method != "GET" {
		t.Fatalf("%+v", ops)
	}
}

func TestRefMustBeInlined(t *testing.T) {
	_, err := Parse([]byte(`
paths:
  /weather:
    $ref: "#/components/pathItems/Weather"
`))
	if err == nil || !strings.Contains(err.Error(), "#/components/pathItems/Weather") || !strings.Contains(err.Error(), "inlined") {
		t.Fatal(err)
	}
	_, err = Parse([]byte(`
paths:
  /weather:
    get:
      $ref: "#/components/operations/Weather"
`))
	if err == nil || !strings.Contains(err.Error(), "#/components/operations/Weather") || !strings.Contains(err.Error(), "inlined") {
		t.Fatal(err)
	}
}

func TestSlugCollision(t *testing.T) {
	ops := []Operation{{Method: "GET", Path: "/a", OperationID: "weather"}, {Method: "GET", Path: "/b", OperationID: "weather"}}
	slugs := AssignSlugs(ops)
	if slugs[0] != "weather" || slugs[1] != "weather-2" {
		t.Fatalf("%v", slugs)
	}
	if PathSlug("/") != "op" {
		t.Fatal(PathSlug("/"))
	}
}
