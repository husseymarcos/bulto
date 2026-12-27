package catalogsearch

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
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

// The GLOB prefilter is a superset of the Go match only if every rune folds
// into exactly the class (or special branch) claimed for it. This holds the
// init tables to fold over the whole BMP; a str.ASCII entry past the init
// bound fails here and asks for the bound to move.
func TestFoldClassesMirrorFold(t *testing.T) {
	classOf := map[rune]rune{}
	for out, members := range foldClasses {
		for _, r := range members {
			classOf[r] = out
		}
	}
	good := map[rune]bool{}
	for _, r := range goodRunes {
		good[r] = true
	}
	for r := rune(0); r <= 0xFFFF; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			continue
		}
		out := fold(string(r))
		if utf8.RuneCountInString(out) == 1 {
			o, _ := utf8.DecodeRuneInString(out)
			if r >= 0x3000 {
				t.Errorf("rune %U folds to %q past the init bound", r, out)
				continue
			}
			if classOf[r] != o {
				t.Errorf("rune %U folds to %q, class says %q", r, out, classOf[r])
			}
			if r >= 0x80 && !good[r] {
				t.Errorf("rune %U folds to %q but is missing from goodRunes", r, out)
			}
		} else {
			if _, ok := classOf[r]; ok {
				t.Errorf("rune %U folds to %q but sits in a class", r, out)
			}
			if good[r] {
				t.Errorf("rune %U folds to %q but sits in goodRunes", r, out)
			}
		}
	}
	for c := rune(0); c < 0x80; c++ {
		pattern, ok := classPattern(c)
		if !ok {
			continue
		}
		if strings.HasPrefix(pattern, "[^") {
			t.Errorf("class for %q would negate: %q", c, pattern)
		}
	}
	if pattern, _ := classPattern('^'); pattern != "^" {
		t.Errorf("class for '^' is %q, want literal", pattern)
	}
	if pattern, _ := classPattern(']'); pattern != "[]]" {
		t.Errorf("class for ']' is %q, want %q", pattern, "[]]")
	}
	if pattern, _ := classPattern('['); pattern != "[[]" {
		t.Errorf("class for '[' is %q, want %q", pattern, "[[]")
	}
}
