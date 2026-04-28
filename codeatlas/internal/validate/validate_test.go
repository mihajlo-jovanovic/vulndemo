package validate

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

type validateCase struct {
	Name       string   `json:"name"`
	Extraction any      `json:"extraction"`
	Expected   []string `json:"expected"`
}

type validateSpec struct {
	Cases []validateCase `json:"cases"`
}

func TestValidate_GoldenTable(t *testing.T) {
	data, err := os.ReadFile("../../testdata/golden/pure/validate.json")
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var spec validateSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatalf("parse golden: %v", err)
	}
	if len(spec.Cases) == 0 {
		t.Fatal("no cases loaded")
	}
	for _, c := range spec.Cases {
		c := c
		t.Run(c.Name, func(t *testing.T) {
			got := Validate(c.Extraction)
			if len(got) == 0 && len(c.Expected) == 0 {
				return
			}
			if !reflect.DeepEqual(got, c.Expected) {
				t.Fatalf("mismatch\n got: %#v\nwant: %#v", got, c.Expected)
			}
		})
	}
}

func TestAssertValid_PassesWhenValid(t *testing.T) {
	good := map[string]any{
		"nodes": []any{
			map[string]any{"id": "a", "label": "A", "file_type": "code", "source_file": "a.py"},
		},
		"edges": []any{},
	}
	if err := AssertValid(good); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestAssertValid_RaisesWhenInvalid(t *testing.T) {
	bad := map[string]any{"edges": []any{}}
	err := AssertValid(bad)
	if err == nil {
		t.Fatal("expected error")
	}
}
