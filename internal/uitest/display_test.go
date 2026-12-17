package uitest

import "testing"

func TestDisplayRequiresUnchangedAnchor(t *testing.T) {
	for _, row := range []struct {
		channels [4]uint8
		want     string
	}{
		{[4]uint8{250, 250, 110, 250}, "before"},
		{[4]uint8{245, 100, 110, 250}, "one"},
		{[4]uint8{100, 115, 110, 100}, "three"},
		{[4]uint8{}, ""},
		{[4]uint8{255, 255, 255, 255}, ""},
		{[4]uint8{245, 100, 230, 250}, ""},
		{[4]uint8{100, 250, 110, 250}, ""},
	} {
		for _, target := range []string{"before", "one", "three"} {
			if (Strip{Red: row.channels}).Shows(target) != (row.want == target) {
				t.Fatalf("misclassified %v as %s", row.channels, target)
			}
		}
	}
}
