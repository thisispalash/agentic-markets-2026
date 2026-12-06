package match

import "testing"

func TestMatchParam(t *testing.T) {
	item := Compile("GET", "/items/{item_id}")
	if !item.Match("/items/42") {
		t.Fatal("42")
	}
	if item.Match("/items/42/extra") || item.Match("/items/") || item.Match("/items") {
		t.Fatal("overmatch")
	}
	weather := Compile("GET", "/weather")
	if weather.Match("/weather/") || !weather.Match("/weather") {
		t.Fatal("slash")
	}
	best, ok := Best("GET", "/items/42", []Template{item, weather})
	if !ok || best.Path != "/items/{item_id}" {
		t.Fatalf("%+v %v", best, ok)
	}
	static := Compile("GET", "/items/static")
	best, ok = Best("GET", "/items/static", []Template{item, static})
	if !ok || best.Path != "/items/static" {
		t.Fatalf("static %+v", best)
	}
}

func TestAmbiguous(t *testing.T) {
	bad := []Template{Compile("GET", "/items/{id}"), Compile("GET", "/items/{name}")}
	if err := Ambiguous(bad); err == nil {
		t.Fatal("expected ambiguous")
	}
	also := []Template{Compile("GET", "/a/{x}"), Compile("GET", "/{y}/b")}
	if err := Ambiguous(also); err == nil {
		t.Fatal("expected overlap")
	}
	ok := []Template{Compile("GET", "/a/b"), Compile("GET", "/a/{x}")}
	if err := Ambiguous(ok); err != nil {
		t.Fatal(err)
	}
}
