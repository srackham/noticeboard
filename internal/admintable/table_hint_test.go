package admintable

import "testing"

func TestAllTableFieldsHaveHintMatchingName(t *testing.T) {
	for _, tbl := range All(newTestDB(t)) {
		for _, f := range tbl.Fields() {
			if f.Hint != f.Name {
				t.Errorf("%s field %s Hint = %q, want %q", tbl.Slug(), f.Name, f.Hint, f.Name)
			}
		}
	}
}
