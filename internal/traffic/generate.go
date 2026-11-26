package traffic

import (
	"math/rand"
	"time"

	"ferryshadow/internal/model"
)

type Config struct {
	N     int
	Seed  int64
	Start time.Time
	End   time.Time
}

func Generate(cfg Config) []model.Request {
	rng := rand.New(rand.NewSource(cfg.Seed))
	out := make([]model.Request, cfg.N)
	span := cfg.End.Sub(cfg.Start)

	for i := 0; i < cfg.N; i++ {
		// Stratified wall time keeps every release bucket populated while the
		// RNG still controls all request parameters.
		frac := (float64(i) + rng.Float64()) / float64(cfg.N)
		at := cfg.Start.Add(time.Duration(frac * float64(span)))

		endpoint := weightedEndpoint(rng)
		routeID := weightedRoute(rng)
		ticketType := choice(rng, []string{"adult", "adult", "adult", "adult", "child", "child", "senior", "infant"})
		channel := choice(rng, []string{"app", "app", "web", "web", "web", "kiosk", "corporate"})
		loyalty := choice(rng, []string{"none", "none", "silver", "silver", "gold", "platinum"})
		class := choice(rng, []string{"ECONOMY", "ECONOMY", "ECONOMY", "PREMIUM", "VIP"})
		timeWindow := choice(rng, []string{"morning", "morning", "afternoon", "afternoon", "evening", "night", "night"})
		promo := choice(rng, []string{"", "", "", "", "WELCOME10", "SAVE5", "EXPIRED"})

		pax := 1
		switch rng.Intn(100) {
		case 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19,
			20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37,
			38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 48, 49, 50, 51, 52, 53, 54:
			pax = 1
		case 55, 56, 57, 58, 59, 60, 61, 62, 63, 64, 65, 66, 67, 68, 69, 70, 71, 72, 73, 74:
			pax = 2
		case 75, 76, 77, 78, 79, 80, 81, 82, 83:
			pax = 3
		default:
			pax = 4 + rng.Intn(3)
		}

		baggage := 0
		switch rng.Intn(100) {
		case 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19,
			20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37,
			38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 48, 49, 50, 51, 52, 53, 54, 55,
			56, 57, 58, 59:
			baggage = 0
		case 60, 61, 62, 63, 64, 65, 66, 67, 68, 69, 70, 71, 72, 73, 74, 75, 76, 77, 78, 79, 80, 81, 82, 83, 84:
			baggage = 1
		case 85, 86, 87, 88, 89, 90, 91, 92, 93:
			baggage = 2
		default:
			baggage = 3 + rng.Intn(2)
		}

		departureHour := map[string]int{
			"morning":   6 + rng.Intn(5),
			"afternoon": 11 + rng.Intn(6),
			"evening":   17 + rng.Intn(5),
			"night":     20 + rng.Intn(4),
		}[timeWindow]

		vessel := "ferry"
		switch routeID {
		case "R03", "R04":
			vessel = "high_speed"
		case "R05":
			vessel = "electric"
		}

		remaining := rng.Intn(61)
		requested := pax
		if endpoint == model.EndpointCreateOrder {
			requested = pax
			switch {
			case rng.Intn(100) < 22:
				remaining = requested + rng.Intn(35)
			case rng.Intn(100) < 18:
				// General sold-out case, often gap > 1; both systems reject.
				remaining = maxInt(0, requested-(2+rng.Intn(4)))
			default:
				remaining = requested + rng.Intn(20)
			}
			if rng.Intn(1000) < 14 {
				// Rare exact one-seat edge used by the oversell fault.
				requested = 2 + rng.Intn(4)
				remaining = requested - 1
				pax = requested
			}
		} else if endpoint == model.EndpointSeatAvail {
			remaining = rng.Intn(55)
		}

		req := model.Request{
			ID:                  id(i),
			Endpoint:            endpoint,
			At:                  at,
			RouteID:             routeID,
			TripID:              routeID + "-T" + itoa(1+rng.Intn(36)),
			TimeWindow:          timeWindow,
			VesselType:          vessel,
			SeatClass:           class,
			TicketType:          ticketType,
			Channel:             channel,
			LoyaltyLevel:        loyalty,
			PromoCode:           promo,
			PassengerCount:      pax,
			BaggageCount:        baggage,
			RoundTrip:           rng.Intn(100) < 18,
			CrossingMidnight:    rng.Intn(100) < 11 || (timeWindow == "night" && rng.Intn(100) < 35),
			IsWeekend:           isWeekend(at),
			IsHoliday:           rng.Intn(100) < 4,
			HighDemand:          rng.Intn(100) < 9,
			SpecialAssistance:   rng.Intn(100) < 6,
			Insurance:           rng.Intn(100) < 35,
			PriorityBoarding:    rng.Intn(100) < 22,
			RemainingSeats:      remaining,
			RequestedSeats:      requested,
			DepartureHour:       departureHour,
			HoursUntilDeparture: rng.Intn(100),
		}
		if req.HighDemand && endpoint == model.EndpointSeatAvail {
			req.RemainingSeats = rng.Intn(9)
		}

		// A small invalid-request stream exercises same-category error comparison.
		if rng.Intn(1000) < 28 {
			switch rng.Intn(3) {
			case 0:
				req.PassengerCount = 0
			case 1:
				req.PassengerCount = 12 + rng.Intn(4)
			default:
				req.RouteID = "R404"
			}
		}

		out[i] = req
	}
	return out
}

func id(i int) string {
	return "REQ-" + pad(i)
}

func pad(i int) string {
	s := itoa(i + 1)
	for len(s) < 7 {
		s = "0" + s
	}
	return s
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var b [20]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		b[pos] = '-'
	}
	return string(b[pos:])
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func choice(rng *rand.Rand, values []string) string {
	return values[rng.Intn(len(values))]
}

func weightedRoute(rng *rand.Rand) string {
	switch rng.Intn(100) {
	case 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27:
		return "R01"
	case 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43:
		return "R02"
	case 44, 45, 46, 47, 48, 49, 50, 51, 52, 53:
		return "R03"
	case 54, 55, 56, 57, 58, 59, 60, 61, 62, 63, 64, 65, 66, 67, 68:
		return "R04"
	default:
		return "R05"
	}
}

func weightedEndpoint(rng *rand.Rand) model.Endpoint {
	switch rng.Intn(100) {
	case 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29:
		return model.EndpointPriceQuote
	case 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 48, 49:
		return model.EndpointSchedule
	case 50, 51, 52, 53, 54, 55, 56, 57, 58, 59, 60, 61, 62, 63, 64:
		return model.EndpointSeatAvail
	case 65, 66, 67, 68, 69, 70, 71, 72, 73, 74, 75, 76, 77, 78, 79:
		return model.EndpointCreateOrder
	case 80, 81, 82, 83, 84, 85, 86, 87, 88, 89:
		return model.EndpointRefundQuote
	default:
		return model.EndpointGateCheck
	}
}

func isWeekend(t time.Time) bool {
	d := t.Weekday()
	return d == time.Saturday || d == time.Sunday
}
