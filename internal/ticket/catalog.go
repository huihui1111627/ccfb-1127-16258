package ticket

import "math"

type route struct {
	ID       string
	BaseFen  int
	Duration int
	Vessel   string
}

var routes = map[string]route{
	"R01": {ID: "R01", BaseFen: 5000, Duration: 25, Vessel: "ferry"},
	"R02": {ID: "R02", BaseFen: 2000, Duration: 15, Vessel: "ferry"},
	"R03": {ID: "R03", BaseFen: 18000, Duration: 60, Vessel: "high_speed"},
	"R04": {ID: "R04", BaseFen: 8000, Duration: 30, Vessel: "high_speed"},
	"R05": {ID: "R05", BaseFen: 3500, Duration: 20, Vessel: "electric"},
}

var routeOrder = []string{"R01", "R02", "R03", "R04", "R05"}

func classMultiplierBP(class string) int {
	switch class {
	case "PREMIUM":
		return 14000 // 1.40
	case "VIP":
		return 22000 // 2.20
	default:
		return 10000
	}
}

func ticketPayRateBP(ticketType string) int {
	switch ticketType {
	case "child":
		return 5000
	case "senior":
		return 7000
	case "infant":
		return 1000
	default:
		return 10000
	}
}

func roundFen(n float64) int {
	return int(math.Round(n))
}

func mulBP(fen int, bp int) int {
	return roundFen(float64(fen) * float64(bp) / 10000)
}

func anyRouteID(i int) string {
	return routeOrder[i%len(routeOrder)]
}
