package ticket

import (
	"fmt"
	"time"

	"ferryshadow/internal/model"
)

func buildSchedule(req model.Request, side string) *model.Response {
	resp := baseResponse(req, side)
	r := routeFor(req)

	windows := map[string][]int{
		"morning":   {6, 8, 10},
		"afternoon": {12, 14, 16},
		"evening":   {17, 19, 21},
		"night":     {20, 22, 23},
	}
	hours := windows[req.TimeWindow]
	if hours == nil {
		hours = []int{8, 12, 18}
	}
	day := time.Date(req.At.Year(), req.At.Month(), req.At.Day(), 0, 0, 0, 0, time.UTC)
	items := make([]any, 0, len(hours))
	for i, hh := range hours {
		depMinute := 0
		if req.TimeWindow == "night" && i == len(hours)-1 {
			hh = 23
			depMinute = 45
		}
		dep := day.Add(time.Duration(hh)*time.Hour + time.Duration(depMinute)*time.Minute)
		dur := r.Duration
		if i == 1 {
			dur += 5
		}
		arr := dep.Add(time.Duration(dur) * time.Minute)
		offset := arr.Day() - dep.Day()
		if arr.Month() != dep.Month() || arr.Year() != dep.Year() {
			offset = int(arr.Sub(time.Date(dep.Year(), dep.Month(), dep.Day(), 0, 0, 0, 0, time.UTC)).Hours() / 24)
		}
		cross := offset > 0
		capacity := 120 + int(hash64(req.RouteID+fmt.Sprint(i))%80)
		available := capacity - 20 - int(hash64(req.ID+fmt.Sprint(i))%70)
		if available < 0 {
			available = 0
		}
		items = append(items, map[string]any{
			"trip_id":            fmt.Sprintf("%s-T%02d", req.RouteID, i+1),
			"departure_at":       dep.Format(time.RFC3339),
			"arrival_at":         arr.Format(time.RFC3339),
			"duration_minutes":   dur,
			"cross_midnight":     cross,
			"arrival_day_offset": offset,
			"capacity":           capacity,
			"available_seats":    available,
			"base_fen":           r.BaseFen,
		})
	}

	resp.Data = map[string]any{
		"route_id":      req.RouteID,
		"date":          day.Format("2006-01-02"),
		"time_window":   req.TimeWindow,
		"count":         len(items),
		"schedules":     items,
		"cache_node":    "schedule-cache-" + side, // ignored noise field
		"generated_at":  resp.ServerTime,          // ignored noise field
		"result_digest": fmt.Sprintf("digest-%016x", hash64(req.ID+"digest")),
	}
	return resp
}

func quoteAmounts(req model.Request) map[string]int {
	r := routeFor(req)
	classBP := classMultiplierBP(req.SeatClass)
	baseUnit := mulBP(r.BaseFen, classBP)
	rateBP := ticketPayRateBP(req.TicketType)
	unit := mulBP(baseUnit, rateBP)
	count := req.PassengerCount
	subtotal := unit * count
	ticketDiscount := (baseUnit - unit) * count

	crossFee := 0
	if req.CrossingMidnight {
		crossFee = 1000
	}
	weekendFee := 0
	if req.IsWeekend {
		weekendFee = mulBP(subtotal, 1500)
	}
	holidayFee := 0
	if req.IsHoliday {
		holidayFee = mulBP(subtotal, 1000)
	}
	baggageFee := req.BaggageCount * 1500
	serviceFee := 200
	switch req.Channel {
	case "app":
		serviceFee = 0
	case "kiosk":
		serviceFee = 500
	case "corporate":
		serviceFee = 0
	}
	insuranceFee := 0
	if req.Insurance {
		insuranceFee = 300 * count
	}
	priorityFee := 0
	if req.PriorityBoarding {
		priorityFee = 800 * count
	}
	infantFee := 0
	if req.TicketType == "infant" {
		infantFee = 100
	}
	promoDiscount := 0
	switch req.PromoCode {
	case "WELCOME10":
		promoDiscount = mulBP(subtotal, 1000)
	case "SAVE5":
		if subtotal >= 2000 {
			promoDiscount = 500
		}
	}
	total := subtotal + crossFee + weekendFee + holidayFee + baggageFee + serviceFee +
		insuranceFee + priorityFee + infantFee - promoDiscount
	if total < 0 {
		total = 0
	}
	return map[string]int{
		"base_unit_fen":           baseUnit,
		"pay_rate_bp":             rateBP,
		"unit_fen":                unit,
		"passenger_subtotal_fen":  subtotal,
		"ticket_discount_fen":     ticketDiscount,
		"cross_midnight_fee_fen":  crossFee,
		"weekend_surcharge_fen":   weekendFee,
		"holiday_surcharge_fen":   holidayFee,
		"baggage_fee_fen":         baggageFee,
		"service_fee_fen":         serviceFee,
		"insurance_fee_fen":       insuranceFee,
		"priority_fee_fen":        priorityFee,
		"infant_handling_fee_fen": infantFee,
		"promo_discount_fen":      promoDiscount,
		"rounding_fen":            0,
		"total_fen":               total,
	}
}

func buildQuote(req model.Request, side string) *model.Response {
	resp := baseResponse(req, side)
	a := quoteAmounts(req)

	data := map[string]any{
		"currency":                "CNY",
		"route_id":                req.RouteID,
		"seat_class":              req.SeatClass,
		"ticket_type":             req.TicketType,
		"passenger_count":         req.PassengerCount,
		"base_unit_fen":           a["base_unit_fen"],
		"unit_fen":                a["unit_fen"],
		"passenger_subtotal_fen":  a["passenger_subtotal_fen"],
		"ticket_discount_fen":     a["ticket_discount_fen"],
		"cross_midnight_fee_fen":  a["cross_midnight_fee_fen"],
		"weekend_surcharge_fen":   a["weekend_surcharge_fen"],
		"holiday_surcharge_fen":   a["holiday_surcharge_fen"],
		"baggage_fee_fen":         a["baggage_fee_fen"],
		"service_fee_fen":         a["service_fee_fen"],
		"insurance_fee_fen":       a["insurance_fee_fen"],
		"priority_fee_fen":        a["priority_fee_fen"],
		"infant_handling_fee_fen": a["infant_handling_fee_fen"],
		"promo_discount_fen":      a["promo_discount_fen"],
		"rounding_fen":            a["rounding_fen"],
		"total_fen":               a["total_fen"],
		"promo_code":              promoOrNone(req.PromoCode),
		"quote_token":             fmt.Sprintf("quote-%s-%012x", side, hash64(req.ID)), // ignored noise
		"generated_at":            resp.ServerTime,                                     // ignored noise
		"passenger_breakdown": []any{
			map[string]any{
				"ticket_type":  req.TicketType,
				"count":        req.PassengerCount,
				"unit_fen":     a["unit_fen"],
				"subtotal_fen": a["passenger_subtotal_fen"],
			},
		},
	}

	if req.TicketType == "child" || req.TicketType == "senior" || req.TicketType == "infant" {
		data["applied_concession"] = map[string]any{
			"type":          req.TicketType,
			"pay_rate_bp":   a["pay_rate_bp"],
			"list_unit_fen": a["base_unit_fen"],
			"unit_fen":      a["unit_fen"],
			"discount_fen":  a["ticket_discount_fen"],
			"rule_version":  "concession-2026-09",
		}
	}
	resp.Data = data
	return resp
}

func promoOrNone(p string) string {
	if p == "" {
		return "NONE"
	}
	return p
}

func buildAvailability(req model.Request, side string) *model.Response {
	resp := baseResponse(req, side)
	capacity := 180
	if r, ok := routes[req.RouteID]; ok {
		capacity = 80 + r.BaseFen/100
	}
	remaining := req.RemainingSeats
	if remaining > capacity {
		remaining = capacity
	}
	sold := capacity - remaining
	resp.Data = map[string]any{
		"trip_id":           req.TripID,
		"route_id":          req.RouteID,
		"seat_class":        req.SeatClass,
		"capacity":          capacity,
		"sold_seats":        sold,
		"available_seats":   remaining,
		"waitlist_count":    hash64(req.ID) % 12,
		"inventory_version": fmt.Sprintf("inv-%016x", hash64(req.TripID)),
		"cache_node":        "seat-cache-" + side, // ignored noise
		"snapshot_at":       resp.ServerTime,      // ignored noise
		"cabins": []any{
			map[string]any{
				"seat_class":      "ECONOMY",
				"capacity":        capacity * 3 / 4,
				"available_seats": remaining * 3 / 4,
			},
			map[string]any{
				"seat_class":      req.SeatClass,
				"capacity":        capacity / 4,
				"available_seats": remaining / 4,
			},
		},
	}
	return resp
}

func buildOrder(req model.Request, side string, allowOversellEdge bool) *model.Response {
	// Correct inventory rule: ask for one more than remains => sold out.
	// The planted New-system off-by-one allows exactly this edge.
	if !allowOversellEdge && req.RequestedSeats > req.RemainingSeats {
		return errorResponse(req, side, "SOLD_OUT", 409)
	}
	resp := baseResponse(req, side)
	a := quoteAmounts(req)
	seats := make([]any, 0, req.RequestedSeats)
	for i := 0; i < req.RequestedSeats; i++ {
		seats = append(seats, fmt.Sprintf("%d%c", 10+(hash64(req.ID)%20), 'A'+(i%6)))
	}
	tickets := make([]any, 0, req.RequestedSeats)
	for i := 0; i < req.RequestedSeats; i++ {
		tickets = append(tickets, map[string]any{
			"ticket_id": fmt.Sprintf("%s-TK%d", req.ID, i+1),
			"type":      req.TicketType,
			"price_fen": a["unit_fen"],
		})
	}
	resp.HTTPStatus = 201
	resp.Data = map[string]any{
		"order_id":                "ORD-" + req.ID,
		"idempotency_key":         req.ID,
		"status":                  "CONFIRMED",
		"route_id":                req.RouteID,
		"trip_id":                 req.TripID,
		"requested_seat_count":    req.RequestedSeats,
		"confirmed_seat_count":    req.RequestedSeats,
		"seat_numbers":            seats,
		"total_fen":               a["total_fen"],
		"hold_expires_in_seconds": 600,
		"created_at":              req.At.Format(time.RFC3339),
		"tickets":                 tickets,
		"confirmation_channel":    req.Channel,
	}
	return resp
}

func buildRefund(req model.Request, side string) *model.Response {
	resp := baseResponse(req, side)
	r := routeFor(req)
	paidFen := r.BaseFen * maxInt(req.PassengerCount, 1)

	hours := req.HoursUntilDeparture
	feeBP := 3000
	switch {
	case hours >= 48:
		feeBP = 500
	case hours >= 24:
		feeBP = 1000
	case hours >= 2:
		feeBP = 2000
	}
	feeFen := mulBP(paidFen, feeBP)
	goldBenefitFen := 0
	if req.LoyaltyLevel == "gold" {
		goldBenefitFen = feeFen / 2
		feeFen -= goldBenefitFen
	}
	refundFen := paidFen - feeFen
	resp.Data = map[string]any{
		"order_id":          "ORD-" + req.ID,
		"paid_fen":          paidFen,
		"refund_fee_fen":    feeFen,
		"gold_benefit_fen":  goldBenefitFen,
		"refund_fen":        refundFen,
		"estimated_arrival": "1-3 business days",
		"refund_token":      fmt.Sprintf("rf-%s-%012x", side, hash64(req.ID)), // ignored noise
		"calculated_at":     resp.ServerTime,                                  // ignored noise
		"policy_version":    "refund-2026-07",
	}
	return resp
}

func buildGate(req model.Request, side string) *model.Response {
	resp := baseResponse(req, side)
	group := "G4"
	switch {
	case req.SpecialAssistance:
		group = "G1"
	case req.PriorityBoarding || req.LoyaltyLevel == "gold":
		group = "G2"
	case req.SeatClass == "PREMIUM" || req.SeatClass == "VIP":
		group = "G3"
	}
	resp.Data = map[string]any{
		"ticket_id":       req.ID,
		"trip_id":         req.TripID,
		"gate":            fmt.Sprintf("G%d", 1+hash64(req.TripID)%8),
		"boarding_group":  group,
		"seat":            fmt.Sprintf("%d%c", 10+(hash64(req.ID)%20), 'A'+(hash64(req.ID+"seat")%6)),
		"valid":           true,
		"passenger_count": maxInt(req.PassengerCount, 1),
		"scanned_at":      resp.ServerTime,                                             // ignored noise
		"device_id":       fmt.Sprintf("gate-device-%s-%02d", side, hash64(req.ID)%20), // ignored noise
	}
	return resp
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
