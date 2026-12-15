package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var fixedNow = time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC)

func testServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	store, err := OpenStore(filepath.Join(dir, "register.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(store, os.DirFS(dir))
	s.now = func() time.Time { return fixedNow }
	return s
}

func post(t *testing.T, s *Server, path, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func get(t *testing.T, s *Server, path string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

const receiveBody = `{"kind":"receive","boltCode":"TH-0001","eventDate":"2026-12-01",
 "basis":"measured","metres":"30.5","design":"COTTON POPLIN 44","shadeLot":"L-2208",
 "widthMM":"1118","ratePerMetre":"180.50","rack":"A1","supplier":"Mill","supplierRef":"","by":"Raju",
 "reason":"","ref":"","customer":"","note":"","supersedes":0}`

func TestAPIRecordsABoltAndDerivesTheRemainder(t *testing.T) {
	s := testServer(t)
	rec, _ := post(t, s, "/api/entry", receiveBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("receive: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = post(t, s, "/api/entry", `{"kind":"cut","boltCode":"th-0001","metres":"2.35","ref":"B-14","customer":"Shanti",
	 "eventDate":"","basis":"","reason":"","rack":"","by":"Raju","note":"","supersedes":0,
	 "design":"","shadeLot":"","widthMM":"","ratePerMetre":"","supplier":"","supplierRef":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("cut: %d %s", rec.Code, rec.Body.String())
	}

	_, state := get(t, s, "/api/bolt?code=TH-0001")
	bolt := state["bolt"].(map[string]any)
	if bolt["remainingMM"].(float64) != 28_150 {
		t.Fatalf("remaining = %v mm, want 28150", bolt["remainingMM"])
	}
	if bolt["remainingKnown"] != true || bolt["verified"] != true {
		t.Errorf("the bolt should be known and verified: %v", bolt)
	}
	// 28.150 m at ₹180.50 = ₹5081.08 (5081.0750 rounded half up).
	if state["value"] != "5081.08" {
		t.Errorf("value = %v, want 5081.08", state["value"])
	}
}

func TestAPIRefusesACutLongerThanTheBoltWithAConflict(t *testing.T) {
	s := testServer(t)
	post(t, s, "/api/entry", receiveBody)
	rec, out := post(t, s, "/api/entry", `{"kind":"cut","boltCode":"TH-0001","metres":"40",
	 "eventDate":"","basis":"","reason":"","ref":"","customer":"","rack":"","by":"","note":"","supersedes":0,
	 "design":"","shadeLot":"","widthMM":"","ratePerMetre":"","supplier":"","supplierRef":""}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("a cut longer than the bolt is a conflict with physical reality, got %d", rec.Code)
	}
	msg, _ := out["error"].(string)
	for _, want := range []string{"TH-0001", "40.000", "30.500", "9.500"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the refusal must name the bolt and the discrepancy; %q missing from %q", want, msg)
		}
	}
}

func TestAPIScanOfAnUnknownBoltIs404AndSaysItIsNotEmpty(t *testing.T) {
	s := testServer(t)
	rec, out := get(t, s, "/api/bolt?code=TH-9999")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("got %d, want 404", rec.Code)
	}
	if !strings.Contains(out["error"].(string), "NOT an empty bolt") {
		t.Errorf("a lookup miss must not read as an empty bolt: %q", out["error"])
	}
}

func TestAPIValidatesSelectValuesServerSide(t *testing.T) {
	// A form can post anything, including an <option> that was never given an
	// explicit value and so posted its own label text.
	s := testServer(t)
	for _, body := range []string{
		strings.Replace(receiveBody, `"kind":"receive"`, `"kind":"— choose —"`, 1),
		strings.Replace(receiveBody, `"basis":"measured"`, `"basis":"— not measured —"`, 1),
		strings.Replace(receiveBody, `"widthMM":"1118"`, `"widthMM":"44 in"`, 1),
	} {
		rec, _ := post(t, s, "/api/entry", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("a label posted as a value must be refused, got %d for %s", rec.Code, body[:40])
		}
	}
}

func TestAPIRefusesAStartingLengthItCannotRepresent(t *testing.T) {
	s := testServer(t)
	rec, out := post(t, s, "/api/entry", strings.Replace(receiveBody, `"metres":"30.5"`, `"metres":"30.5123"`, 1))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("got %d, want 400", rec.Code)
	}
	if !strings.Contains(out["error"].(string), "three") {
		t.Errorf("the refusal should explain the limit: %q", out["error"])
	}
}

func TestAPIBooksInABoltWithNoStartingLength(t *testing.T) {
	s := testServer(t)
	body := strings.Replace(receiveBody, `"basis":"measured"`, `"basis":"not-recorded"`, 1)
	body = strings.Replace(body, `"metres":"30.5"`, `"metres":""`, 1)
	rec, _ := post(t, s, "/api/entry", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("a bolt nobody measured must still be bookable: %d %s", rec.Code, rec.Body.String())
	}
	_, out := get(t, s, "/api/bolt?code=TH-0001")
	bolt := out["bolt"].(map[string]any)
	if bolt["remainingKnown"] != false || bolt["startKnown"] != false {
		t.Fatalf("this bolt has no length and must not claim one: %v", bolt)
	}
	if out["valueKnown"] != false {
		t.Error("a bolt with no length has no value")
	}
	remaining := bolt["remaining"].(map[string]any)
	if !strings.Contains(remaining["sentence"].(string), "NOT KNOWN") {
		t.Errorf("the derivation must say so: %q", remaining["sentence"])
	}
}

func TestAPIAvailabilityKeepsLotsApart(t *testing.T) {
	s := testServer(t)
	post(t, s, "/api/entry", receiveBody)
	second := strings.Replace(receiveBody, `"boltCode":"TH-0001"`, `"boltCode":"TH-0002"`, 1)
	second = strings.Replace(second, `"shadeLot":"L-2208"`, `"shadeLot":"L-2301"`, 1)
	post(t, s, "/api/entry", second)

	rec, out := get(t, s, "/api/availability?design=COTTON+POPLIN+44&metres=50")
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if out["outcome"] != "spans-lots" {
		t.Fatalf("outcome = %v, want spans-lots", out["outcome"])
	}
	if out["bestLotMM"].(float64) != 30_500 {
		t.Errorf("the best single lot is 30.500 m, got %v mm", out["bestLotMM"])
	}
	warnings, _ := out["warnings"].([]any)
	if len(warnings) == 0 || !strings.Contains(warnings[0].(string), "SHADE STEP") {
		t.Errorf("the shade-step warning must be first: %v", warnings)
	}
}

func TestAPILabelIsSVGAndRefusesAnUnknownBolt(t *testing.T) {
	s := testServer(t)
	post(t, s, "/api/entry", receiveBody)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/label.svg?code=TH-0001", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "image/svg+xml") {
		t.Errorf("content type = %q", got)
	}
	if !strings.Contains(rec.Body.String(), "LOT L-2208") {
		t.Error("the label must carry the shade lot")
	}
	rec2, _ := get(t, s, "/api/label.svg?code=TH-NOPE")
	if rec2.Code != http.StatusNotFound {
		t.Errorf("a label for a bolt that is not there = %d, want 404", rec2.Code)
	}
}

func TestAPIExportsCarryTheirUnitsAndCaveats(t *testing.T) {
	s := testServer(t)
	post(t, s, "/api/entry", receiveBody)
	for _, path := range []string{"/api/stock.csv", "/api/ledger.csv"} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", path, rec.Code)
		}
		if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
			t.Errorf("%s content type = %q", path, got)
		}
		if !strings.Contains(rec.Body.String(), "(m)") {
			t.Errorf("%s: every length column must carry its unit", path)
		}
	}
}

func TestAPISettingsRoundTripAndRejectNonsense(t *testing.T) {
	s := testServer(t)
	rec, _ := post(t, s, "/api/entry", receiveBody)
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(
		`{"shopName":"Test Cloth House","place":"Erode","currency":"INR","remnantThresholdMetres":"1.5",
		  "movementWindowDays":45,"reverifyAfterDays":60,"reverifyAfterCutMetres":"40"}`))
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body.String())
	}
	_, state := get(t, s, "/api/state")
	settings := state["settings"].(map[string]any)
	if settings["remnantThresholdMM"].(float64) != 1_500 {
		t.Errorf("remnant threshold = %v mm, want 1500", settings["remnantThresholdMM"])
	}
	if state["currency"] != "₹" {
		t.Errorf("currency symbol = %v", state["currency"])
	}

	for _, body := range []string{
		`{"shopName":"x","place":"","currency":"USD","remnantThresholdMetres":"1","movementWindowDays":30,"reverifyAfterDays":90,"reverifyAfterCutMetres":"50"}`,
		`{"shopName":"x","place":"","currency":"INR","remnantThresholdMetres":"-1","movementWindowDays":30,"reverifyAfterDays":90,"reverifyAfterCutMetres":"50"}`,
		`{"shopName":"x","place":"","currency":"INR","remnantThresholdMetres":"1","movementWindowDays":0,"reverifyAfterDays":90,"reverifyAfterCutMetres":"50"}`,
	} {
		rec = httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("nonsense settings got %d: %s", rec.Code, body)
		}
	}
}

func TestAPIStateCarriesTheCountsAndTheOptionValues(t *testing.T) {
	s := testServer(t)
	post(t, s, "/api/entry", receiveBody)
	_, state := get(t, s, "/api/state")
	counts := state["counts"].(map[string]any)
	if counts["bolts"].(float64) != 1 || counts["verified"].(float64) != 1 {
		t.Errorf("counts = %v", counts)
	}
	for _, key := range []string{"kinds", "bases", "widths"} {
		list, ok := state[key].([]any)
		if !ok || len(list) == 0 {
			t.Fatalf("%s is empty", key)
		}
		for _, item := range list {
			option := item.(map[string]any)
			if option["value"] == "" || option["value"] == option["label"] {
				t.Errorf("every option needs an explicit value distinct from its label: %v", option)
			}
		}
	}
}

func TestAPIRejectsAnUnknownFieldRatherThanIgnoringIt(t *testing.T) {
	s := testServer(t)
	rec, _ := post(t, s, "/api/entry", `{"kind":"cut","boltCode":"TH-1","metres":"1","somethingElse":true}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown field is a client that disagrees with this server about the shape; got %d", rec.Code)
	}
}
