package ticket

import (
	"ferryshadow/internal/model"
)

func addTotal(data map[string]any, delta int) {
	if delta == 0 {
		return
	}
	if old, ok := data["total_fen"].(int); ok {
		data["total_fen"] = old + delta
	}
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func applyBugs(resp *model.Response, req model.Request, p Profile) {
	if resp == nil || resp.Error != nil || resp.Data == nil {
		return
	}
	data := resp.Data

	switch req.Endpoint {
	case model.EndpointPriceQuote:
		applyQuoteBugs(data, req, p)
	case model.EndpointSchedule:
		applyScheduleBugs(data, req, p)
	case model.EndpointSeatAvail:
		if p.Has(BugStaleSeats) && req.HighDemand {
			if old, ok := data["available_seats"].(int); ok {
				data["available_seats"] = old + 5
			}
		}
	case model.EndpointRefundQuote:
		if p.Has(BugRefundGold) && req.LoyaltyLevel == "gold" {
			benefit, _ := data["gold_benefit_fen"].(int)
			if benefit > 0 {
				if oldFee, ok := data["refund_fee_fen"].(int); ok {
					data["refund_fee_fen"] = oldFee + benefit
				}
				if oldRefund, ok := data["refund_fen"].(int); ok {
					data["refund_fen"] = oldRefund - benefit
				}
			}
		}
	case model.EndpointGateCheck:
		if p.Has(BugBoardingGroup) && req.SpecialAssistance {
			data["boarding_group"] = "G4"
		}
	}
}

func applyQuoteBugs(data map[string]any, req model.Request, p Profile) {
	count := req.PassengerCount
	if count <= 0 {
		count = 1
	}

	if p.Has(BugChildRate) && req.TicketType == "child" {
		baseUnit, _ := data["base_unit_fen"].(int)
		oldUnit, _ := data["unit_fen"].(int)
		newUnit := mulBP(baseUnit, 6000)
		data["unit_fen"] = newUnit
		data["passenger_subtotal_fen"] = newUnit * count
		addTotal(data, (newUnit-oldUnit)*count)
		if c := asMap(data["applied_concession"]); c != nil {
			c["pay_rate_bp"] = 6000
			c["unit_fen"] = newUnit
		}
		for _, item := range asSlice(data["passenger_breakdown"]) {
			if m := asMap(item); m != nil {
				m["unit_fen"] = newUnit
				m["subtotal_fen"] = newUnit * count
			}
		}
	}

	if p.Has(BugSeniorDiscount) && req.TicketType == "senior" {
		if c := asMap(data["applied_concession"]); c != nil {
			if old, ok := c["discount_fen"].(int); ok && old >= 500 {
				c["discount_fen"] = old - 500
				data["ticket_discount_fen"] = old - 500
				addTotal(data, 500)
			}
		}
	}

	if p.Has(BugMidnightFee) && req.CrossingMidnight {
		if old, ok := data["cross_midnight_fee_fen"].(int); ok && old > 0 {
			data["cross_midnight_fee_fen"] = old * 2
			addTotal(data, old)
		}
	}

	if p.Has(BugRoundTripRound) && req.RoundTrip {
		data["rounding_fen"] = 100
		addTotal(data, 100)
	}

	if p.Has(BugWeekendSurcharge) && req.IsWeekend {
		if sub, ok := data["passenger_subtotal_fen"].(int); ok {
			old, _ := data["weekend_surcharge_fen"].(int)
			newVal := mulBP(sub, 2000)
			data["weekend_surcharge_fen"] = newVal
			addTotal(data, newVal-old)
		}
	}

	if p.Has(BugPromoWelcome) && req.PromoCode == "WELCOME10" {
		if sub, ok := data["passenger_subtotal_fen"].(int); ok {
			old, _ := data["promo_discount_fen"].(int)
			newVal := mulBP(sub, 1200)
			data["promo_discount_fen"] = newVal
			addTotal(data, old-newVal)
		}
	}

	if p.Has(BugBaggagePerPax) && req.BaggageCount > 0 {
		if old, ok := data["baggage_fee_fen"].(int); ok {
			newVal := req.BaggageCount * 1500 * count
			data["baggage_fee_fen"] = newVal
			addTotal(data, newVal-old)
		}
	}

	if p.Has(BugAppServiceFee) && req.Channel == "app" {
		if old, ok := data["service_fee_fen"].(int); ok {
			newVal := 200
			data["service_fee_fen"] = newVal
			addTotal(data, newVal-old)
		}
	}

	if p.Has(BugInfantFee) && req.TicketType == "infant" {
		if old, ok := data["infant_handling_fee_fen"].(int); ok {
			data["infant_handling_fee_fen"] = 0
			addTotal(data, -old)
		}
	}
}

func applyScheduleBugs(data map[string]any, req model.Request, p Profile) {
	schedules := asSlice(data["schedules"])
	if p.Has(BugArrivalOffset) && req.TimeWindow == "night" {
		for _, item := range schedules {
			m := asMap(item)
			if m == nil {
				continue
			}
			if cross, _ := m["cross_midnight"].(bool); cross {
				m["arrival_day_offset"] = 0
			}
		}
	}
	if p.Has(BugDuration) && req.VesselType == "high_speed" {
		for _, item := range schedules {
			m := asMap(item)
			if m == nil {
				continue
			}
			if d, ok := m["duration_minutes"].(int); ok {
				m["duration_minutes"] = d + 15
			}
		}
	}
}
