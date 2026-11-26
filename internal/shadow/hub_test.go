package shadow_test

import (
	"context"
	"testing"
	"time"

	"ferryshadow/internal/model"
	"ferryshadow/internal/shadow"
	"ferryshadow/internal/store"
	"ferryshadow/internal/ticket"
)

func TestHungNewSystemDoesNotBlockOnlineResponse(t *testing.T) {
	hub := shadow.NewHub(store.New(), func(ctx context.Context, _ model.Request) (*model.Response, string, error) {
		<-ctx.Done()
		return nil, "", ctx.Err()
	}, shadow.Config{Workers: 1, QueueSize: 1, Timeout: 20 * time.Millisecond})

	h := shadow.OnlineHandler{Old: ticket.OldService{}, Hub: hub}
	req := model.Request{
		ID: "ISO-TEST", Endpoint: model.EndpointPriceQuote,
		At: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC), RouteID: "R01",
		TicketType: "adult", PassengerCount: 1, RequestedSeats: 1, RemainingSeats: 9,
	}

	start := time.Now()
	for i := 0; i < 1000; i++ {
		req.ID = "ISO-TEST-" + string(rune('A'+i%26)) + "-" + time.Duration(i).String()
		resp := h.Handle(req)
		if resp == nil || resp.RequestID != req.ID {
			t.Fatalf("online response altered while shadow new system is hung")
		}
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("online path too slow: %s", elapsed)
	}
	hub.CloseAndWait()
	health := hub.Health()
	if health.Dropped == 0 {
		t.Fatal("expected saturated shadow queue to shed work")
	}
	if health.Timeouts == 0 {
		t.Fatal("expected hung caller to time out")
	}
}
