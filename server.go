package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/fabric-bolt-thaan-barcode-remnant-length/internal/bolts"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
//
// One rule governs the whole API surface and is worth stating once: LENGTHS
// AND MONEY CROSS THIS BOUNDARY AS STRINGS. JSON numbers are IEEE doubles in
// every browser, so sending 12.5 as a number and multiplying it by a rate is
// exactly the float arithmetic the data model exists to avoid. The client
// sends "12.5" and the server parses it to integer millimetres before anything
// touches it.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/bolt", s.handleBolt)
	s.mux.HandleFunc("GET /api/availability", s.handleAvailability)
	s.mux.HandleFunc("GET /api/stock", s.handleStock)
	s.mux.HandleFunc("GET /api/remnants", s.handleRemnants)
	s.mux.HandleFunc("GET /api/movement", s.handleMovement)
	s.mux.HandleFunc("GET /api/drift", s.handleDrift)
	s.mux.HandleFunc("GET /api/measure-list", s.handleMeasureList)
	s.mux.HandleFunc("GET /api/label.svg", s.handleLabel)
	s.mux.HandleFunc("GET /api/stock.csv", s.handleStockCSV)
	s.mux.HandleFunc("GET /api/ledger.csv", s.handleLedgerCSV)

	s.mux.HandleFunc("POST /api/entry", s.handleEntry)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
}

// asOf is the date every derived figure is taken as at: today, or a date in the
// query string for looking back.
func (s *Server) asOf(r *http.Request) (bolts.Date, error) {
	text := strings.TrimSpace(r.URL.Query().Get("asOf"))
	if text == "" {
		return bolts.Today(s.now()), nil
	}
	return bolts.ParseDate(text)
}

// ---------- reads ----------

type optionInfo struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type stateResponse struct {
	Today    bolts.Date          `json:"today"`
	AsOf     bolts.Date          `json:"asOf"`
	DataFile string              `json:"dataFile"`
	Shop     bolts.Shop          `json:"shop"`
	Settings bolts.Settings      `json:"settings"`
	Currency string              `json:"currency"`
	Bolts    []*bolts.BoltState  `json:"bolts"`
	Faults   []bolts.Fault       `json:"faults"`
	Designs  []bolts.DesignIndex `json:"designs"`
	Racks    []string            `json:"racks"`
	Ledger   []bolts.LedgerLine  `json:"ledger"`
	Kinds    []optionInfo        `json:"kinds"`
	Bases    []optionInfo        `json:"bases"`
	Widths   []optionInfo        `json:"widths"`
	Counts   countsInfo          `json:"counts"`
	Defaults bolts.Settings      `json:"defaults"`
	Unmarked string              `json:"unmarkedLot"`
}

type countsInfo struct {
	Bolts         int `json:"bolts"`
	Verified      int `json:"verified"`
	Unverified    int `json:"unverified"`
	LengthUnknown int `json:"lengthUnknown"`
	Remnants      int `json:"remnants"`
	Faulted       int `json:"faulted"`
	Entries       int `json:"entries"`
}

// commonWidths are the cloth widths a counter actually meets, each with its
// exact millimetre value. They are offered as a list so a width never has to
// be typed as an inch figure the tool would have to round — and every option
// carries an explicit value, never its own label text.
func commonWidths() []optionInfo {
	return []optionInfo{
		{Value: "914", Label: "36 in · 914 mm (standard)"},
		{Value: "1118", Label: "44 in · 1118 mm (poplin, shirting)"},
		{Value: "1143", Label: "45 in · 1143 mm"},
		{Value: "1219", Label: "48 in · 1219 mm"},
		{Value: "1397", Label: "55 in · 1397 mm"},
		{Value: "1473", Label: "58 in · 1473 mm (suiting)"},
		{Value: "1524", Label: "60 in · 1524 mm"},
		{Value: "2032", Label: "80 in · 2032 mm (sheeting)"},
		{Value: "2286", Label: "90 in · 2286 mm (wide bedsheeting)"},
	}
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := stateResponse{
		Today:    bolts.Today(s.now()),
		AsOf:     asOf,
		DataFile: s.store.Path(),
		Defaults: bolts.DefaultSettings(),
		Widths:   commonWidths(),
		Unmarked: bolts.UnmarkedLot,
		Bolts:    []*bolts.BoltState{},
		Faults:   []bolts.Fault{},
		Designs:  []bolts.DesignIndex{},
		Racks:    []string{},
		Ledger:   []bolts.LedgerLine{},
	}
	for _, k := range bolts.AllKinds() {
		out.Kinds = append(out.Kinds, optionInfo{Value: string(k), Label: k.Label()})
	}
	for _, b := range bolts.AllBases() {
		out.Bases = append(out.Bases, optionInfo{Value: string(b), Label: b.Label()})
	}

	s.store.Read(func(reg *bolts.Register) {
		out.Shop, out.Settings = reg.Shop, reg.Settings
		out.Currency = reg.CurrencySymbol()
		p := reg.Replay(asOf)
		out.Bolts = append(out.Bolts, p.List()...)
		out.Faults = append(out.Faults, p.Faults...)
		out.Designs = append(out.Designs, p.Designs()...)
		out.Ledger = append(out.Ledger, reg.Ledger(p, "", true)...)
		out.Counts.Entries = len(reg.Entries)
		racks := map[string]bool{}
		for _, b := range p.List() {
			out.Counts.Bolts++
			if b.Rack != "" {
				racks[b.Rack] = true
			}
			switch {
			case len(b.Faults) > 0:
				out.Counts.Faulted++
			case !b.RemainingKnown:
				out.Counts.LengthUnknown++
			}
			if b.Verified {
				out.Counts.Verified++
			} else {
				out.Counts.Unverified++
			}
			if b.Remnant {
				out.Counts.Remnants++
			}
		}
		for rack := range racks {
			out.Racks = append(out.Racks, rack)
		}
	})
	sortStrings(out.Racks)
	writeJSON(w, http.StatusOK, out)
}

type boltResponse struct {
	Bolt    *bolts.BoltState   `json:"bolt"`
	Ledger  []bolts.LedgerLine `json:"ledger"`
	AsOf    bolts.Date         `json:"asOf"`
	Value   string             `json:"value"`
	ValueOK bool               `json:"valueKnown"`
}

func (s *Server) handleBolt(w http.ResponseWriter, r *http.Request) {
	code := bolts.NormaliseCode(r.URL.Query().Get("code"))
	if code == "" {
		writeError(w, http.StatusBadRequest, errors.New("which bolt? scan or type the bolt code"))
		return
	}
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out boltResponse
	var found bool
	s.store.Read(func(reg *bolts.Register) {
		p := reg.Replay(asOf)
		b := p.Bolt(code)
		if b == nil {
			return
		}
		found = true
		out = boltResponse{Bolt: b, Ledger: reg.Ledger(p, code, true), AsOf: asOf}
		if b.RemainingKnown && b.RatePerMetreMinor > 0 && len(b.Faults) == 0 {
			out.Value = bolts.FormatMinor(bolts.ValueMinor(b.RemainingMM, b.RatePerMetreMinor))
			out.ValueOK = true
		}
	})
	if !found {
		// A scan that finds nothing is not an empty bolt. 404 says exactly
		// that, and the interface shows it as a refusal rather than an empty
		// screen.
		writeError(w, http.StatusNotFound, fmt.Errorf(
			"there is no bolt %s on this register. That is NOT an empty bolt — it is an unknown one: either this label belongs to a roll nobody has booked in, or the code was mistyped", code))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAvailability(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	q := r.URL.Query()
	needMM := int64(0)
	if text := strings.TrimSpace(q.Get("metres")); text != "" {
		needMM, err = bolts.ParseMetres(text)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	var out bolts.Answer
	s.store.Read(func(reg *bolts.Register) {
		out = reg.Replay(asOf).Available(reg.Settings, q.Get("design"), q.Get("lot"), needMM)
	})
	writeJSON(w, http.StatusOK, out)
}

type stockResponse struct {
	AsOf      bolts.Date       `json:"asOf"`
	Rows      []bolts.StockRow `json:"rows"`
	Valuation bolts.Valuation  `json:"valuation"`
	Currency  string           `json:"currency"`
}

func (s *Server) handleStock(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := stockResponse{AsOf: asOf, Rows: []bolts.StockRow{}}
	s.store.Read(func(reg *bolts.Register) {
		rows, val := reg.Replay(asOf).StockSheet(reg.Settings, reg.Shop.Currency)
		out.Rows, out.Valuation, out.Currency = rows, val, reg.CurrencySymbol()
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRemnants(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out bolts.RemnantReport
	var currency string
	s.store.Read(func(reg *bolts.Register) {
		out = reg.Replay(asOf).Remnants(reg.Settings, reg.Shop.Currency)
		currency = reg.CurrencySymbol()
	})
	writeJSON(w, http.StatusOK, struct {
		bolts.RemnantReport
		Currency string     `json:"currency"`
		AsOf     bolts.Date `json:"asOf"`
	}{out, currency, asOf})
}

func (s *Server) handleMovement(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	days := 0
	if text := strings.TrimSpace(r.URL.Query().Get("days")); text != "" {
		days, err = strconv.Atoi(text)
		if err != nil || days <= 0 || days > 3650 {
			writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a number of days", text))
			return
		}
	}
	rows := []bolts.MovementRow{}
	window := days
	s.store.Read(func(reg *bolts.Register) {
		if window == 0 {
			window = reg.Settings.MovementWindowDays
		}
		rows = append(rows, reg.Replay(asOf).Movement(reg.Settings, window)...)
	})
	writeJSON(w, http.StatusOK, struct {
		AsOf       bolts.Date          `json:"asOf"`
		WindowDays int                 `json:"windowDays"`
		Rows       []bolts.MovementRow `json:"rows"`
	}{asOf, window, rows})
}

func (s *Server) handleDrift(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out bolts.DriftReport
	s.store.Read(func(reg *bolts.Register) { out = reg.Replay(asOf).Drift() })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleMeasureList(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	tasks := []bolts.MeasureTask{}
	s.store.Read(func(reg *bolts.Register) {
		tasks = append(tasks, reg.Replay(asOf).MeasureList(reg.Settings)...)
	})
	writeJSON(w, http.StatusOK, struct {
		AsOf  bolts.Date          `json:"asOf"`
		Tasks []bolts.MeasureTask `json:"tasks"`
	}{asOf, tasks})
}

func (s *Server) handleLabel(w http.ResponseWriter, r *http.Request) {
	code := bolts.NormaliseCode(r.URL.Query().Get("code"))
	if code == "" {
		writeError(w, http.StatusBadRequest, errors.New("which bolt?"))
		return
	}
	var svg string
	var err error
	s.store.Read(func(reg *bolts.Register) {
		p := reg.Replay(bolts.Today(s.now()))
		var in bolts.LabelInput
		in, err = p.LabelFor(reg.Shop, code)
		if err != nil {
			return
		}
		svg, err = bolts.BoltLabelSVG(in)
	})
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Content-Disposition", "inline; filename=\"bolt-"+code+".svg\"")
	_, _ = io.WriteString(w, svg)
}

func (s *Server) handleStockCSV(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var body string
	var buildErr error
	s.store.Read(func(reg *bolts.Register) {
		body, buildErr = reg.Replay(asOf).StockCSV(reg.Settings, reg.Shop)
	})
	if buildErr != nil {
		writeError(w, http.StatusInternalServerError, buildErr)
		return
	}
	writeCSV(w, "bolt-stock-sheet-"+asOf.String()+".csv", body)
}

func (s *Server) handleLedgerCSV(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var body string
	var buildErr error
	s.store.Read(func(reg *bolts.Register) {
		body, buildErr = reg.LedgerCSV(reg.Replay(asOf))
	})
	if buildErr != nil {
		writeError(w, http.StatusInternalServerError, buildErr)
		return
	}
	writeCSV(w, "bolt-ledger-"+asOf.String()+".csv", body)
}

// ---------- the one write ----------

// entryRequest is the shape the interface posts. Every length and money figure
// is a STRING of a decimal number, parsed here into integer millimetres or
// minor units; see the note on Server.
type entryRequest struct {
	Kind       string `json:"kind"`
	BoltCode   string `json:"boltCode"`
	EventDate  string `json:"eventDate"`
	Metres     string `json:"metres"`
	Basis      string `json:"basis"`
	Reason     string `json:"reason"`
	Ref        string `json:"ref"`
	Customer   string `json:"customer"`
	Rack       string `json:"rack"`
	By         string `json:"by"`
	Note       string `json:"note"`
	Supersedes int    `json:"supersedes"`

	Design       string `json:"design"`
	ShadeLot     string `json:"shadeLot"`
	WidthMM      string `json:"widthMM"`
	RatePerMetre string `json:"ratePerMetre"`
	Supplier     string `json:"supplier"`
	SupplierRef  string `json:"supplierRef"`
}

func (s *Server) handleEntry(w http.ResponseWriter, r *http.Request) {
	var req entryRequest
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	// Every value that came out of a <select> is checked here rather than
	// trusted: a form can post anything, and a placeholder option that was
	// never given an explicit value posts its own label text.
	kind := bolts.Kind(strings.TrimSpace(req.Kind))
	known := false
	for _, k := range bolts.AllKinds() {
		if k == kind {
			known = true
		}
	}
	if !known {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not an entry this register keeps; it is one of receive, cut, remeasure or relocate", req.Kind))
		return
	}

	entry := bolts.Entry{
		Kind: kind, BoltCode: req.BoltCode, Reason: req.Reason, Ref: req.Ref,
		Customer: req.Customer, Rack: req.Rack, By: req.By, Note: req.Note,
		Supersedes: req.Supersedes,
	}
	if text := strings.TrimSpace(req.EventDate); text != "" {
		date, err := bolts.ParseDate(text)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		entry.EventDate = date
	}

	if kind == bolts.KindReceive {
		basis := bolts.LengthBasis(strings.TrimSpace(req.Basis))
		valid := false
		for _, b := range bolts.AllBases() {
			if b == basis {
				valid = true
			}
		}
		if !valid {
			writeError(w, http.StatusBadRequest, fmt.Errorf(
				"%q is not a basis for a starting length; it is measured, supplier-label or not-recorded. If nobody measured the bolt, say not-recorded — do not guess a length", req.Basis))
			return
		}
		entry.Basis = basis
		width, err := strconv.ParseInt(strings.TrimSpace(req.WidthMM), 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a cloth width in millimetres", req.WidthMM))
			return
		}
		rate := int64(0)
		if text := strings.TrimSpace(req.RatePerMetre); text != "" {
			rate, err = bolts.ParseMinor(text)
			if err != nil {
				writeError(w, http.StatusBadRequest, err)
				return
			}
		}
		entry.Bolt = &bolts.BoltDetails{
			Design: req.Design, ShadeLot: req.ShadeLot, WidthMM: width, Rack: req.Rack,
			RatePerMetreMinor: rate, Supplier: req.Supplier, SupplierRef: req.SupplierRef,
		}
	}

	if needsLength(kind, entry.Basis) {
		mm, err := bolts.ParseMetres(req.Metres)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		entry.LengthMM = mm
	}

	var saved bolts.Entry
	err := s.store.Write(func(reg *bolts.Register) error {
		var err error
		saved, err = reg.Append(entry, s.now())
		return err
	})
	if err != nil {
		// A reconciliation fault is a conflict between what was asked for and
		// what the cloth can physically do: 409, not 400, and the message is
		// the one the report would show.
		var fault bolts.Fault
		if errors.As(err, &fault) {
			writeError(w, http.StatusConflict, err)
			return
		}
		writeError(w, http.StatusBadRequest, err)
		return
	}

	asOf := bolts.Today(s.now())
	var out boltResponse
	s.store.Read(func(reg *bolts.Register) {
		p := reg.Replay(asOf)
		out = boltResponse{Bolt: p.Bolt(saved.BoltCode), Ledger: reg.Ledger(p, saved.BoltCode, true), AsOf: asOf}
	})
	writeJSON(w, http.StatusOK, out)
}

// needsLength says whether this kind of entry carries a metre figure at all. A
// receive with no recorded starting length does not, and asking for one would
// be asking somebody to invent it.
func needsLength(kind bolts.Kind, basis bolts.LengthBasis) bool {
	switch kind {
	case bolts.KindCut, bolts.KindRemeasure:
		return true
	case bolts.KindReceive:
		return basis != bolts.BasisNotRecorded
	default:
		return false
	}
}

type settingsRequest struct {
	ShopName           string `json:"shopName"`
	Place              string `json:"place"`
	Currency           string `json:"currency"`
	RemnantThreshold   string `json:"remnantThresholdMetres"`
	MovementWindowDays int    `json:"movementWindowDays"`
	ReverifyAfterDays  int    `json:"reverifyAfterDays"`
	ReverifyAfterCut   string `json:"reverifyAfterCutMetres"`
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var req settingsRequest
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency != "INR" && currency != "PHP" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a currency this tool prints; it is INR or PHP", req.Currency))
		return
	}
	threshold, err := bolts.ParseMetres(req.RemnantThreshold)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("remnant threshold: %w", err))
		return
	}
	reverifyCut, err := bolts.ParseMetres(req.ReverifyAfterCut)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("re-measure threshold: %w", err))
		return
	}
	if req.MovementWindowDays <= 0 || req.MovementWindowDays > 3650 {
		writeError(w, http.StatusBadRequest, errors.New("the movement window has to be between 1 and 3650 days"))
		return
	}
	if req.ReverifyAfterDays <= 0 || req.ReverifyAfterDays > 3650 {
		writeError(w, http.StatusBadRequest, errors.New("the re-measure interval has to be between 1 and 3650 days"))
		return
	}
	err = s.store.Write(func(reg *bolts.Register) error {
		reg.Shop = bolts.Shop{Name: strings.TrimSpace(req.ShopName), Place: strings.TrimSpace(req.Place), Currency: currency}
		reg.Settings = bolts.Settings{
			RemnantThresholdMM: threshold,
			MovementWindowDays: req.MovementWindowDays,
			ReverifyAfterDays:  req.ReverifyAfterDays,
			ReverifyAfterCutMM: reverifyCut,
		}
		reg.Normalise()
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

func readJSON(w http.ResponseWriter, r *http.Request, into any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return fmt.Errorf("the request could not be read: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		// The response is already half-written; there is nowhere to report
		// this but the log, and the client will see a truncated body and
		// surface it as an error rather than as an empty result.
		fmt.Println("could not write the response:", err)
	}
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func writeCSV(w http.ResponseWriter, filename, body string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	_, _ = io.WriteString(w, body)
}

func sortStrings(in []string) {
	for i := 1; i < len(in); i++ {
		for j := i; j > 0 && in[j] < in[j-1]; j-- {
			in[j], in[j-1] = in[j-1], in[j]
		}
	}
}
