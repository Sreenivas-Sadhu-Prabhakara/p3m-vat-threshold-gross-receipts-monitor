package main

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/p3m-vat-threshold-gross-receipts-monitor/internal/vatwatch"
)

func newTestServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "ledger-data.json"))
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": {Data: []byte("<title>test</title>")}}
	server := NewServer(store, ui)
	server.today = func() vatwatch.Date { return "2026-12-08" }
	return server, store
}

func call(t *testing.T, server *Server, method, target, body string, into any) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, request)
	if into != nil {
		if err := json.Unmarshal(recorder.Body.Bytes(), into); err != nil {
			t.Fatalf("%s %s: %v in %q", method, target, err, recorder.Body.String())
		}
	}
	return recorder
}

func TestStateOnAnEmptyLedger(t *testing.T) {
	server, _ := newTestServer(t)
	var state stateResponse
	response := call(t, server, "GET", "/api/state", "", &state)
	if response.Code != 200 {
		t.Fatalf("status %d", response.Code)
	}
	if state.Today != "2026-12-08" || state.Status.AsOf != "2026-12-08" || state.Settings.Threshold != 300000000 {
		t.Errorf("state %+v", state)
	}
	if len(state.Checklist) == 0 || state.Entries == nil || state.Warnings == nil {
		t.Errorf("lists should be present, not null: %s", response.Body.String())
	}
	for header, want := range map[string]string{"X-Content-Type-Options": "nosniff", "Cache-Control": "no-store", "Referrer-Policy": "no-referrer"} {
		if got := response.Header().Get(header); got != want {
			t.Errorf("%s = %q", header, got)
		}
	}
	if response := call(t, server, "GET", "/api/state?asOf=31/12/2026", "", nil); response.Code != 400 {
		t.Errorf("a bad as-of date should be a 400, got %d", response.Code)
	}
}

func TestEntryLifecycleAndTheGaugeItDrives(t *testing.T) {
	server, _ := newTestServer(t)

	var saved vatwatch.Entry
	response := call(t, server, "POST", "/api/entry", `{"date":"2026-11-10","amount":"₱2,620,000.00","ref":"SI-1","note":"big order"}`, &saved)
	if response.Code != 200 || saved.ID != 1 || saved.Amount != 262000000 || saved.Class != vatwatch.Counted {
		t.Fatalf("status %d, saved %+v", response.Code, saved)
	}

	var state stateResponse
	call(t, server, "GET", "/api/state", "", &state)
	if state.Status.Rolling.Level != vatwatch.Near || state.Status.Rolling.PctBp != 8733 || state.Status.Breach != nil {
		t.Errorf("87.33%% of the threshold expected: %+v", state.Status.Rolling)
	}

	// A second sale takes it over the line.
	call(t, server, "POST", "/api/entry", `{"date":"2026-11-20","amount":"400000"}`, nil)
	call(t, server, "GET", "/api/state", "", &state)
	if b := state.Status.Breach; b == nil || b.Date != "2026-11-20" || b.RegisterBy != "2026-12-31" || b.DaysLeft != 23 {
		t.Fatalf("breach %+v", state.Status.Breach)
	}
	// Looking back to before that sale, the line had not been crossed.
	call(t, server, "GET", "/api/state?asOf=2026-11-19", "", &state)
	if state.Status.Breach != nil || state.Status.Later != 1 {
		t.Errorf("as of the 19th: breach %+v, later %d", state.Status.Breach, state.Status.Later)
	}

	// Correct the second sale down; the crossing goes away.
	response = call(t, server, "PUT", "/api/entry", `{"id":2,"date":"2026-11-20","amount":"40000"}`, &saved)
	if response.Code != 200 || saved.Amount != 4000000 {
		t.Fatalf("update: %d %+v", response.Code, saved)
	}
	call(t, server, "GET", "/api/state", "", &state)
	if state.Status.Breach != nil || state.Status.Rolling.Total != 266000000 {
		t.Errorf("after the correction: %+v", state.Status.Rolling)
	}

	if response := call(t, server, "DELETE", "/api/entry?id=2", "", nil); response.Code != 200 {
		t.Errorf("delete: %d", response.Code)
	}
	if response := call(t, server, "DELETE", "/api/entry?id=2", "", nil); response.Code != 404 {
		t.Errorf("deleting it twice should be a 404, got %d", response.Code)
	}
	if response := call(t, server, "DELETE", "/api/entry", "", nil); response.Code != 400 {
		t.Errorf("no id should be a 400, got %d", response.Code)
	}
	call(t, server, "GET", "/api/state", "", &state)
	if len(state.Entries) != 1 {
		t.Errorf("one entry should remain: %+v", state.Entries)
	}
}

func TestBadEntriesAreRefusedWithAReason(t *testing.T) {
	server, store := newTestServer(t)
	bodies := []string{
		`{"date":"2026-11-10","amount":"12.345"}`,
		`{"date":"2026-11-10","amount":""}`,
		`{"date":"2026-11-10","amount":"0"}`,
		`{"date":"2026-02-30","amount":"100"}`,
		`{"date":"2026-11-10","amount":"100","class":"zero-rated"}`,
		`{"date":"2026-11-10","amount":"100","surprise":true}`,
		`not json`,
	}
	for _, body := range bodies {
		var failure map[string]string
		response := call(t, server, "POST", "/api/entry", body, &failure)
		if response.Code != 400 || failure["error"] == "" {
			t.Errorf("%s → %d %v", body, response.Code, failure)
		}
	}
	if response := call(t, server, "PUT", "/api/entry", `{"id":5,"date":"2026-11-10","amount":"100"}`, nil); response.Code != 400 {
		t.Errorf("updating a missing entry: %d", response.Code)
	}
	store.Read(func(l *vatwatch.Ledger) {
		if len(l.Entries) != 0 {
			t.Errorf("refused entries were saved: %+v", l.Entries)
		}
	})
}

func TestWritesFromAnotherOriginAreRefused(t *testing.T) {
	server, store := newTestServer(t)
	send := func(origin string) int {
		request := httptest.NewRequest("POST", "/api/receipts.csv", strings.NewReader("2026-01-05,100\n"))
		request.Host = "127.0.0.1:8080"
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, request)
		return recorder.Code
	}
	if code := send("https://evil.example"); code != 403 {
		t.Errorf("a cross-site write got %d; want 403", code)
	}
	if code := send("http://127.0.0.1:8080"); code != 200 {
		t.Errorf("the tool's own page got %d", code)
	}
	if code := send(""); code != 200 {
		t.Errorf("a request with no Origin (curl, a script) got %d", code)
	}
	store.Read(func(l *vatwatch.Ledger) {
		if len(l.Entries) != 2 {
			t.Errorf("exactly the two allowed imports should have landed: %+v", l.Entries)
		}
	})
}

func TestImportAppendSkipsDuplicatesAndReplaceGuardsAgainstAnEmptyFile(t *testing.T) {
	server, _ := newTestServer(t)
	file := "date,amount,reference\n2026-01-05,1000,SI-1\n2026-01-06,2000,SI-2\n2026-01-07,oops,SI-3\n2026-01-08,500,\n"

	var report importResponse
	response := call(t, server, "POST", "/api/receipts.csv", file, &report)
	if response.Code != 200 || report.Added != 3 || report.Duplicates != 0 || report.Entries != 3 || len(report.Warnings) != 1 {
		t.Fatalf("first import: %d %+v", response.Code, report)
	}
	// The same file again: the two referenced rows are recognised, the cash
	// row with no reference is not.
	call(t, server, "POST", "/api/receipts.csv", file, &report)
	if report.Added != 1 || report.Duplicates != 2 || report.Entries != 4 {
		t.Errorf("second import: %+v", report)
	}

	response = call(t, server, "POST", "/api/receipts.csv?mode=replace", "2026-02-01,750\n", &report)
	if response.Code != 200 || report.Entries != 1 || report.Added != 1 {
		t.Errorf("replace: %d %+v", response.Code, report)
	}
	for _, body := range []string{"", "date,amount\n", "2026-02-30,100\n"} {
		if response := call(t, server, "POST", "/api/receipts.csv?mode=replace", body, nil); response.Code != 400 {
			t.Errorf("replacing with nothing readable (%q) got %d; want 400", body, response.Code)
		}
	}
	if response := call(t, server, "POST", "/api/receipts.csv?mode=merge", file, nil); response.Code != 400 {
		t.Errorf("unknown mode: %d", response.Code)
	}
	var state stateResponse
	call(t, server, "GET", "/api/state", "", &state)
	if len(state.Entries) != 1 || state.Entries[0].Amount != 75000 {
		t.Errorf("the ledger should still hold the one replaced entry: %+v", state.Entries)
	}
}

func TestExportIsACSVDownload(t *testing.T) {
	server, _ := newTestServer(t)
	call(t, server, "POST", "/api/entry", `{"date":"2026-11-10","amount":"1234.5","ref":"SI-1","class":"exempt"}`, nil)
	response := call(t, server, "GET", "/api/receipts.csv", "", nil)
	if !strings.HasPrefix(response.Header().Get("Content-Type"), "text/csv") || !strings.Contains(response.Header().Get("Content-Disposition"), "gross-receipts.csv") {
		t.Errorf("headers %v", response.Header())
	}
	want := "date,amount,class,reference,note,source\n2026-11-10,1234.50,exempt,SI-1,,\n"
	if response.Body.String() != want {
		t.Errorf("body %q", response.Body.String())
	}
}

func TestSettingsAreReadAsTypedAndValidated(t *testing.T) {
	server, _ := newTestServer(t)
	body := `{"business":"Aling Nena's","threshold":"1,500,000","tiersPct":["60","80","92.5"],"vatRatePct":"12%","paceMonths":6,"deadlineMonthsAfter":1,"vatRegisteredFrom":"2027-01-01"}`
	var saved vatwatch.Settings
	response := call(t, server, "PUT", "/api/settings", body, &saved)
	if response.Code != 200 {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
	if saved.Threshold != 150000000 || saved.VATRateBp != 1200 || saved.TiersBp[2] != 9250 || saved.PaceMonths != 6 || saved.VATRegisteredFrom != "2027-01-01" {
		t.Errorf("saved %+v", saved)
	}
	var state stateResponse
	call(t, server, "GET", "/api/state", "", &state)
	if state.Settings.Threshold != 150000000 || state.Status.Threshold != 150000000 || state.Defaults.Threshold != 300000000 {
		t.Errorf("state settings %+v", state.Settings)
	}

	bad := []string{
		`{"threshold":"0","tiersPct":["70","85","95"],"vatRatePct":"12","paceMonths":3}`,
		`{"threshold":"3000000","tiersPct":["85","70","95"],"vatRatePct":"12","paceMonths":3}`,
		`{"threshold":"3000000","tiersPct":["70","85"],"vatRatePct":"12","paceMonths":3}`,
		`{"threshold":"3000000","tiersPct":["70","85","95"],"vatRatePct":"twelve","paceMonths":3}`,
		`{"threshold":"3000000","tiersPct":["70","85","95"],"vatRatePct":"12","paceMonths":0}`,
		`{"threshold":"3000000","tiersPct":["70","85","95"],"vatRatePct":"12","paceMonths":3,"vatRegisteredFrom":"soon"}`,
	}
	for _, body := range bad {
		if response := call(t, server, "PUT", "/api/settings", body, nil); response.Code != 400 {
			t.Errorf("%s → %d", body, response.Code)
		}
	}
	call(t, server, "GET", "/api/state", "", &state)
	if state.Settings.Threshold != 150000000 {
		t.Errorf("a refused settings change altered the settings: %+v", state.Settings)
	}
}

func TestChecklistTicksAreSaved(t *testing.T) {
	server, _ := newTestServer(t)
	if response := call(t, server, "PUT", "/api/checklist", `{"key":"form-1905","done":true}`, nil); response.Code != 200 {
		t.Fatalf("status %d", response.Code)
	}
	if response := call(t, server, "PUT", "/api/checklist", `{"key":"nope","done":true}`, nil); response.Code != 400 {
		t.Errorf("unknown key: %d", response.Code)
	}
	var state stateResponse
	call(t, server, "GET", "/api/state", "", &state)
	ticked := 0
	for _, item := range state.Checklist {
		if item.Done {
			ticked++
			if item.Key != "form-1905" {
				t.Errorf("wrong item ticked: %s", item.Key)
			}
		}
	}
	if ticked != 1 {
		t.Errorf("%d items ticked", ticked)
	}
}

func TestTheInterfaceIsServedAndUnknownAPIPathsAreNot(t *testing.T) {
	server, _ := newTestServer(t)
	if response := call(t, server, "GET", "/", "", nil); response.Code != 200 || !strings.Contains(response.Body.String(), "<title>") {
		t.Errorf("index: %d", response.Code)
	}
	if response := call(t, server, "GET", "/api/nope", "", nil); response.Code != 404 {
		t.Errorf("unknown path: %d", response.Code)
	}
	if response := call(t, server, "POST", "/api/state", "", nil); response.Code != 405 {
		t.Errorf("wrong method: %d", response.Code)
	}
}
