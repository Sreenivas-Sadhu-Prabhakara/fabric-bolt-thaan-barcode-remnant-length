package bolts

import (
	"strings"
	"testing"
)

func TestParseMetresIsExact(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"0", 0},
		{"1", 1000},
		{"12", 12000},
		{"12.5", 12500},
		{"12.50", 12500},
		{"12.500", 12500},
		{"0.1", 100},
		{"0.01", 10},
		{"0.001", 1},
		{".5", 500},
		{"2.35", 2350},
		{"44.675", 44675},
		{" 12.5 ", 12500},
		{"12.5m", 12500},
		{"12.5 m", 12500},
		{"+3", 3000},
		{"1000", 1_000_000},
	}
	for _, c := range cases {
		got, err := ParseMetres(c.in)
		if err != nil {
			t.Errorf("ParseMetres(%q): %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseMetres(%q) = %d mm, want %d mm", c.in, got, c.want)
		}
	}
}

func TestParseMetresRefusesWhatItCannotRepresent(t *testing.T) {
	for _, in := range []string{
		"", "   ", "abc", "1.2345", "12.3456", "-1", "-0.5", "1e3", "1_000",
		"1200", "12,5", "12.5.5", "1/2",
	} {
		if got, err := ParseMetres(in); err == nil {
			t.Errorf("ParseMetres(%q) returned %d mm; a length this tool cannot represent exactly must be refused, not rounded", in, got)
		}
	}
}

func TestParseMetresRefusesAFourthDecimalRatherThanRoundingIt(t *testing.T) {
	// The whole point: a figure the operator typed and the tool silently
	// changed is the start of a discrepancy nobody can explain.
	_, err := ParseMetres("1.2345")
	if err == nil {
		t.Fatal("1.2345 m must be refused")
	}
	if !strings.Contains(err.Error(), "three") {
		t.Errorf("the refusal should say how many decimal places are allowed, got %q", err)
	}
}

func TestNoFloatDriftOverAHundredSmallCuts(t *testing.T) {
	// A hundred cuts of 0.1 m is exactly 10 m. In float64 it is not, and this
	// is the whole reason lengths are integers here.
	total := int64(0)
	for i := 0; i < 100; i++ {
		mm, err := ParseMetres("0.1")
		if err != nil {
			t.Fatal(err)
		}
		total += mm
	}
	if total != 10_000 {
		t.Fatalf("a hundred cuts of 0.1 m came to %d mm, want 10000 mm", total)
	}
	if FormatMetres(total) != "10.000" {
		t.Fatalf("FormatMetres(10000) = %q, want \"10.000\"", FormatMetres(total))
	}
}

func TestFormatMetres(t *testing.T) {
	cases := []struct {
		mm          int64
		want, short string
	}{
		{0, "0.000", "0"},
		{1, "0.001", "0.001"},
		{10, "0.010", "0.01"},
		{500, "0.500", "0.5"},
		{1000, "1.000", "1"},
		{12500, "12.500", "12.5"},
		{44675, "44.675", "44.675"},
		{1118, "1.118", "1.118"},
		{-250, "-0.250", "-0.25"},
	}
	for _, c := range cases {
		if got := FormatMetres(c.mm); got != c.want {
			t.Errorf("FormatMetres(%d) = %q, want %q", c.mm, got, c.want)
		}
		if got := FormatMetresShort(c.mm); got != c.short {
			t.Errorf("FormatMetresShort(%d) = %q, want %q", c.mm, got, c.short)
		}
	}
}

func TestParseAndFormatMinor(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"0", 0},
		{"1", 100},
		{"180", 18000},
		{"180.5", 18050},
		{"180.50", 18050},
		{"1,250", 125000},
		{"0.01", 1},
		{"₹240", 24000},
		{"₱95.75", 9575},
	}
	for _, c := range cases {
		got, err := ParseMinor(c.in)
		if err != nil {
			t.Errorf("ParseMinor(%q): %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseMinor(%q) = %d, want %d", c.in, got, c.want)
		}
	}
	for _, in := range []string{"", "abc", "1.234", "-5"} {
		if _, err := ParseMinor(in); err == nil {
			t.Errorf("ParseMinor(%q) should be refused", in)
		}
	}
	if got := FormatMinor(18050); got != "180.50" {
		t.Errorf("FormatMinor(18050) = %q, want \"180.50\"", got)
	}
	if got := FormatMinor(5); got != "0.05" {
		t.Errorf("FormatMinor(5) = %q, want \"0.05\"", got)
	}
}

func TestValueMinorRoundsHalfUp(t *testing.T) {
	// The stated rule: length_mm × rate_per_metre_minor ÷ 1000, rounded HALF
	// UP to the nearest minor unit. Each case below is worked by hand.
	cases := []struct {
		name     string
		lengthMM int64
		rate     int64 // minor units per metre
		want     int64 // minor units
	}{
		// 12.5 m at ₹180.00/m = ₹2250.00 exactly.
		{"exact", 12_500, 18_000, 225_000},
		// 1 mm at ₹180.00/m = 18 paise exactly.
		{"one millimetre", 1, 18_000, 18},
		// 1 mm at ₹1.00/m = 0.1 paise → rounds DOWN to 0 (below half).
		{"below half rounds down", 1, 100, 0},
		// 1 mm at ₹5.00/m = 0.5 paise → rounds UP to 1 (exactly half, up).
		{"exactly half rounds up", 1, 500, 1},
		// 1 mm at ₹6.00/m = 0.6 paise → rounds UP to 1.
		{"above half rounds up", 1, 600, 1},
		// 3 mm at ₹5.00/m = 1.5 paise → rounds UP to 2.
		{"one and a half rounds up", 3, 500, 2},
		// 0 m of anything is nothing.
		{"nothing", 0, 99_999, 0},
		// 44.675 m at ₹237.50/m: 44675 × 23750 = 1,061,031,250; ÷1000 =
		// 1,061,031.25 → 1,061,031 paise = ₹10,610.31.
		{"long multiplication", 44_675, 23_750, 1_061_031},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ValueMinor(c.lengthMM, c.rate); got != c.want {
				t.Errorf("ValueMinor(%d mm, %d) = %d, want %d", c.lengthMM, c.rate, got, c.want)
			}
		})
	}
}

func TestValueMinorRefusesNegativesRatherThanProducingAPlausibleNumber(t *testing.T) {
	if got := ValueMinor(-1000, 18_000); got != 0 {
		t.Errorf("a negative length must not be valued as %d; it is a broken invariant, not a credit note", got)
	}
}
