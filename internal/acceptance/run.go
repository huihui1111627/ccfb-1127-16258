package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"time"

	"ferryshadow/internal/model"
	"ferryshadow/internal/shadow"
	"ferryshadow/internal/store"
	"ferryshadow/internal/ticket"
	"ferryshadow/internal/traffic"
)

const cleanVersion = "v1.4.0-clean-seed"

type Finding struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Endpoint        string   `json:"endpoint"`
	ExpectedField   string   `json:"expected_field"`
	Found           bool     `json:"found"`
	ClassID         string   `json:"class_id,omitempty"`
	Count           int      `json:"count"`
	Rate            float64  `json:"rate"`
	FeatureExpected string   `json:"feature_expected"`
	FeatureFound    bool     `json:"feature_found"`
	ConstantDelta   *float64 `json:"constant_delta,omitempty"`
}

type Isolation struct {
	Requests       int           `json:"requests"`
	OnlineTotal    time.Duration `json:"online_total"`
	OnlineMax      time.Duration `json:"online_max"`
	QueueCapacity  int           `json:"queue_capacity"`
	Dropped        int64         `json:"dropped"`
	Timeouts       int64         `json:"timeouts"`
	ResponsesOK    bool          `json:"responses_ok"`
	UnderThreshold bool          `json:"under_threshold"`
}

type Result struct {
	N                    int           `json:"n"`
	Seed                 int64         `json:"seed"`
	Elapsed              time.Duration `json:"elapsed"`
	IdentityOK           bool          `json:"identity_ok"`
	IdentityMismatches   int           `json:"identity_mismatches"`
	FirstMismatch        string        `json:"first_mismatch,omitempty"`
	BugHub               shadow.Health `json:"bug_hub"`
	Findings             []Finding     `json:"findings"`
	AllBugsFound         bool          `json:"all_bugs_found"`
	AllFeaturesFound     bool          `json:"all_features_found"`
	ConstantOneYuanFound bool          `json:"constant_one_yuan_found"`
	CleanDiffRequests    int           `json:"clean_diff_requests"`
	CleanNoiseIgnored    int           `json:"clean_noise_ignored"`
	NoiseFalsePositive   bool          `json:"noise_false_positive"`
	CleanHub             shadow.Health `json:"clean_hub"`
	Isolation            Isolation     `json:"isolation"`
}

func Run(n int, seed int64) *Result {
	started := time.Now()
	start := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	reqs := traffic.Generate(traffic.Config{N: n, Seed: seed, Start: start, End: end})

	res := &Result{N: n, Seed: seed, IdentityOK: true}
	st := store.New()
	acceptVersion := ticket.AcceptanceProfile().Version
	caller := func(_ context.Context, req model.Request) (*model.Response, string, error) {
		return ticket.NewService{Profile: ticket.AcceptanceProfile()}.Handle(req), acceptVersion, nil
	}
	hub := shadow.NewHub(st, caller, shadow.Config{
		Workers:   runtime.NumCPU() * 2,
		QueueSize: n + 1, // acceptance intentionally guarantees no shadow drop
		Timeout:   time.Second,
	})
	online := shadow.OnlineHandler{Old: ticket.OldService{}, Hub: hub}

	for _, req := range reqs {
		baseline := ticket.OldService{}.Handle(req)
		served := online.Handle(req)
		if !sameJSON(baseline, served) {
			res.IdentityOK = false
			res.IdentityMismatches++
			if res.FirstMismatch == "" {
				res.FirstMismatch = req.ID
			}
		}
	}
	hub.CloseAndWait()
	res.BugHub = hub.Health()

	report := st.Report(store.Query{Version: acceptVersion, Bucket: "day"})
	res.Findings = make([]Finding, 0, len(ticket.PlantedBugs))
	res.AllBugsFound = true
	res.AllFeaturesFound = true
	for _, bug := range ticket.PlantedBugs {
		f := Finding{
			ID: bug.ID, Title: bug.Title, Endpoint: bug.Endpoint,
			ExpectedField: bug.ExpectedField, FeatureExpected: bug.ExpectedFeature,
		}
		for _, class := range report.Classes {
			if class.Endpoint == bug.Endpoint && class.Field == bug.ExpectedField {
				f.Found = true
				f.ClassID = class.ID
				f.Count = class.Count
				f.Rate = class.Rate
				f.ConstantDelta = class.ConstantDelta
				for _, feature := range class.Features {
					if feature.Feature+"="+feature.Value == bug.ExpectedFeature {
						f.FeatureFound = true
					}
				}
				if class.ConstantDelta != nil && *class.ConstantDelta == 100 && class.Field == "data.rounding_fen" {
					res.ConstantOneYuanFound = true
				}
				break
			}
		}
		if !f.Found || f.Count < 50 {
			res.AllBugsFound = false
		}
		if !f.FeatureFound {
			res.AllFeaturesFound = false
		}
		res.Findings = append(res.Findings, f)
	}

	// Clean-profile pass: all planted faults disabled. Any remaining semantic
	// difference is an accidental diff / noise normalization false positive.
	cleanStore := store.New()
	cleanCaller := func(_ context.Context, req model.Request) (*model.Response, string, error) {
		return ticket.NewService{Profile: ticket.ProfileForVersion("v1.4.0")}.Handle(req), cleanVersion, nil
	}
	cleanHub := shadow.NewHub(cleanStore, cleanCaller, shadow.Config{
		Workers:   runtime.NumCPU() * 2,
		QueueSize: n + 1,
		Timeout:   time.Second,
	})
	old := ticket.OldService{}
	for _, req := range reqs {
		cleanHub.SubmitBlocking(req, old.Handle(req))
	}
	cleanHub.CloseAndWait()
	res.CleanHub = cleanHub.Health()
	cleanReport := cleanStore.Report(store.Query{Version: cleanVersion, Bucket: "day"})
	res.CleanDiffRequests = cleanReport.Summary.DiffRequests
	res.CleanNoiseIgnored = cleanReport.Summary.NoiseIgnored
	res.NoiseFalsePositive = res.CleanDiffRequests == 0 && cleanReport.Summary.NoiseIgnored > n

	res.Isolation = checkIsolation()
	res.Elapsed = time.Since(started)
	return res
}

func sameJSON(a, b any) bool {
	ab, err1 := json.Marshal(a)
	bb, err2 := json.Marshal(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return bytes.Equal(ab, bb)
}

func checkIsolation() Isolation {
	st := store.New()
	caller := func(ctx context.Context, req model.Request) (*model.Response, string, error) {
		// Simulate a hung New system that only unblocks when client timeout fires.
		<-ctx.Done()
		return nil, "", ctx.Err()
	}
	hub := shadow.NewHub(st, caller, shadow.Config{Workers: 2, QueueSize: 10, Timeout: 20 * time.Millisecond})
	h := shadow.OnlineHandler{Old: ticket.OldService{}, Hub: hub}

	const m = 20000
	out := Isolation{Requests: m}
	responsesOK := true
	start := time.Now()
	for i := 0; i < m; i++ {
		req := model.Request{
			ID:             fmt.Sprintf("ISO-%07d", i),
			Endpoint:       model.EndpointPriceQuote,
			At:             time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC),
			RouteID:        "R01",
			SeatClass:      "ECONOMY",
			TicketType:     "adult",
			Channel:        "app",
			PassengerCount: 1 + i%4,
			RequestedSeats: 1,
			RemainingSeats: 20,
			DepartureHour:  10,
		}
		t0 := time.Now()
		resp := h.Handle(req)
		d := time.Since(t0)
		if d > out.OnlineMax {
			out.OnlineMax = d
		}
		if resp == nil || resp.RequestID != req.ID || resp.HTTPStatus != 200 {
			responsesOK = false
		}
	}
	out.OnlineTotal = time.Since(start)
	out.ResponsesOK = responsesOK
	hub.CloseAndWait()
	health := hub.Health()
	out.QueueCapacity = health.QueueCapacity
	out.Dropped = health.Dropped
	out.Timeouts = health.Timeouts
	// Twenty thousand old-system calls should remain fast even though New is hung.
	out.UnderThreshold = out.OnlineTotal < 2*time.Second
	return out
}
