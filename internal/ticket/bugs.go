package ticket

// Bug describes one deliberately planted New-system logic difference.
// DetectionHint is used by the acceptance harness, not by the generic comparator.
type Bug struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Endpoint        string `json:"endpoint"`
	ExpectedField   string `json:"expected_field"`
	ExpectedFeature string `json:"expected_feature"`
	Severity        string `json:"severity"`
}

const (
	BugChildRate        = "BUG-01-child-rate"
	BugSeniorDiscount   = "BUG-02-senior-discount"
	BugMidnightFee      = "BUG-03-midnight-fee"
	BugRoundTripRound   = "BUG-04-roundtrip-yuan"
	BugWeekendSurcharge = "BUG-05-weekend-surcharge"
	BugPromoWelcome     = "BUG-06-promo-welcome"
	BugBaggagePerPax    = "BUG-07-baggage-per-pax"
	BugAppServiceFee    = "BUG-08-app-service-fee"
	BugInfantFee        = "BUG-09-infant-fee"
	BugArrivalOffset    = "BUG-10-arrival-offset"
	BugDuration         = "BUG-11-duration"
	BugStaleSeats       = "BUG-12-stale-seats"
	BugOversellEdge     = "BUG-13-oversell-edge"
	BugRefundGold       = "BUG-14-refund-gold"
	BugBoardingGroup    = "BUG-15-boarding-group"
)

// PlantedBugs is the acceptance inventory: more than a dozen independent faults.
var PlantedBugs = []Bug{
	{BugChildRate, "儿童票支付比例错误(60% 而非 50%)", "price_quote", "data.applied_concession.pay_rate_bp", "ticket_type=child", "critical"},
	{BugSeniorDiscount, "老年票优惠金额少算", "price_quote", "data.applied_concession.discount_fen", "ticket_type=senior", "major"},
	{BugMidnightFee, "跨午夜附加费被翻倍", "price_quote", "data.cross_midnight_fee_fen", "crossing_midnight=true", "major"},
	{BugRoundTripRound, "往返票舍入每次多收 1 元", "price_quote", "data.rounding_fen", "round_trip=true", "critical"},
	{BugWeekendSurcharge, "周末附加费比例从 15% 错成 20%", "price_quote", "data.weekend_surcharge_fen", "is_weekend=true", "major"},
	{BugPromoWelcome, "WELCOME10 优惠比例错误", "price_quote", "data.promo_discount_fen", "promo_code=WELCOME10", "critical"},
	{BugBaggagePerPax, "行李费错误地按乘客数重复计收", "price_quote", "data.baggage_fee_fen", "has_baggage=true", "major"},
	{BugAppServiceFee, "App 渠道错误收取服务费", "price_quote", "data.service_fee_fen", "channel=app", "major"},
	{BugInfantFee, "婴儿固定手续费被漏收", "price_quote", "data.infant_handling_fee_fen", "ticket_type=infant", "minor"},
	{BugArrivalOffset, "跨午夜班次到达日偏移错误", "schedule_search", "data.schedules[].arrival_day_offset", "time_window=night", "major"},
	{BugDuration, "高速航线时长多算 15 分钟", "schedule_search", "data.schedules[].duration_minutes", "vessel_type=high_speed", "minor"},
	{BugStaleSeats, "热门班次余座缓存多 5 个", "seat_availability", "data.available_seats", "high_demand=true", "critical"},
	{BugOversellEdge, "差一座位边界上错误接受超卖订单", "create_order", "$outcome", "oversell_edge=true", "blocker"},
	{BugRefundGold, "金卡会员退款金额计算错误", "refund_quote", "data.refund_fen", "loyalty_level=gold", "major"},
	{BugBoardingGroup, "特殊协助旅客登船组错误", "gate_check", "data.boarding_group", "special_assistance=true", "major"},
}

func AllBugIDs() []string {
	out := make([]string, 0, len(PlantedBugs))
	for _, b := range PlantedBugs {
		out = append(out, b.ID)
	}
	return out
}

// Profile is the set of faults active in a deployed New-system version.
type Profile struct {
	Version string
	Active  map[string]bool
}

func (p Profile) Has(id string) bool {
	return p.Active != nil && p.Active[id]
}

func AcceptanceProfile() Profile {
	return Profile{Version: "v9.9.0-acceptance", Active: boolSet(AllBugIDs()...)}
}

func ProfileForVersion(version string) Profile {
	fixed := map[string]bool{}
	addFixed := func(ids ...string) {
		for _, id := range ids {
			fixed[id] = true
		}
	}
	switch version {
	case "v1.1.0":
		addFixed(BugChildRate, BugMidnightFee, BugRoundTripRound, BugInfantFee, BugOversellEdge)
	case "v1.2.0":
		addFixed(BugChildRate, BugMidnightFee, BugRoundTripRound, BugInfantFee, BugOversellEdge,
			BugSeniorDiscount, BugWeekendSurcharge, BugPromoWelcome, BugBaggagePerPax, BugAppServiceFee)
	case "v1.3.0":
		addFixed(BugChildRate, BugMidnightFee, BugRoundTripRound, BugInfantFee, BugOversellEdge,
			BugSeniorDiscount, BugWeekendSurcharge, BugPromoWelcome, BugBaggagePerPax, BugAppServiceFee,
			BugArrivalOffset, BugDuration, BugStaleSeats, BugRefundGold)
	case "v1.4.0":
		addFixed(AllBugIDs()...)
	}
	active := map[string]bool{}
	for _, id := range AllBugIDs() {
		active[id] = !fixed[id]
	}
	return Profile{Version: version, Active: active}
}

func boolSet(ids ...string) map[string]bool {
	m := make(map[string]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}

// ReleaseSchedule maps chronological simulation day offsets to versions.
var ReleaseSchedule = []struct {
	DayOffset int
	Version   string
}{
	{0, "v1.0.0"},
	{6, "v1.1.0"},
	{11, "v1.2.0"},
	{16, "v1.3.0"},
	{19, "v1.4.0"},
}

func VersionForDayOffset(day int) string {
	v := ReleaseSchedule[0].Version
	for _, rel := range ReleaseSchedule {
		if day >= rel.DayOffset {
			v = rel.Version
		}
	}
	return v
}
