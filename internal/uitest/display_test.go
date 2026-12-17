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

func TestFirstChangeUsesOneObserverClock(t *testing.T) {
	const epoch = int64(817236934000)
	blank, one := [4]uint8{245, 245, 110, 245}, [4]uint8{245, 110, 110, 245}
	frames := []Strip{
		{epoch, epoch + 10, one}, // A previous click cannot count.
		{epoch + 20, epoch + 30, blank},
		{epoch + 1050, epoch + 1100, blank},
		{epoch + 41000, epoch + 41880, one},
		{epoch + 43000, epoch + 43900, one}, // Browser acknowledged later.
	}
	s := Sample{Case: "one", From: epoch + 30, Through: epoch + 43900}
	if got, ok := firstChange(s, frames); !ok || got != 41850 {
		t.Fatal("incorrect upper bound", got, ok)
	}
	for _, bad := range []Sample{
		{Case: "one", From: epoch + 10, Through: s.Through},
		{Case: "one", From: s.From + 1, Through: s.Through},
		{Case: "one", From: s.From, Through: epoch + 1100},
		{Case: "one", From: s.From, Through: s.Through + 1},
		{Case: "one", From: s.From, Through: s.From},
		{Case: "three", From: s.From, Through: s.Through},
	} {
		if _, ok := firstChange(bad, frames); ok {
			t.Fatal("accepted invalid timing", bad)
		}
	}
}
