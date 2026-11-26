package ticket

import (
	"fmt"
	"hash/fnv"
	"time"

	"ferryshadow/internal/model"
)

func hash64(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return h.Sum64()
}

func baseResponse(req model.Request, side string) *model.Response {
	h := hash64(side + "|" + req.ID)
	return &model.Response{
		Schema:       "ferry.ticket/v1",
		RequestID:    req.ID,
		TraceID:      fmt.Sprintf("%s-%016x", side, h),
		ServerTime:   req.At.Add(time.Duration(h%900+1) * time.Millisecond),
		ProcessingMS: int(8 + h%45),
		Node:         fmt.Sprintf("%s-node-%c", side, 'a'+(h%3)),
		Endpoint:     req.Endpoint,
		HTTPStatus:   200,
		Noise: model.Noise{
			SpanID:        fmt.Sprintf("span-%012x", h>>8),
			CacheNode:     fmt.Sprintf("cache-%02d", h%8),
			ConfigVersion: fmt.Sprintf("cfg-%d", 10+(h%4)),
		},
	}
}

func errorResponse(req model.Request, side, category string, httpStatus int) *model.Response {
	resp := baseResponse(req, side)
	resp.HTTPStatus = httpStatus
	messages := map[string][2]string{
		"VALIDATION":      {"请求参数未通过校验", "request validation failed"},
		"ROUTE_NOT_FOUND": {"未找到指定航线", "route does not exist"},
		"PROMO_EXPIRED":   {"优惠码已过期或不可用", "promotion is expired"},
		"SOLD_OUT":        {"该班次剩余座位不足", "not enough remaining seats"},
		"TRIP_NOT_FOUND":  {"未找到指定班次", "trip was not found"},
	}
	msg := messages[category]
	text := msg[0]
	code := "LEGACY_" + category
	if side == "new" {
		text = msg[1] + " (rewritten error envelope)"
		code = "NEW_" + category
	}
	resp.Error = &model.ErrorBody{
		Category:  category,
		Code:      code,
		Message:   fmt.Sprintf("%s: %s [trace %08x]", text, req.ID, hash64(req.ID+category)&0xffffffff),
		Retryable: category == "SOLD_OUT",
	}
	resp.Data = nil
	return resp
}

func validationError(req model.Request, side string) *model.Response {
	switch {
	case req.RouteID != "" && req.RouteID != "R404" && routes[req.RouteID].ID == "" && req.RouteID != "R000":
		return errorResponse(req, side, "ROUTE_NOT_FOUND", 404)
	case req.RouteID == "R404":
		return errorResponse(req, side, "ROUTE_NOT_FOUND", 404)
	case req.PassengerCount <= 0:
		return errorResponse(req, side, "VALIDATION", 400)
	case req.PassengerCount > 9:
		return errorResponse(req, side, "VALIDATION", 400)
	case req.PromoCode == "EXPIRED":
		return errorResponse(req, side, "PROMO_EXPIRED", 422)
	case req.RemainingSeats < 0:
		return errorResponse(req, side, "VALIDATION", 400)
	case req.Endpoint == model.EndpointCreateOrder && req.RequestedSeats <= 0:
		return errorResponse(req, side, "VALIDATION", 400)
	default:
		return nil
	}
}

// OldService is the stable reference system.
type OldService struct{}

func (OldService) Handle(req model.Request) *model.Response {
	return buildCorrect(req, "old")
}

// NewService is the rewrite under test. Its active Profile controls planted faults.
type NewService struct {
	Profile Profile
}

func (s NewService) Handle(req model.Request) *model.Response {
	// The oversell fault changes the success/error decision, so it must be
	// consulted while constructing the response rather than as a field patch.
	allowOversellEdge := s.Profile.Has(BugOversellEdge) && req.OversellEdge()
	resp := buildCorrectWithOversell(req, "new", allowOversellEdge)
	applyBugs(resp, req, s.Profile)
	return resp
}

func buildCorrect(req model.Request, side string) *model.Response {
	return buildCorrectWithOversell(req, side, false)
}

func buildCorrectWithOversell(req model.Request, side string, allowOversellEdge bool) *model.Response {
	if verr := validationError(req, side); verr != nil {
		return verr
	}
	switch req.Endpoint {
	case model.EndpointSchedule:
		return buildSchedule(req, side)
	case model.EndpointPriceQuote:
		return buildQuote(req, side)
	case model.EndpointSeatAvail:
		return buildAvailability(req, side)
	case model.EndpointCreateOrder:
		return buildOrder(req, side, allowOversellEdge)
	case model.EndpointRefundQuote:
		return buildRefund(req, side)
	case model.EndpointGateCheck:
		return buildGate(req, side)
	default:
		return errorResponse(req, side, "VALIDATION", 400)
	}
}

func routeFor(req model.Request) route {
	if r, ok := routes[req.RouteID]; ok {
		return r
	}
	return routes["R01"]
}
