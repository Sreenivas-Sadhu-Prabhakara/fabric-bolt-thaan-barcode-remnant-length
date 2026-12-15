// Package bolts is the whole of the Fabric Bolt (Thaan) Barcode &
// Remnant-Length Tracker's reasoning: the append-only register of what came
// in, what was cut and what the metre rule said; the replay that derives how
// much is left on each roll; the shade-lot arithmetic that decides whether a
// customer's twenty metres can be served without a colour step in it; and the
// Code 128 encoder behind the bolt labels.
//
// It is pure. It opens no file, listens on no port and makes no network call;
// the clock is passed in. Everything in here can be tested by calling it.
package bolts

import (
	"errors"
	"fmt"
	"strings"
)

// Lengths in this tool are integer millimetres, everywhere, with no exception.
//
// Cloth is sold by the metre and measured to the centimetre, and the figures
// involved — 0.1 m, 2.35 m, 0.05 m — are precisely the ones a binary float
// cannot hold. Add a hundred cuts of 0.1 m to a float64 and the total is not
// ten; subtract them from a bolt and the remnant is not what the arithmetic
// says it is. A shop that has to defend a stock figure cannot defend one that
// drifts on its own. So the model holds millimetres as int64, the field names
// say MM, the UI prints the unit next to every figure, and the only place a
// decimal point exists is in the text the operator types and the text the tool
// prints back.
//
// Money is the same: integer minor units — paise in India, centavos in the
// Philippines — never a float, with the rounding rule stated below and tested.

const (
	// MMPerMetre is the conversion the whole tool turns on.
	MMPerMetre = 1000

	// MaxLengthMM caps any single length figure at one kilometre. A bolt of
	// cloth is tens of metres; a figure past this is a typed error (a metre
	// value entered in millimetres, usually), and catching it here is cheaper
	// than finding it in a stock valuation.
	MaxLengthMM = 1_000_000

	// MaxWidthMM caps a cloth width at five metres. Wide-width furnishing and
	// bedsheeting runs to about three.
	MaxWidthMM = 5_000
)

// ParseMetres reads a decimal number of metres — "12", "12.5", "0.075",
// "12.345" — and returns integer millimetres, exactly. No float is involved at
// any point: the string is split on the decimal point and each side is read as
// an integer.
//
// Three decimal places is the limit, because the fourth would be a tenth of a
// millimetre and no cloth counter measures that. A fourth digit is refused
// rather than rounded away, because a figure the operator typed and the tool
// silently changed is the beginning of a stock discrepancy nobody can explain.
func ParseMetres(s string) (int64, error) {
	text := strings.TrimSpace(s)
	text = strings.TrimSuffix(strings.TrimSpace(strings.TrimSuffix(text, "m")), " ")
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, errors.New("no length given; type the metres, for example 12.5")
	}
	if strings.HasPrefix(text, "-") {
		return 0, fmt.Errorf("%q is a negative length: cloth cannot be less than nothing, and a deduction goes in as a cut, not as a minus sign", s)
	}
	text = strings.TrimPrefix(text, "+")

	whole, frac, hasPoint := strings.Cut(text, ".")
	if whole == "" {
		whole = "0"
	}
	if hasPoint && frac == "" {
		frac = "0"
	}
	if len(frac) > 3 {
		return 0, fmt.Errorf("%q has %d decimal places; this tool measures to the millimetre, so three is the most it will take (1.234 m is 1234 mm)", s, len(frac))
	}
	for frac != "" && len(frac) < 3 {
		frac += "0"
	}

	metres, err := parseDigits(whole)
	if err != nil {
		return 0, fmt.Errorf("%q is not a number of metres: %w", s, err)
	}
	millis := int64(0)
	if frac != "" {
		millis, err = parseDigits(frac)
		if err != nil {
			return 0, fmt.Errorf("%q is not a number of metres: %w", s, err)
		}
	}
	if metres > MaxLengthMM/MMPerMetre {
		return 0, fmt.Errorf("%q is longer than a kilometre; check whether millimetres have been typed in the metres box", s)
	}
	return metres*MMPerMetre + millis, nil
}

// parseDigits reads a run of ASCII digits. strconv would do this, but it
// accepts things this tool should not — underscores, a leading sign, exponent
// forms — and the refusal messages matter more here than the three lines
// saved.
func parseDigits(s string) (int64, error) {
	if s == "" {
		return 0, errors.New("there are no digits here")
	}
	var n int64
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%q is not a digit", r)
		}
		n = n*10 + int64(r-'0')
		if n > MaxLengthMM {
			return 0, errors.New("the figure is too large to be a length in metres")
		}
	}
	return n, nil
}

// FormatMetres renders integer millimetres as metres, to three decimal places,
// by string arithmetic. "12.500", "0.075", "0.000". The unit is not included:
// every caller that prints this also prints "m" next to it, and the few that
// put it in a CSV column headed "metres" should not have the unit twice.
func FormatMetres(mm int64) string {
	sign := ""
	if mm < 0 {
		// A negative length is a bug elsewhere, not a thing to render
		// prettily, but printing it is better than hiding it.
		sign, mm = "-", -mm
	}
	return fmt.Sprintf("%s%d.%03d", sign, mm/MMPerMetre, mm%MMPerMetre)
}

// FormatMetresShort renders metres with the trailing zeros of the millimetre
// places dropped — "12.5" rather than "12.500" — for places where the figure
// is read rather than reconciled. "12 m" stays "12".
func FormatMetresShort(mm int64) string {
	out := FormatMetres(mm)
	if !strings.Contains(out, ".") {
		return out
	}
	out = strings.TrimRight(out, "0")
	return strings.TrimSuffix(out, ".")
}

// ParseMinor reads a decimal amount of money — a rate per metre, typed as
// "180", "180.50", "1,250" — into integer minor units (paise or centavos), by
// the same string arithmetic as ParseMetres. Two decimal places; a third is
// refused rather than rounded.
func ParseMinor(s string) (int64, error) {
	text := strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	text = strings.TrimSpace(strings.TrimPrefix(text, "₹"))
	text = strings.TrimSpace(strings.TrimPrefix(text, "Rs"))
	text = strings.TrimSpace(strings.TrimPrefix(text, "₱"))
	text = strings.TrimSpace(strings.TrimPrefix(text, "P"))
	if text == "" {
		return 0, errors.New("no amount given")
	}
	if strings.HasPrefix(text, "-") {
		return 0, fmt.Errorf("%q is negative; a rate per metre cannot be", s)
	}
	whole, frac, hasPoint := strings.Cut(text, ".")
	if whole == "" {
		whole = "0"
	}
	if hasPoint && frac == "" {
		frac = "0"
	}
	if len(frac) > 2 {
		return 0, fmt.Errorf("%q has %d decimal places; money here is to two (paise, centavos)", s, len(frac))
	}
	for frac != "" && len(frac) < 2 {
		frac += "0"
	}
	major, err := parseDigits(whole)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount: %w", s, err)
	}
	minor := int64(0)
	if frac != "" {
		minor, err = parseDigits(frac)
		if err != nil {
			return 0, fmt.Errorf("%q is not an amount: %w", s, err)
		}
	}
	return major*100 + minor, nil
}

// FormatMinor renders integer minor units as a major-unit amount with two
// decimal places, by string arithmetic. No currency symbol: the register
// carries the currency and the UI prints it once.
func FormatMinor(minor int64) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	return fmt.Sprintf("%s%d.%02d", sign, minor/100, minor%100)
}

// ValueMinor is the money value of a length of cloth at a rate per metre.
//
//	value = length_mm × rate_per_metre_minor ÷ 1000
//
// THE ROUNDING RULE, stated once here and tested in units_test.go: the
// division is rounded HALF UP to the nearest minor unit — 0.5 paise becomes 1
// paisa, never 0. It is computed in int64 throughout; nothing is converted to
// a float on the way.
//
// Half up is the rule because it is the one a counter clerk does with a
// calculator, and a stock valuation that disagrees with the clerk's arithmetic
// by a paise per bolt is a valuation somebody will stop trusting. It is stated
// here, in the UI and in the README, because an unstated rounding rule is the
// one that gets argued about at stock-take.
func ValueMinor(lengthMM, ratePerMetreMinor int64) int64 {
	if lengthMM < 0 || ratePerMetreMinor < 0 {
		// Both are invariants held elsewhere; if one is broken, returning a
		// plausible number would hide it.
		return 0
	}
	product := lengthMM * ratePerMetreMinor
	return (product + MMPerMetre/2) / MMPerMetre
}
