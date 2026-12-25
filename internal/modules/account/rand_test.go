package account

import "testing"

func TestRandomPublicIDRangeAndUniqueness(t *testing.T) {
	seen := make(map[int64]struct{}, 256)
	for i := 0; i < 256; i++ {
		id, err := randomPublicID()
		if err != nil {
			t.Fatal(err)
		}
		if id < publicIDMin || id > publicIDMax {
			t.Fatalf("id %d outside [%d,%d]", id, publicIDMin, publicIDMax)
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate random id %d", id)
		}
		seen[id] = struct{}{}
	}
}
