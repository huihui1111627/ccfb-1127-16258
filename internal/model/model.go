package model

import "time"

// Endpoint is one ticketing / scheduling API covered by shadow comparison.
type Endpoint string

const (
	EndpointSchedule    Endpoint = "schedule_search"
	EndpointPriceQuote  Endpoint = "price_quote"
	EndpointSeatAvail   Endpoint = "seat_availability"
	EndpointCreateOrder Endpoint = "create_order"
	EndpointRefundQuote Endpoint = "refund_quote"
	EndpointGateCheck   Endpoint = "gate_check"
)

func AllEndpoints() []Endpoint {
	return []Endpoint{
		EndpointSchedule,
		EndpointPriceQuote,
		EndpointSeatAvail,
		EndpointCreateOrder,
		EndpointRefundQuote,
		EndpointGateCheck,
	}
}

// Request is the normalized request copied to both systems.
//
// It is intentionally a value type. Shadow workers must only read it.
type Request struct {
	ID string `json:"request_id"`

	Endpoint Endpoint  `json:"endpoint"`
	At       time.Time `json:"at"`

	RouteID      string `json:"route_id"`
	TripID       string `json:"trip_id"`
	TimeWindow   string `json:"time_window"`
	VesselType   string `json:"vessel_type"`
	SeatClass    string `json:"seat_class"`
	TicketType   string `json:"ticket_type"`
	Channel      string `json:"channel"`
	LoyaltyLevel string `json:"loyalty_level"`
	PromoCode    string `json:"promo_code"`

	PassengerCount int `json:"passenger_count"`
	BaggageCount   int `json:"baggage_count"`

	RoundTrip         bool `json:"round_trip"`
	CrossingMidnight  bool `json:"crossing_midnight"`
	IsWeekend         bool `json:"is_weekend"`
	IsHoliday         bool `json:"is_holiday"`
	HighDemand        bool `json:"high_demand"`
	SpecialAssistance bool `json:"special_assistance"`
	Insurance         bool `json:"insurance"`
	PriorityBoarding  bool `json:"priority_boarding"`

	RemainingSeats      int `json:"remaining_seats"`
	RequestedSeats      int `json:"requested_seats"`
	DepartureHour       int `json:"departure_hour"`
	HoursUntilDeparture int `json:"hours_until_departure"`
}

func (r Request) HasBaggage() bool { return r.BaggageCount > 0 }

func (r Request) OversellEdge() bool {
	// A one-seat gap: the caller asks for exactly one more seat than remains.
	return r.RemainingSeats >= 0 && r.RequestedSeats == r.RemainingSeats+1
}

// Features extracts request-parameter clues used by cohort mining.
func (r Request) Features() map[string]string {
	baggageBand := "0"
	switch {
	case r.BaggageCount == 1:
		baggageBand = "1"
	case r.BaggageCount >= 2:
		baggageBand = "2+"
	}
	paxBand := "1"
	switch {
	case r.PassengerCount == 2:
		paxBand = "2"
	case r.PassengerCount == 3:
		paxBand = "3"
	case r.PassengerCount >= 4:
		paxBand = "4+"
	}
	hourBand := "night"
	switch {
	case r.DepartureHour >= 6 && r.DepartureHour < 11:
		hourBand = "morning"
	case r.DepartureHour >= 11 && r.DepartureHour < 17:
		hourBand = "afternoon"
	case r.DepartureHour >= 17 && r.DepartureHour < 22:
		hourBand = "evening"
	}
	remainingBand := "unknown"
	switch {
	case r.RemainingSeats == 0:
		remainingBand = "0"
	case r.RemainingSeats == 1:
		remainingBand = "1"
	case r.RemainingSeats >= 2 && r.RemainingSeats <= 5:
		remainingBand = "2-5"
	case r.RemainingSeats > 5:
		remainingBand = "6+"
	}
	promo := r.PromoCode
	if promo == "" {
		promo = "NONE"
	}
	return map[string]string{
		"endpoint":             string(r.Endpoint),
		"route_id":             r.RouteID,
		"time_window":          r.TimeWindow,
		"vessel_type":          r.VesselType,
		"seat_class":           r.SeatClass,
		"ticket_type":          r.TicketType,
		"channel":              r.Channel,
		"loyalty_level":        r.LoyaltyLevel,
		"promo_code":           promo,
		"passenger_count_band": paxBand,
		"baggage_count_band":   baggageBand,
		"departure_hour_band":  hourBand,
		"remaining_seats_band": remainingBand,

		"round_trip":         boolStr(r.RoundTrip),
		"crossing_midnight":  boolStr(r.CrossingMidnight),
		"is_weekend":         boolStr(r.IsWeekend),
		"is_holiday":         boolStr(r.IsHoliday),
		"high_demand":        boolStr(r.HighDemand),
		"special_assistance": boolStr(r.SpecialAssistance),
		"has_baggage":        boolStr(r.HasBaggage()),
		"multi_passenger":    boolStr(r.PassengerCount >= 2),
		"insurance":          boolStr(r.Insurance),
		"priority_boarding":  boolStr(r.PriorityBoarding),
		"oversell_edge":      boolStr(r.OversellEdge()),
	}
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// ErrorBody uses a stable category. Message text is deliberately unstable.
type ErrorBody struct {
	Category  string `json:"category"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

// Noise contains fields that are expected to differ and must be ignored.
type Noise struct {
	SpanID        string `json:"span_id"`
	CacheNode     string `json:"cache_node"`
	ConfigVersion string `json:"config_version"`
}

// Response is the simulated ticket-service response.
type Response struct {
	Schema       string         `json:"schema"`
	RequestID    string         `json:"request_id"`
	TraceID      string         `json:"trace_id"`
	ServerTime   time.Time      `json:"server_time"`
	ProcessingMS int            `json:"processing_ms"`
	Node         string         `json:"node"`
	Endpoint     Endpoint       `json:"endpoint"`
	HTTPStatus   int            `json:"http_status"`
	Error        *ErrorBody     `json:"error,omitempty"`
	Data         map[string]any `json:"data,omitempty"`
	Noise        Noise          `json:"noise"`
}

func (r *Response) IsError() bool {
	return r != nil && r.Error != nil
}
