package contracttest

import (
	"strings"
	"testing"

	"inshopa.ir/engine/core/catalog"
)

func TestProductTextLimits(t *testing.T) {
	input := catalog.Input{Title: "Item", Description: strings.Repeat("😀", 250), Content: strings.Repeat("😀", 10000)}
	if err := input.Normalize(); err != nil {
		t.Fatal(err)
	}
	for _, field := range []*string{&input.Description, &input.Content} {
		original := *field
		*field += "x"
		if input.Normalize() == nil {
			t.Fatal("overlong field accepted")
		}
		*field = original
	}
}

func TestIndependentProductTextEdits(t *testing.T) {
	item := catalog.Product{Description: "new", Content: "old"}
	old, body, empty := "old", "## Updated", ""
	edit := catalog.Patch{Fields: catalog.Fields{Content: &body}, Expected: catalog.Fields{Content: &old}}
	if err := edit.Apply(&item); err != nil || item.Content != body || item.Description != "new" {
		t.Fatal(item, err)
	}
	edit.Content = &empty
	if edit.Apply(&item) == nil || item.Content != body {
		t.Fatal("lost concurrent content")
	}
	edit.Expected.Content = &body
	if err := edit.Apply(&item); err != nil || item.Content != "" || item.Description != "new" {
		t.Fatal(item, err)
	}
}
