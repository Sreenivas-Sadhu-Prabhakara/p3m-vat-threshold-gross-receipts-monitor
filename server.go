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

	"github.com/sreenivas-sadhu-prabhakara/p3m-vat-threshold-gross-receipts-monitor/internal/vatwatch"
)

// maxBodyBytes caps every request body. A year of daily invoices as CSV is
// well inside this.
const maxBodyBytes = 8 << 20 // 8 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	today func() vatwatch.Date
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), today: vatwatch.Today}
	s.mux.Handle("GET /", http.FileServerFS(s.ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/receipts.csv", s.handleExport)
	s.mux.HandleFunc("POST /api/receipts.csv", s.handleImport)
	s.mux.HandleFunc("POST /api/entry", s.handleAddEntry)
	s.mux.HandleFunc("PUT /api/entry", s.handleUpdateEntry)
	s.mux.HandleFunc("DELETE /api/entry", s.handleDeleteEntry)
	s.mux.HandleFunc("PUT /api/checklist", s.handleChecklist)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading somebody's sales figures.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	// A write must come from the tool's own page. A browser attaches Origin to
	// every cross-site write, so one that names another host is refused.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			writeError(w, http.StatusForbidden, errors.New("this request did not come from the tool's own page"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

// ---------- reads ----------

type stateResponse struct {
	Today     vatwatch.Date     `json:"today"`
	DataFile  string            `json:"dataFile"`
	Warnings  []string          `json:"warnings"`
	Settings  vatwatch.Settings `json:"settings"`
	Defaults  vatwatch.Settings `json:"defaults"`
	Entries   []vatwatch.Entry  `json:"entries"`
	Checklist []vatwatch.Item   `json:"checklist"`
	Status    vatwatch.Status   `json:"status"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	asOf := s.today()
	if raw := strings.TrimSpace(r.URL.Query().Get("asOf")); raw != "" {
		parsed, err := vatwatch.ParseDate(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		asOf = parsed
	}
	out := stateResponse{
		Today:    s.today(),
		DataFile: s.store.Path(),
		Warnings: append([]string{}, s.store.Warnings()...),
		Defaults: vatwatch.DefaultSettings(),
		Entries:  []vatwatch.Entry{},
	}
	s.store.Read(func(l *vatwatch.Ledger) {
		out.Settings = l.Settings
		out.Entries = append(out.Entries, l.Entries...)
		out.Checklist = l.ChecklistItems()
		out.Status = vatwatch.Assess(l, asOf)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="gross-receipts.csv"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the owner simply downloads it again.
	s.store.Read(func(l *vatwatch.Ledger) {
		_ = vatwatch.WriteCSV(w, l)
	})
}

// ---------- writes ----------

// entryRequest takes the amount as the owner typed it, so the one parser that
// is tested decides what "1,234.50" means and the browser never does sums.
type entryRequest struct {
	ID     int64  `json:"id"`
	Date   string `json:"date"`
	Amount string `json:"amount"`
	Class  string `json:"class"`
	Ref    string `json:"ref"`
	Note   string `json:"note"`
	Source string `json:"source"`
}

func (in entryRequest) entry() (vatwatch.Entry, error) {
	amount, err := vatwatch.ParsePesos(in.Amount)
	if err != nil {
		return vatwatch.Entry{}, err
	}
	return vatwatch.Entry{
		ID: in.ID, Date: vatwatch.Date(in.Date), Amount: amount, Class: vatwatch.Class(in.Class),
		Ref: in.Ref, Note: in.Note, Source: in.Source,
	}, nil
}

func (s *Server) handleAddEntry(w http.ResponseWriter, r *http.Request) {
	s.putEntry(w, r, (*vatwatch.Ledger).Add)
}

func (s *Server) handleUpdateEntry(w http.ResponseWriter, r *http.Request) {
	s.putEntry(w, r, (*vatwatch.Ledger).Update)
}

func (s *Server) putEntry(w http.ResponseWriter, r *http.Request, apply func(*vatwatch.Ledger, vatwatch.Entry) (vatwatch.Entry, error)) {
	var in entryRequest
	if err := decodeBody(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	entry, err := in.entry()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved vatwatch.Entry
	if err := s.store.Write(func(l *vatwatch.Ledger) error {
		var err error
		saved, err = apply(l, entry)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteEntry(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("which entry? give its id"))
		return
	}
	if err := s.store.Write(func(l *vatwatch.Ledger) error {
		if !l.Remove(id) {
			return fmt.Errorf("there is no entry numbered %d", id)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"removed": id})
}

type checklistRequest struct {
	Key  string `json:"key"`
	Done bool   `json:"done"`
}

func (s *Server) handleChecklist(w http.ResponseWriter, r *http.Request) {
	var in checklistRequest
	if err := decodeBody(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(l *vatwatch.Ledger) error {
		return l.SetChecklist(in.Key, in.Done)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

// settingsRequest takes the threshold as typed, like an entry's amount, and
// rates and alert levels as percentages a person reads: 12 and 70, 85, 95.
type settingsRequest struct {
	Business            string   `json:"business"`
	Threshold           string   `json:"threshold"`
	TiersPct            []string `json:"tiersPct"`
	VATRatePct          string   `json:"vatRatePct"`
	PaceMonths          int      `json:"paceMonths"`
	DeadlineMonthsAfter int      `json:"deadlineMonthsAfter"`
	VATRegisteredFrom   string   `json:"vatRegisteredFrom"`
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	next := vatwatch.Settings{
		Business:            in.Business,
		PaceMonths:          in.PaceMonths,
		DeadlineMonthsAfter: in.DeadlineMonthsAfter,
		VATRegisteredFrom:   vatwatch.Date(strings.TrimSpace(in.VATRegisteredFrom)),
	}
	var err error
	if next.Threshold, err = vatwatch.ParsePesos(in.Threshold); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("threshold: %w", err))
		return
	}
	if next.VATRateBp, err = percentToBp(in.VATRatePct); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("VAT rate: %w", err))
		return
	}
	for _, raw := range in.TiersPct {
		tier, err := percentToBp(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("alert level: %w", err))
			return
		}
		next.TiersBp = append(next.TiersBp, tier)
	}
	if err := next.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(l *vatwatch.Ledger) error {
		l.Settings = next
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, next)
}

// percentToBp reads "12", "12.5" or "12.50%" as basis points. A percentage
// with up to two decimals is the same shape as pesos and centavos, so the
// money parser reads it exactly.
func percentToBp(raw string) (int, error) {
	bp, err := vatwatch.ParsePesos(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	if err != nil || bp < 0 || bp > 10_000 {
		return 0, fmt.Errorf("%q is not a percentage", raw)
	}
	return int(bp), nil
}

type importResponse struct {
	Mode       string   `json:"mode"`
	Added      int      `json:"added"`
	Duplicates int      `json:"duplicates"`
	Entries    int      `json:"entries"`
	Warnings   []string `json:"warnings"`
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	imported, warnings, err := vatwatch.ReadCSV(strings.NewReader(string(body)))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	if mode == "" {
		mode = "append"
	}
	if mode != "append" && mode != "replace" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("mode %q is not \"append\" or \"replace\"", mode))
		return
	}
	if mode == "replace" && len(imported) == 0 {
		// An empty or unreadable file must not be able to wipe the ledger.
		writeError(w, http.StatusBadRequest, errors.New("no entries could be read from that file, so nothing was replaced"))
		return
	}
	out := importResponse{Mode: mode, Warnings: warnings}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}
	if err := s.store.Write(func(l *vatwatch.Ledger) error {
		if mode == "replace" {
			l.Entries = nil
		}
		for _, entry := range imported {
			if mode == "append" && l.Has(entry) {
				out.Duplicates++
				continue
			}
			if _, err := l.Add(entry); err != nil {
				return err
			}
			out.Added++
		}
		out.Entries = len(l.Entries)
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- plumbing ----------

func decodeBody(w http.ResponseWriter, r *http.Request, target any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
