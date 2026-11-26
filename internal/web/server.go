package web

import (
	"embed"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"time"

	"ferryshadow/internal/model"
	"ferryshadow/internal/shadow"
	"ferryshadow/internal/store"
	"ferryshadow/internal/ticket"
)

//go:embed static/*
var staticFS embed.FS

type Server struct {
	Store  *store.Store
	Hub    *shadow.Hub
	Online *shadow.OnlineHandler
}

func (s Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/report", s.handleReport)
	mux.HandleFunc("/api/export", s.handleExport)
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/bugs", s.handleBugs)
	mux.HandleFunc("/online/ticket", s.handleOnlineTicket)

	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	mux.Handle("/", http.FileServer(http.FS(static)))
	return mux
}

func (s Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"ok":   true,
		"hub":  s.Hub.Health(),
		"time": time.Now().UTC(),
	})
}

// handleOnlineTicket is the production-shaped entry point. It returns the old
// system response synchronously; the New-system call happens only in the hub.
func (s Server) handleOnlineTicket(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "POST a ticket Request JSON body", http.StatusMethodNotAllowed)
		return
	}
	var req model.Request
	if r.Body != nil {
		dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
		if err := dec.Decode(&req); err != nil && err != io.EOF {
			http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
			return
		}
	}
	if req.At.IsZero() {
		req.At = time.Now().UTC()
	}
	if req.ID == "" {
		req.ID = fmt.Sprintf("LIVE-%d", req.At.UnixNano())
	}
	if req.Endpoint == "" {
		req.Endpoint = model.EndpointPriceQuote
	}
	if req.PassengerCount <= 0 {
		req.PassengerCount = 1
	}
	if req.RequestedSeats <= 0 {
		req.RequestedSeats = req.PassengerCount
	}

	var resp *model.Response
	if s.Online != nil {
		resp = s.Online.Handle(req)
	} else {
		resp = ticket.OldService{}.Handle(req)
	}
	if resp == nil {
		http.Error(w, "old system returned nil", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if resp.HTTPStatus > 0 {
		w.WriteHeader(resp.HTTPStatus)
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func (s Server) handleBugs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"bugs": ticket.PlantedBugs})
}

func (s Server) handleReport(w http.ResponseWriter, r *http.Request) {
	q := parseQuery(r)
	report := s.Store.Report(q)
	writeJSON(w, report)
}

func (s Server) handleExport(w http.ResponseWriter, r *http.Request) {
	q := parseQuery(r)
	report := s.Store.Report(q)
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "json"
	}
	stamp := time.Now().UTC().Format("20060102-150405")
	switch format {
	case "csv":
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="ferry-shadow-%s.csv"`, stamp))
		writeCSV(w, report)
	default:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="ferry-shadow-%s.json"`, stamp))
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
	}
}

func parseQuery(r *http.Request) store.Query {
	q := r.URL.Query()
	out := store.Query{
		Endpoint: q.Get("endpoint"),
		Version:  q.Get("version"),
		Bucket:   q.Get("bucket"),
	}
	if out.Bucket == "" {
		out.Bucket = "day"
	}
	if v := q.Get("from"); v != "" {
		out.From = parseTimeParam(v, false)
	}
	if v := q.Get("to"); v != "" {
		out.To = parseTimeParam(v, true)
	}
	return out
}

func parseTimeParam(v string, endOfDay bool) time.Time {
	if len(v) == 10 {
		d, err := time.ParseInLocation("2006-01-02", v, time.UTC)
		if err != nil {
			return time.Time{}
		}
		if endOfDay {
			return d.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
		}
		return d
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeCSV(w http.ResponseWriter, report *store.Report) {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{
		"bucket", "bucket_label", "scope", "endpoint", "class_id", "field", "kind",
		"diff_requests", "total_requests", "diff_rate",
	})
	meta := map[string]store.ClassRow{}
	for _, c := range report.Classes {
		meta[c.ID] = c
	}
	for _, b := range report.Buckets {
		// Endpoint-level rows make before/after fix endpoint rates plottable.
		for ep, total := range b.EndpointTotals {
			diff := b.EndpointDiffRequests[ep]
			_ = cw.Write([]string{
				b.Start.Format(time.RFC3339), b.Label, "endpoint", ep, "", "", "",
				fmt.Sprint(diff), fmt.Sprint(total), fmt.Sprintf("%.8f", rate(diff, total)),
			})
		}
		// Class-level rows.
		for id, n := range b.ClassCounts {
			c := meta[id]
			total := b.EndpointTotals[c.Endpoint]
			_ = cw.Write([]string{
				b.Start.Format(time.RFC3339), b.Label, "class", c.Endpoint, id, c.Field, c.Kind,
				fmt.Sprint(n), fmt.Sprint(total), fmt.Sprintf("%.8f", rate(n, total)),
			})
		}
	}
	cw.Flush()
}

func rate(n, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(n) / float64(total)
}
