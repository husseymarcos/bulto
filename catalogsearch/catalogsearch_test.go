package catalogsearch

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// The TypeScript search runs the same examples (resources/js/lib/search.test.ts).
func TestSearchExamples(t *testing.T) {
	data, err := os.ReadFile("testdata/examples.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples struct {
		Products []row
		Searches []struct {
			Query string
			Finds []string
		}
	}
	if err := json.Unmarshal(data, &examples); err != nil {
		t.Fatal(err)
	}
	if len(examples.Searches) == 0 {
		t.Fatal("no examples")
	}
	for _, search := range examples.Searches {
		found := []string{}
		for _, product := range examples.Products {
			if product.matches(terms(search.Query)) {
				found = append(found, product.SKU)
			}
		}
		if !slices.Equal(found, search.Finds) {
			t.Errorf("%q finds %v, want %v", search.Query, found, search.Finds)
		}
	}
}
