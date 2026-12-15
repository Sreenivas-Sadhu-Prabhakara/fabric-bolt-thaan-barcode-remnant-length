package bolts

import (
	"strings"
	"testing"
)

func TestLabelCarriesTheShadeLotAndNotTheLength(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-0001", "COTTON POPLIN 44", "L-2208", 30_000, BasisMeasured, at(-10))
	mustCut(t, r, "TH-0001", 5_000, at(-1))
	p := r.Replay(Today(testNow))

	in, err := p.LabelFor(r.Shop, "TH-0001")
	if err != nil {
		t.Fatal(err)
	}
	if in.ShadeLot != "L-2208" {
		t.Errorf("shade lot = %q", in.ShadeLot)
	}
	if !strings.Contains(in.StartLine, "30") || !strings.Contains(in.StartLine, "measured") {
		t.Errorf("the label states the starting length and how it was arrived at, got %q", in.StartLine)
	}
	if strings.Contains(in.StartLine, "25") {
		t.Error("a printed remaining length is wrong the moment the next cut is made; the label must not carry one")
	}

	svg, err := BoltLabelSVG(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<svg", "mm\"", "LOT L-2208", "COTTON POPLIN 44", "TH-0001", "</svg>"} {
		if !strings.Contains(svg, want) {
			t.Errorf("the label SVG is missing %q", want)
		}
	}
	// The bars must be there, and the code must round-trip through the
	// encoder that drew them.
	pattern, err := Code128Pattern("TH-0001")
	if err != nil {
		t.Fatal(err)
	}
	back, err := Code128Decode(pattern)
	if err != nil || back != "TH-0001" {
		t.Fatalf("the barcode on this label does not read back as the bolt code: %q, %v", back, err)
	}
	if strings.Count(svg, `fill="#000000"`) < 10 {
		t.Error("the label should contain bars")
	}
}

func TestLabelMarksAnUnmarkedLotAsMatchingNothing(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-0002", "MULL", UnmarkedLot, 0, BasisNotRecorded, at(-10))
	p := r.Replay(Today(testNow))
	in, err := p.LabelFor(r.Shop, "TH-0002")
	if err != nil {
		t.Fatal(err)
	}
	if !in.Unmarked || !strings.Contains(in.ShadeLot, "matches no other bolt") {
		t.Errorf("an unmarked bolt's label has to say what that means, got %q", in.ShadeLot)
	}
	if in.StartLine != "START LENGTH NOT RECORDED" {
		t.Errorf("a bolt with no starting length says so on its label rather than printing a figure, got %q", in.StartLine)
	}
}

func TestLabelForAnUnknownBoltIsRefused(t *testing.T) {
	r := newTestRegister(t)
	p := r.Replay(Today(testNow))
	if _, err := p.LabelFor(r.Shop, "TH-NOPE"); err == nil {
		t.Fatal("there is nothing to print a label for")
	}
}
