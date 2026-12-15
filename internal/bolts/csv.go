package bolts

import (
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
)

// Exports. Two of them, both read-only: the stock sheet, for the stock-take
// and the accountant, and the ledger itself, for anybody who wants to check
// the arithmetic without this tool.
//
// There is no import. A register whose history can be replaced wholesale by a
// CSV is not append-only in any sense that matters, and the whole value of the
// thing is that the figures are derived from entries nobody can rewrite.
//
// Every length column is in METRES with the unit in the header, and every
// money column in major units with the currency in the header. A figure that
// cannot be derived is written as the words that say so, never as 0 — a
// spreadsheet will happily total a column of zeros that mean "unknown" and
// nobody will ever know it did.

const notKnown = "NOT KNOWN"

// StockCSV is the stock sheet: one row per bolt, with the derivation of its
// length in the last column so a disputed figure can be traced without opening
// the tool.
func (p *Replayed) StockCSV(settings Settings, shop Shop) (string, error) {
	rows, val := p.StockSheet(settings, shop.Currency)
	var out strings.Builder
	w := csv.NewWriter(&out)

	if err := w.Write([]string{
		"bolt code", "design", "shade lot", "lot key", "width (m)", "rack",
		"received", "start length (m)", "start length basis",
		"remaining (m)", "length known", "measured by this shop", "last measured",
		"cuts recorded", "cut total (m)", "cut since last measure (m)",
		"drift to date (m)", "rate per metre (" + shop.Currency + ")", "value (" + shop.Currency + ")",
		"remnant", "reconciled", "derivation",
	}); err != nil {
		return "", err
	}
	for _, row := range rows {
		remaining, known := notKnown, "no"
		if row.RemainingKnown {
			remaining, known = FormatMetres(row.RemainingMM), "yes"
		}
		start := notKnown
		if row.StartKnown {
			start = FormatMetres(row.StartMM)
		}
		value := notKnown
		if row.ValueKnown {
			value = FormatMinor(row.ValueMinor)
		}
		drift := notKnown
		if row.DriftMeasured {
			drift = FormatMetres(row.DriftTotalMM)
		}
		reconciled := "yes"
		if len(row.Faults) > 0 {
			reconciled = "NO — " + string(row.Faults[0].Kind)
		}
		if err := w.Write([]string{
			row.Code, row.Design, row.ShadeLot, row.LotKey, FormatMetres(row.WidthMM), row.Rack,
			row.ReceivedOn.String(), start, string(row.StartBasis),
			remaining, known, yesNo(row.Verified), row.VerifiedOn.String(),
			strconv.Itoa(row.CutCount), FormatMetres(row.CutTotalMM), FormatMetres(row.CutSinceVerifyMM),
			drift, FormatMinor(row.RatePerMetreMinor), value,
			yesNo(row.Remnant), reconciled, row.Remaining.Sentence,
		}); err != nil {
			return "", err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}
	// The caveat goes at the foot as a comment row, so that a spreadsheet
	// total of the value column is never read without it.
	fmt.Fprintf(&out, "\n# %s\n# %s\n", val.RoundingRule, val.Caveat)
	return out.String(), nil
}

// LedgerCSV is the ledger, every entry, superseded ones included and marked.
// It is the register, not a summary of it.
func (r *Register) LedgerCSV(p *Replayed) (string, error) {
	var out strings.Builder
	w := csv.NewWriter(&out)
	if err := w.Write([]string{
		"seq", "kind", "bolt code", "recorded at (machine clock)", "event date (asserted)",
		"days recorded after event", "length (m)", "basis", "reason", "ref", "customer",
		"rack", "recorded by", "note", "supersedes", "superseded by", "live",
		"design", "shade lot", "width (m)", "rate per metre",
	}); err != nil {
		return "", err
	}
	for _, line := range r.Ledger(p, "", false) {
		length := ""
		if line.Kind == KindCut || (line.Kind == KindRemeasure) || (line.Kind == KindReceive && line.Basis != BasisNotRecorded) {
			length = FormatMetres(line.LengthMM)
		} else if line.Kind == KindReceive {
			length = notKnown
		}
		design, lot, width, rate := "", "", "", ""
		if line.Bolt != nil {
			design, lot = line.Bolt.Design, line.Bolt.ShadeLot
			width, rate = FormatMetres(line.Bolt.WidthMM), FormatMinor(line.Bolt.RatePerMetreMinor)
		}
		supersededBy := ""
		if line.SupersededBy != 0 {
			supersededBy = strconv.Itoa(line.SupersededBy)
		}
		supersedes := ""
		if line.Supersedes != 0 {
			supersedes = strconv.Itoa(line.Supersedes)
		}
		if err := w.Write([]string{
			strconv.Itoa(line.Seq), string(line.Kind), line.BoltCode,
			line.RecordedAt.Format("2006-01-02 15:04:05"), line.EventDate.String(),
			strconv.Itoa(line.RecordedDays), length, string(line.Basis), line.Reason, line.Ref,
			line.Customer, line.Rack, line.By, line.Note, supersedes, supersededBy,
			yesNo(!line.Dead), design, lot, width, rate,
		}); err != nil {
			return "", err
		}
	}
	w.Flush()
	return out.String(), w.Error()
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
