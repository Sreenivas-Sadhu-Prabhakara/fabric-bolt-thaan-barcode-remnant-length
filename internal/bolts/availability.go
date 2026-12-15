package bolts

import (
	"fmt"
	"sort"
	"strings"
)

// Can we serve this customer, and what do we have to tell them?
//
// This file exists because the obvious answer to "have we got twenty metres of
// this design?" is the wrong one. Adding up the metres on every bolt of a
// design and printing one number implies something that is not true: that
// there are twenty continuous, matching metres on the rack.
//
// Two bolts of the same design from different dye lots ARE NOT THE SAME CLOTH.
// The dyeing of each lot is a separate run; the shade differs between them by
// an amount that is invisible on the rack, invisible when the two pieces are
// held side by side under a tube light, and perfectly visible across a seam in
// a finished garment in daylight. A kurta whose sleeve came off a different
// lot from its body is a fault the customer will bring back, and they will be
// right to. Nobody can fix it afterwards.
//
// So this tool never produces a single "available" figure across lots. It
// answers in one of five ways, and the answer always says which bolts it means:
//
//   - FromOneBolt       — one roll covers it. One piece, one shade. Best.
//   - FromOneLot        — one dye lot covers it across several rolls. No shade
//                         step, but the cloth comes in pieces and the customer
//                         has to be told how many and how long.
//   - SpansLots         — it can only be met by combining dye lots. THIS IS A
//                         WARNING, not an availability. The customer must be
//                         told before the cloth is cut.
//   - Short             — not enough, even combining everything.
//   - LengthsNotKnown   — there are bolts that might cover it but nobody has
//                         measured them. An unmeasured bolt is never counted
//                         as available.

// Outcome is how a need can be met.
type Outcome string

const (
	OutcomeOneBolt   Outcome = "one-bolt"
	OutcomeOneLot    Outcome = "one-lot"
	OutcomeSpansLots Outcome = "spans-lots"
	OutcomeShort     Outcome = "short"
	OutcomeUnknown   Outcome = "lengths-not-known"
)

// Headline is the outcome in the words to say to the customer.
func (o Outcome) Headline() string {
	switch o {
	case OutcomeOneBolt:
		return "Yes — from one bolt, in one piece"
	case OutcomeOneLot:
		return "Yes — one shade lot, but in more than one piece"
	case OutcomeSpansLots:
		return "Only by mixing shade lots — tell the customer first"
	case OutcomeShort:
		return "No — not enough cloth"
	case OutcomeUnknown:
		return "Cannot say — the bolts have not been measured"
	}
	return string(o)
}

// A Piece is one bolt offered towards a need.
type Piece struct {
	Code          string `json:"code"`
	RemainingMM   int64  `json:"remainingMM"`
	TakeMM        int64  `json:"takeMM"`
	Rack          string `json:"rack"`
	Verified      bool   `json:"verified"`
	LeavesMM      int64  `json:"leavesMM"`
	LeavesRemnant bool   `json:"leavesRemnant"`
}

// A LotOffer is what ONE dye lot can do for the need, on its own. The totals
// in here are within one lot and are the only totals in this tool that are
// safe to add up, because cloth inside one lot matches.
type LotOffer struct {
	LotKey   string `json:"lotKey"`
	Design   string `json:"design"`
	ShadeLot string `json:"shadeLot"`
	// Unmarked is a lot that exists only because a bolt carried no lot
	// marking. It matches nothing, including the other unmarked bolts.
	Unmarked bool `json:"unmarked"`

	Pieces    []Piece `json:"pieces"`
	TotalMM   int64   `json:"totalMM"`
	LongestMM int64   `json:"longestMM"`
	// AllVerified is false when any bolt counted here has a length nobody has
	// measured. The offer is still made — it is the shop's cloth — but it is
	// marked, because a promise resting on a supplier's ticket is a promise
	// resting on a supplier's ticket.
	AllVerified bool `json:"allVerified"`
	CoversAlone bool `json:"coversAlone"`
	OneBolt     bool `json:"oneBolt"`
}

// An Answer is the whole reply to one need.
type Answer struct {
	Design   string  `json:"design"`
	ShadeLot string  `json:"shadeLot,omitempty"`
	NeedMM   int64   `json:"needMM"`
	Outcome  Outcome `json:"outcome"`
	Headline string  `json:"headline"`

	// Lots is every dye lot of this design that has cloth, best first. Each
	// carries its own total; there is no grand total across them, by design.
	Lots []LotOffer `json:"lots"`
	// Plan is the bolts to cut from, in order, if the need is to be met.
	Plan []Piece `json:"plan"`
	// PlanLots is how many distinct dye lots the plan draws on. Two or more is
	// the shade-step case.
	PlanLots int `json:"planLots"`
	// ShortfallMM is how much is missing when the outcome is Short.
	ShortfallMM int64 `json:"shortfallMM"`
	// BestLotMM is the most any single lot can give, which is the honest
	// answer to "how much matching cloth have you got".
	BestLotMM int64 `json:"bestLotMM"`

	// Unmeasured lists bolts of this design whose length nobody knows. They
	// are never counted into any figure above.
	Unmeasured []string `json:"unmeasured"`
	// Unreconciled lists bolts of this design with a reconciliation fault.
	// They are never counted either.
	Unreconciled []string `json:"unreconciled"`

	// Warnings are the sentences to read out at the counter, in order of how
	// much trouble ignoring them causes.
	Warnings []string `json:"warnings"`
	// Basis says what the answer was derived from.
	Basis string `json:"basis"`
}

// Designs is every design on the register that has at least one bolt, with the
// dye lots under each, for the UI's pickers.
type DesignIndex struct {
	Design string   `json:"design"`
	Lots   []string `json:"lots"`
	Bolts  int      `json:"bolts"`
}

// Designs indexes the register by design and lot.
func (p *Replayed) Designs() []DesignIndex {
	byDesign := map[string]map[string]bool{}
	counts := map[string]int{}
	for _, b := range p.List() {
		if byDesign[b.Design] == nil {
			byDesign[b.Design] = map[string]bool{}
		}
		byDesign[b.Design][b.ShadeLot] = true
		counts[b.Design]++
	}
	out := make([]DesignIndex, 0, len(byDesign))
	for design, lots := range byDesign {
		idx := DesignIndex{Design: design, Bolts: counts[design]}
		for lot := range lots {
			idx.Lots = append(idx.Lots, lot)
		}
		sort.Strings(idx.Lots)
		out = append(out, idx)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Design < out[j].Design })
	return out
}

// Available answers one need: so many metres of this design, optionally
// restricted to one named dye lot.
//
// The allocation rules, which are shop practice rather than arithmetic:
//
//   - A single bolt that covers the need is always preferred, and among those
//     the SHORTEST one that covers it is chosen. Cutting 20 m off a 24 m roll
//     and leaving a 4 m remnant is better than cutting it off a 60 m roll and
//     leaving a 40 m piece that is no longer the full roll anybody wants for
//     the next big order. Shops call this using up the short ends, and a tool
//     that always cuts from the biggest roll quietly manufactures remnants.
//   - Within one lot, if no single bolt covers it, take the longest first so
//     the customer gets the fewest joins.
//   - Across lots, prefer the lot that can give the most, so that if lots must
//     be mixed, as few as possible are.
func (p *Replayed) Available(settings Settings, design, shadeLot string, needMM int64) Answer {
	design = strings.TrimSpace(design)
	shadeLot = strings.TrimSpace(shadeLot)
	// Every list starts empty, never nil: a nil slice encodes as JSON null,
	// and a client reading null where a list was promised either crashes or
	// reads it as "nothing to report". An answer with no warnings and a
	// broken answer must not look the same.
	ans := Answer{
		Design: design, ShadeLot: shadeLot, NeedMM: needMM,
		Lots: []LotOffer{}, Plan: []Piece{},
		Unmeasured: []string{}, Unreconciled: []string{}, Warnings: []string{},
	}

	if design == "" {
		ans.Outcome = OutcomeShort
		ans.Headline = "No design given"
		ans.Basis = "Nothing was asked for, so nothing was looked up."
		return ans
	}

	lots := map[string]*LotOffer{}
	for _, b := range p.List() {
		if !strings.EqualFold(b.Design, design) {
			continue
		}
		if shadeLot != "" && !strings.EqualFold(b.ShadeLot, shadeLot) {
			continue
		}
		if len(b.Faults) > 0 {
			ans.Unreconciled = append(ans.Unreconciled, b.Code)
			continue
		}
		if !b.RemainingKnown {
			ans.Unmeasured = append(ans.Unmeasured, b.Code)
			continue
		}
		if b.RemainingMM <= 0 {
			continue
		}
		offer := lots[b.LotKey]
		if offer == nil {
			offer = &LotOffer{
				LotKey: b.LotKey, Design: b.Design, ShadeLot: b.ShadeLot,
				Unmarked:    strings.EqualFold(b.ShadeLot, UnmarkedLot),
				AllVerified: true,
			}
			lots[b.LotKey] = offer
		}
		offer.Pieces = append(offer.Pieces, Piece{
			Code: b.Code, RemainingMM: b.RemainingMM, Rack: b.Rack, Verified: b.Verified,
		})
		offer.TotalMM += b.RemainingMM
		if b.RemainingMM > offer.LongestMM {
			offer.LongestMM = b.RemainingMM
		}
		if !b.Verified {
			offer.AllVerified = false
		}
	}

	ordered := make([]LotOffer, 0, len(lots))
	for _, offer := range lots {
		sort.Slice(offer.Pieces, func(i, j int) bool {
			if offer.Pieces[i].RemainingMM != offer.Pieces[j].RemainingMM {
				return offer.Pieces[i].RemainingMM > offer.Pieces[j].RemainingMM
			}
			return offer.Pieces[i].Code < offer.Pieces[j].Code
		})
		offer.CoversAlone = needMM > 0 && offer.TotalMM >= needMM
		offer.OneBolt = needMM > 0 && offer.LongestMM >= needMM
		ordered = append(ordered, *offer)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].TotalMM != ordered[j].TotalMM {
			return ordered[i].TotalMM > ordered[j].TotalMM
		}
		return ordered[i].LotKey < ordered[j].LotKey
	})
	ans.Lots = ordered
	for _, offer := range ordered {
		if offer.TotalMM > ans.BestLotMM {
			ans.BestLotMM = offer.TotalMM
		}
	}
	sort.Strings(ans.Unmeasured)
	sort.Strings(ans.Unreconciled)

	if needMM <= 0 {
		ans.Outcome = OutcomeOneBolt
		if len(ordered) == 0 {
			ans.Outcome = OutcomeShort
		}
		ans.Headline = fmt.Sprintf("%d shade lot(s) of %s on the rack", len(ordered), design)
		ans.Basis = ans.basisSentence(p, settings)
		ans.addStandingWarnings(settings)
		return ans
	}

	switch {
	case p.planOneBolt(&ans, settings, ordered):
		ans.Outcome = OutcomeOneBolt
	case p.planOneLot(&ans, settings, ordered):
		ans.Outcome = OutcomeOneLot
	case p.planAcrossLots(&ans, settings, ordered):
		ans.Outcome = OutcomeSpansLots
	default:
		ans.Outcome = OutcomeShort
		total := int64(0)
		for _, offer := range ordered {
			total += offer.TotalMM
		}
		ans.ShortfallMM = needMM - total
		if len(ordered) == 0 && len(ans.Unmeasured) > 0 {
			ans.Outcome = OutcomeUnknown
		}
	}
	ans.Headline = ans.Outcome.Headline()
	ans.addStandingWarnings(settings)
	ans.Basis = ans.basisSentence(p, settings)
	return ans
}

// planOneBolt takes the shortest single bolt, in any one lot, that covers the
// need on its own.
func (p *Replayed) planOneBolt(ans *Answer, settings Settings, lots []LotOffer) bool {
	var best *Piece
	for i := range lots {
		for j := range lots[i].Pieces {
			piece := lots[i].Pieces[j]
			if piece.RemainingMM < ans.NeedMM {
				continue
			}
			if best == nil || piece.RemainingMM < best.RemainingMM {
				copied := piece
				best = &copied
			}
		}
	}
	if best == nil {
		return false
	}
	best.TakeMM = ans.NeedMM
	best.LeavesMM = best.RemainingMM - ans.NeedMM
	best.LeavesRemnant = best.LeavesMM > 0 && best.LeavesMM <= settings.RemnantThresholdMM
	ans.Plan = []Piece{*best}
	ans.PlanLots = 1
	if best.LeavesRemnant {
		ans.Warnings = append(ans.Warnings, fmt.Sprintf(
			"This cut leaves %s m on bolt %s, which is a remnant under your %s m threshold. Offer it to this customer now if they can use it — a remnant sold at full rate beats one marked down in six months.",
			FormatMetres(best.LeavesMM), best.Code, FormatMetres(settings.RemnantThresholdMM)))
	}
	if !best.Verified {
		ans.Warnings = append(ans.Warnings, fmt.Sprintf(
			"Bolt %s has never been measured by this shop — its length is the supplier's figure. Measure it before promising the full %s m.",
			best.Code, FormatMetres(ans.NeedMM)))
	}
	return true
}

// planOneLot meets the need inside a single dye lot, across more than one
// bolt: no shade step, but joins.
func (p *Replayed) planOneLot(ans *Answer, settings Settings, lots []LotOffer) bool {
	for _, offer := range lots {
		if offer.TotalMM < ans.NeedMM {
			continue
		}
		ans.Plan = takeFrom(offer.Pieces, ans.NeedMM, settings)
		ans.PlanLots = 1
		ans.Warnings = append(ans.Warnings, fmt.Sprintf(
			"The %s m comes off %d bolts of the SAME dye lot (%s), so there is no shade step — but it is %d separate pieces, the longest %s m. Tell the customer how the pieces fall before cutting: a garment that needs one continuous length cannot be cut from this.",
			FormatMetres(ans.NeedMM), len(ans.Plan), offer.ShadeLot, len(ans.Plan), FormatMetres(ans.Plan[0].TakeMM)))
		if !offer.AllVerified {
			ans.Warnings = append(ans.Warnings, "At least one bolt in this plan has never been measured by this shop. The total rests partly on the supplier's figures.")
		}
		return true
	}
	return false
}

// planAcrossLots is the case this whole file exists for: the need can only be
// met by mixing dye lots.
func (p *Replayed) planAcrossLots(ans *Answer, settings Settings, lots []LotOffer) bool {
	total := int64(0)
	for _, offer := range lots {
		total += offer.TotalMM
	}
	if total < ans.NeedMM {
		return false
	}
	remaining := ans.NeedMM
	usedLots := []string{}
	for _, offer := range lots {
		if remaining <= 0 {
			break
		}
		take := offer.TotalMM
		if take > remaining {
			take = remaining
		}
		ans.Plan = append(ans.Plan, takeFrom(offer.Pieces, take, settings)...)
		usedLots = append(usedLots, offer.ShadeLot)
		remaining -= take
	}
	ans.PlanLots = len(usedLots)
	ans.Warnings = append([]string{fmt.Sprintf(
		"SHADE STEP. There is no single dye lot with %s m of %s. The most any one lot can give is %s m. To make up the length the cloth has to come from %d different lots (%s), and cloth from two dye lots does not match: the difference is invisible on the rack and visible across a seam in daylight. Tell the customer this before you cut, and write it on the bill. If the cloth is for one garment, do not sell it — sell them the %s m from one lot and order the rest.",
		FormatMetres(ans.NeedMM), ans.Design, FormatMetres(ans.BestLotMM),
		len(usedLots), strings.Join(usedLots, ", "), FormatMetres(ans.BestLotMM))},
		ans.Warnings...)
	return true
}

// takeFrom allocates a length across the bolts of one lot, longest first, so
// the customer gets the fewest pieces.
func takeFrom(pieces []Piece, needMM int64, settings Settings) []Piece {
	out := []Piece{}
	remaining := needMM
	for _, piece := range pieces {
		if remaining <= 0 {
			break
		}
		take := piece.RemainingMM
		if take > remaining {
			take = remaining
		}
		piece.TakeMM = take
		piece.LeavesMM = piece.RemainingMM - take
		piece.LeavesRemnant = piece.LeavesMM > 0 && piece.LeavesMM <= settings.RemnantThresholdMM
		out = append(out, piece)
		remaining -= take
	}
	return out
}

// addStandingWarnings appends the warnings that apply to the whole answer
// whatever the outcome: unmeasured bolts and unreconciled ones. Both are about
// cloth the shop owns that this answer has deliberately NOT counted, and an
// answer that did not mention them would be understating the stock while
// looking authoritative.
func (a *Answer) addStandingWarnings(settings Settings) {
	if len(a.Unmeasured) > 0 {
		a.Warnings = append(a.Warnings, fmt.Sprintf(
			"%d bolt(s) of this design are NOT counted above because nobody has measured them: %s. They are not empty — their length is simply unknown. Measure them and ask again.",
			len(a.Unmeasured), strings.Join(a.Unmeasured, ", ")))
	}
	if len(a.Unreconciled) > 0 {
		a.Warnings = append(a.Warnings, fmt.Sprintf(
			"%d bolt(s) of this design are NOT counted above because their ledger does not reconcile — a cut longer than the bolt had was recorded against them: %s. Measure them and record a re-measure to clear it.",
			len(a.Unreconciled), strings.Join(a.Unreconciled, ", ")))
	}
	if len(a.Lots) > 1 && a.Outcome != OutcomeSpansLots {
		a.Warnings = append(a.Warnings, fmt.Sprintf(
			"This design is on the rack in %d different dye lots. The lot totals above are kept apart on purpose and must not be added together.", len(a.Lots)))
	}
	for _, offer := range a.Lots {
		if offer.Unmarked && len(offer.Pieces) > 0 {
			a.Warnings = append(a.Warnings, fmt.Sprintf(
				"Bolt %s carries no dye lot marking. It is listed as a lot of its own because an unmarked bolt is not known to match anything — including the other unmarked bolts of this design.",
				offer.Pieces[0].Code))
		}
	}
}

// basisSentence states what the answer rests on, entry by entry where it
// matters.
func (a *Answer) basisSentence(p *Replayed, settings Settings) string {
	if len(a.Lots) == 0 && len(a.Unmeasured) == 0 && len(a.Unreconciled) == 0 {
		return fmt.Sprintf("There is no bolt of %s on this register with cloth left on it. That is what the register says, not what the rack holds — a bolt nobody has booked in cannot appear here.", a.Design)
	}
	parts := []string{}
	for _, offer := range a.Lots {
		codes := make([]string, 0, len(offer.Pieces))
		for _, piece := range offer.Pieces {
			codes = append(codes, fmt.Sprintf("%s %s m", piece.Code, FormatMetres(piece.RemainingMM)))
		}
		verified := "measured"
		if !offer.AllVerified {
			verified = "partly on supplier figures"
		}
		parts = append(parts, fmt.Sprintf("lot %s: %s m across %d bolt(s) [%s] (%s)",
			offer.ShadeLot, FormatMetres(offer.TotalMM), len(offer.Pieces), strings.Join(codes, "; "), verified))
	}
	out := "Derived by replaying the ledger for each bolt as at " + p.AsOf.String() + " — " + strings.Join(parts, "; ") + "."
	if len(a.Unmeasured) > 0 {
		out += fmt.Sprintf(" Excluded as unmeasured: %s.", strings.Join(a.Unmeasured, ", "))
	}
	if len(a.Unreconciled) > 0 {
		out += fmt.Sprintf(" Excluded as unreconciled: %s.", strings.Join(a.Unreconciled, ", "))
	}
	return out
}
