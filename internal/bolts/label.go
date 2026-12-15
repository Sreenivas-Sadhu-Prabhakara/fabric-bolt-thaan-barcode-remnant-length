package bolts

import (
	"fmt"
	"html"
	"strings"
)

// The bolt label. One SVG per bolt, laid out in millimetres so what comes out
// of the printer is the size it says it is.
//
// What goes on it, and why in this order: the SHADE LOT is printed as large as
// the design, because the lot is what decides whether two bolts' cloth may go
// in one garment, and a label that buries it in small print invites exactly
// the mistake this tool exists to prevent. The barcode carries the bolt code
// and nothing else — not the length, which changes with every cut, and not the
// shade lot, which would make the barcode wrong if the lot were corrected. The
// code resolves to the bolt, and the bolt's ledger holds everything else.

const (
	// LabelModuleMM is the X-dimension: the width of one narrow module. A
	// third of a millimetre is comfortable for a bolt label, which is bigger
	// stock than a tube label and is read at arm's length off a rack.
	LabelModuleMM = 0.33
	// LabelHeightMM, LabelWidthMM and LabelMarginMM size the label.
	LabelHeightMM = 40.0
	LabelMarginMM = 2.5
	// LabelBarsMM is the bar height.
	LabelBarsMM = 11.0
)

// A LabelInput is everything printed on one label.
type LabelInput struct {
	ShopName   string
	Code       string
	Design     string
	ShadeLot   string
	Unmarked   bool
	WidthLine  string
	Rack       string
	StartLine  string
	ReceivedOn string
}

// LabelFor builds the label content for a bolt. The length is deliberately NOT
// on it: a printed length is wrong the moment the next cut is made, and a
// label that contradicts the ledger is worse than one that says nothing. What
// is printed instead is the starting length and its basis, which does not
// change, so the label stays true for the life of the bolt.
func (p *Replayed) LabelFor(shop Shop, code string) (LabelInput, error) {
	b := p.Bolt(code)
	if b == nil {
		return LabelInput{}, fmt.Errorf("there is no bolt %s on this register to print a label for", NormaliseCode(code))
	}
	start := "START LENGTH NOT RECORDED"
	if b.StartKnown {
		start = fmt.Sprintf("received %s m (%s)", FormatMetresShort(b.StartMM), b.StartBasis.Label())
	}
	width := fmt.Sprintf("width %s m", FormatMetresShort(b.WidthMM))
	if inches := b.WidthMM * 100 / 2540; inches > 0 {
		width += fmt.Sprintf(" (about %d in)", inches)
	}
	lot := b.ShadeLot
	if strings.EqualFold(lot, UnmarkedLot) {
		lot = UnmarkedLot + " — matches no other bolt"
	}
	return LabelInput{
		ShopName:   shop.Name,
		Code:       b.Code,
		Design:     b.Design,
		ShadeLot:   lot,
		Unmarked:   strings.EqualFold(b.ShadeLot, UnmarkedLot),
		WidthLine:  width,
		Rack:       b.Rack,
		StartLine:  start,
		ReceivedOn: b.ReceivedOn.String(),
	}, nil
}

// BoltLabelSVG renders one label as an SVG document in millimetre units,
// including the ten-module quiet zones each side of the symbol.
//
// Nothing here claims the label will scan on your hardware: see the comment at
// the top of code128.go and the README. Print one and try it.
func BoltLabelSVG(in LabelInput) (string, error) {
	pattern, err := Code128Pattern(in.Code)
	if err != nil {
		return "", err
	}
	quiet := Code128QuietModules
	symbolWidth := float64(len(pattern)) * LabelModuleMM
	width := symbolWidth + 2*float64(quiet)*LabelModuleMM + 2*LabelMarginMM
	if width < 70 {
		width = 70
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.2fmm" height="%.2fmm" viewBox="0 0 %.2f %.2f" role="img" aria-label="Bolt label %s">`,
		width, LabelHeightMM, width, LabelHeightMM, html.EscapeString(in.Code))
	fmt.Fprintf(&b, `<rect x="0" y="0" width="%.2f" height="%.2f" fill="#ffffff"/>`, width, LabelHeightMM)

	y := LabelMarginMM + 3.2
	if in.ShopName != "" {
		fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" font-family="Helvetica,Arial,sans-serif" font-size="2.6" fill="#555555">%s</text>`,
			LabelMarginMM, y, html.EscapeString(in.ShopName))
	}
	y += 4.4
	fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" font-family="Helvetica,Arial,sans-serif" font-size="4.2" font-weight="bold" fill="#000000">%s</text>`,
		LabelMarginMM, y, html.EscapeString(in.Design))
	y += 5.0
	fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" font-family="Helvetica,Arial,sans-serif" font-size="4.0" font-weight="bold" fill="#000000">LOT %s</text>`,
		LabelMarginMM, y, html.EscapeString(in.ShadeLot))
	y += 4.0
	detail := in.WidthLine
	if in.Rack != "" {
		detail += " · rack " + in.Rack
	}
	fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" font-family="Helvetica,Arial,sans-serif" font-size="2.8" fill="#333333">%s</text>`,
		LabelMarginMM, y, html.EscapeString(detail))
	y += 3.6
	line := in.StartLine
	if in.ReceivedOn != "" {
		line += " on " + in.ReceivedOn
	}
	fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" font-family="Helvetica,Arial,sans-serif" font-size="2.6" fill="#555555">%s</text>`,
		LabelMarginMM, y, html.EscapeString(line))

	barsTop := LabelHeightMM - LabelMarginMM - LabelBarsMM - 3.4
	x := (width - symbolWidth) / 2
	for i := 0; i < len(pattern); i++ {
		if pattern[i] != '1' {
			continue
		}
		run := 1
		for i+run < len(pattern) && pattern[i+run] == '1' {
			run++
		}
		fmt.Fprintf(&b, `<rect x="%.3f" y="%.2f" width="%.3f" height="%.2f" fill="#000000"/>`,
			x+float64(i)*LabelModuleMM, barsTop, float64(run)*LabelModuleMM, LabelBarsMM)
		i += run - 1
	}
	fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" text-anchor="middle" font-family="Courier,monospace" font-size="3.4" letter-spacing="0.4" fill="#000000">%s</text>`,
		width/2, barsTop+LabelBarsMM+3.0, html.EscapeString(in.Code))
	b.WriteString(`</svg>`)
	return b.String(), nil
}
