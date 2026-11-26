package store

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"ferryshadow/internal/model"
)

type Query struct {
	From     time.Time
	To       time.Time
	Endpoint string
	Version  string
	Bucket   string
}

type Summary struct {
	Total            int     `json:"total"`
	DiffRequests     int     `json:"diff_requests"`
	DiffRate         float64 `json:"diff_rate"`
	ClassCount       int     `json:"class_count"`
	NoiseIgnored     int     `json:"noise_ignored"`
	ErrorTextIgnored int     `json:"error_text_ignored"`
}

type EndpointRow struct {
	Endpoint     string  `json:"endpoint"`
	Total        int     `json:"total"`
	DiffRequests int     `json:"diff_requests"`
	DiffRate     float64 `json:"diff_rate"`
	ClassCount   int     `json:"class_count"`
	NoiseIgnored int     `json:"noise_ignored"`
}

type VersionRow struct {
	Version      string  `json:"version"`
	Total        int     `json:"total"`
	DiffRequests int     `json:"diff_requests"`
	DiffRate     float64 `json:"diff_rate"`
	NoiseIgnored int     `json:"noise_ignored"`
}

type FeatureStat struct {
	Feature       string  `json:"feature"`
	Value         string  `json:"value"`
	Affected      int     `json:"affected"`
	AffectedRate  float64 `json:"affected_rate"`
	BaselineCount int     `json:"baseline_count"`
	BaselineRate  float64 `json:"baseline_rate"`
	Lift          float64 `json:"lift"`
}

type DeltaCount struct {
	Delta string  `json:"delta"`
	Value float64 `json:"value"`
	Count int     `json:"count"`
}

type ClassRow struct {
	ID                   string        `json:"id"`
	Endpoint             string        `json:"endpoint"`
	Field                string        `json:"field"`
	Kind                 string        `json:"kind"`
	RepresentativePath   string        `json:"representative_path"`
	Count                int           `json:"count"`
	EndpointTotal        int           `json:"endpoint_total"`
	Rate                 float64       `json:"rate"`
	Delta_dist           []DeltaCount  `json:"delta_distribution,omitempty"`
	ConstantDelta        *float64      `json:"constant_delta,omitempty"`
	ConstantDeltaDisplay string        `json:"constant_delta_display,omitempty"`
	Features             []FeatureStat `json:"features"`
	Samples              []Sample      `json:"samples"`
}

type BucketRow struct {
	Start                time.Time      `json:"start"`
	Label                string         `json:"label"`
	Total                int            `json:"total"`
	DiffRequests         int            `json:"diff_requests"`
	DiffRate             float64        `json:"diff_rate"`
	EndpointTotals       map[string]int `json:"endpoint_totals"`
	EndpointDiffRequests map[string]int `json:"endpoint_diff_requests"`
	ClassCounts          map[string]int `json:"class_counts"`
}

type CutoverRow struct {
	Endpoint        string   `json:"endpoint"`
	TargetVersion   string   `json:"target_version"`
	Total           int      `json:"total"`
	DiffRequests    int      `json:"diff_requests"`
	DiffRate        float64  `json:"diff_rate"`
	BlockingClasses int      `json:"blocking_classes"`
	Decision        string   `json:"decision"`
	Reasons         []string `json:"reasons"`
}

type Report struct {
	GeneratedAt time.Time     `json:"generated_at"`
	Range       TimeRange     `json:"range"`
	Filters     Query         `json:"filters"`
	Summary     Summary       `json:"summary"`
	Versions    []VersionRow  `json:"versions"`
	Endpoints   []EndpointRow `json:"endpoints"`
	Classes     []ClassRow    `json:"classes"`
	Buckets     []BucketRow   `json:"buckets"`
	Cutover     []CutoverRow  `json:"cutover"`
}

type TimeRange struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type endpointAgg struct {
	total, diff, noise, errText int
	features                    map[string]int
	classIDs                    map[string]bool
}

type classAcc struct {
	meta     ClassMeta
	path     string
	count    int
	deltas   map[string]int
	features map[string]int
}

type bucketAcc struct {
	start                        time.Time
	total, diff                  int
	endpointTotals, endpointDiff map[string]int
	classCounts                  map[string]int
}

type evAcc struct {
	total, diff, noise int
	classes            map[string]bool
}

func (s *Store) Report(q Query) *Report {
	s.mu.RLock()
	defer s.mu.RUnlock()

	from, to := s.normalizeRangeLocked(q)
	report := &Report{
		GeneratedAt: time.Now().UTC(),
		Range:       TimeRange{From: from, To: to},
		Filters:     q,
	}

	fromHour := from.Truncate(time.Hour).Unix()
	toHour := to.Truncate(time.Hour).Unix()
	bucketDur := 24 * time.Hour
	if q.Bucket == "hour" {
		bucketDur = time.Hour
	}

	endpointAggs := map[string]*endpointAgg{}
	versionAggs := map[string]*VersionRow{}
	buckets := map[time.Time]*bucketAcc{}
	ev := map[string]*evAcc{}
	evClasses := map[string]map[string]bool{}

	getEP := func(e string) *endpointAgg {
		a := endpointAggs[e]
		if a == nil {
			a = &endpointAgg{features: map[string]int{}, classIDs: map[string]bool{}}
			endpointAggs[e] = a
		}
		return a
	}
	getBucket := func(hour int64) *bucketAcc {
		t := time.Unix(hour, 0).UTC()
		start := t.Truncate(bucketDur)
		b := buckets[start]
		if b == nil {
			b = &bucketAcc{
				start:          start,
				endpointTotals: map[string]int{},
				endpointDiff:   map[string]int{},
				classCounts:    map[string]int{},
			}
			buckets[start] = b
		}
		return b
	}
	getEV := func(e, v string) *evAcc {
		k := e + "|" + v
		a := ev[k]
		if a == nil {
			a = &evAcc{classes: map[string]bool{}}
			ev[k] = a
		}
		if evClasses[k] == nil {
			evClasses[k] = map[string]bool{}
		}
		return a
	}

	for k, b := range s.base {
		if k.Hour < fromHour || k.Hour > toHour {
			continue
		}
		if q.Endpoint != "" && k.Endpoint != q.Endpoint {
			continue
		}
		if q.Version != "" && k.Version != q.Version {
			continue
		}
		ep := getEP(k.Endpoint)
		ep.total += b.Total
		ep.diff += b.DiffRequests
		ep.noise += b.NoiseIgnored
		ep.errText += b.ErrorTextIgnored
		for f, n := range b.Features {
			ep.features[f] += n
		}

		v := versionAggs[k.Version]
		if v == nil {
			v = &VersionRow{Version: k.Version}
			versionAggs[k.Version] = v
		}
		v.Total += b.Total
		v.DiffRequests += b.DiffRequests
		v.NoiseIgnored += b.NoiseIgnored

		bk := getBucket(k.Hour)
		bk.total += b.Total
		bk.diff += b.DiffRequests
		bk.endpointTotals[k.Endpoint] += b.Total
		bk.endpointDiff[k.Endpoint] += b.DiffRequests

		eva := getEV(k.Endpoint, k.Version)
		eva.total += b.Total
		eva.diff += b.DiffRequests
		eva.noise += b.NoiseIgnored
	}

	classAccs := map[string]*classAcc{}
	for k, a := range s.classes {
		if k.Hour < fromHour || k.Hour > toHour {
			continue
		}
		if q.Endpoint != "" && k.Endpoint != q.Endpoint {
			continue
		}
		if q.Version != "" && k.Version != q.Version {
			continue
		}
		meta := s.meta[k.ClassID]
		ca := classAccs[k.ClassID]
		if ca == nil {
			ca = &classAcc{
				meta:     meta,
				path:     a.Path,
				deltas:   map[string]int{},
				features: map[string]int{},
			}
			classAccs[k.ClassID] = ca
		}
		ca.count += a.Count
		for d, n := range a.Deltas {
			ca.deltas[d] += n
		}
		for f, n := range a.Features {
			ca.features[f] += n
		}
		if ep := endpointAggs[k.Endpoint]; ep != nil {
			ep.classIDs[k.ClassID] = true
		}
		bk := getBucket(k.Hour)
		bk.classCounts[k.ClassID] += a.Count

		evKey := k.Endpoint + "|" + k.Version
		if set := evClasses[evKey]; set != nil {
			set[k.ClassID] = true
		} else {
			evClasses[evKey] = map[string]bool{k.ClassID: true}
		}
		if e := ev[evKey]; e != nil {
			e.classes[k.ClassID] = true
		}
	}

	report.Versions = make([]VersionRow, 0, len(versionAggs))
	for _, v := range versionAggs {
		if v.Total > 0 {
			v.DiffRate = rate(v.DiffRequests, v.Total)
		}
		report.Versions = append(report.Versions, *v)
	}
	sort.Slice(report.Versions, func(i, j int) bool {
		return compareVersion(report.Versions[i].Version, report.Versions[j].Version) > 0
	})

	for _, e := range model.AllEndpoints() {
		name := string(e)
		a := endpointAggs[name]
		if a == nil {
			report.Endpoints = append(report.Endpoints, EndpointRow{Endpoint: name})
			continue
		}
		report.Endpoints = append(report.Endpoints, EndpointRow{
			Endpoint:     name,
			Total:        a.total,
			DiffRequests: a.diff,
			DiffRate:     rate(a.diff, a.total),
			ClassCount:   len(a.classIDs),
			NoiseIgnored: a.noise,
		})
		report.Summary.Total += a.total
		report.Summary.DiffRequests += a.diff
		report.Summary.NoiseIgnored += a.noise
		report.Summary.ErrorTextIgnored += a.errText
	}
	report.Summary.DiffRate = rate(report.Summary.DiffRequests, report.Summary.Total)
	report.Summary.ClassCount = len(classAccs)

	// Class rows sorted by affected request count descending.
	ids := make([]string, 0, len(classAccs))
	for id := range classAccs {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return classAccs[ids[i]].count > classAccs[ids[j]].count })
	for _, id := range ids {
		ca := classAccs[id]
		ep := endpointAggs[ca.meta.Endpoint]
		epTotal := 0
		baseline := map[string]int{}
		if ep != nil {
			epTotal = ep.total
			baseline = ep.features
		}
		row := ClassRow{
			ID:                 id,
			Endpoint:           ca.meta.Endpoint,
			Field:              ca.meta.Field,
			Kind:               ca.meta.Kind,
			RepresentativePath: ca.path,
			Count:              ca.count,
			EndpointTotal:      epTotal,
			Rate:               rate(ca.count, epTotal),
			Features:           buildFeatureStats(ca.features, ca.count, baseline, epTotal),
			Samples:            s.collectSamplesLocked(id, q, from, to),
		}
		row.Delta_dist = buildDeltaDist(ca.deltas, &row)
		report.Classes = append(report.Classes, row)
	}

	times := make([]time.Time, 0, len(buckets))
	for t := range buckets {
		times = append(times, t)
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	for _, t := range times {
		b := buckets[t]
		label := t.Format("01-02 15:04")
		if q.Bucket != "hour" {
			label = t.Format("2006-01-02")
		}
		report.Buckets = append(report.Buckets, BucketRow{
			Start:                t,
			Label:                label,
			Total:                b.total,
			DiffRequests:         b.diff,
			DiffRate:             rate(b.diff, b.total),
			EndpointTotals:       b.endpointTotals,
			EndpointDiffRequests: b.endpointDiff,
			ClassCounts:          b.classCounts,
		})
	}

	report.Cutover = s.buildCutover(q, report.Endpoints, ev, evClasses, fromHour, toHour)
	return report
}

func (s *Store) normalizeRangeLocked(q Query) (time.Time, time.Time) {
	from, to := q.From, q.To
	if from.IsZero() || to.IsZero() {
		var minH, maxH int64
		first := true
		for k := range s.base {
			if first || k.Hour < minH {
				minH = k.Hour
			}
			if first || k.Hour > maxH {
				maxH = k.Hour
			}
			first = false
		}
		if first {
			now := time.Now().UTC()
			return now.Add(-24 * time.Hour), now
		}
		if from.IsZero() {
			from = time.Unix(minH, 0).UTC()
		}
		if to.IsZero() {
			to = time.Unix(maxH+3600, 0).UTC()
		}
	}
	if to.Before(from) {
		to = from
	}
	return from.UTC(), to.UTC()
}

func rate(n, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(n) / float64(total)
}

func buildFeatureStats(counts map[string]int, affected int, baseline map[string]int, total int) []FeatureStat {
	out := make([]FeatureStat, 0, len(counts))
	for f, n := range counts {
		name, value := splitFeature(f)
		bc := baseline[f]
		fs := FeatureStat{
			Feature:       name,
			Value:         value,
			Affected:      n,
			AffectedRate:  rate(n, affected),
			BaselineCount: bc,
			BaselineRate:  rate(bc, total),
		}
		if bc > 0 && total > 0 {
			fs.Lift = (float64(n) / float64(affected)) / (float64(bc) / float64(total))
		}
		out = append(out, fs)
	}
	sort.Slice(out, func(i, j int) bool {
		scoreI := out[i].AffectedRate * math.Log(1+out[i].Lift)
		scoreJ := out[j].AffectedRate * math.Log(1+out[j].Lift)
		if math.Abs(scoreI-scoreJ) > 1e-12 {
			return scoreI > scoreJ
		}
		return out[i].Affected > out[j].Affected
	})
	if len(out) > 30 {
		out = out[:30]
	}
	return out
}

func splitFeature(f string) (string, string) {
	parts := strings.SplitN(f, "=", 2)
	if len(parts) == 2 {
		return parts[0], parts[1]
	}
	return f, ""
}

func buildDeltaDist(deltas map[string]int, row *ClassRow) []DeltaCount {
	out := make([]DeltaCount, 0, len(deltas))
	for d, n := range deltas {
		v, _ := strconv.ParseFloat(d, 64)
		out = append(out, DeltaCount{Delta: d, Value: v, Count: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	if len(out) == 1 && out[0].Count > 0 {
		v := out[0].Value
		row.ConstantDelta = &v
		row.ConstantDeltaDisplay = formatConstantDelta(row.Field, v)
	}
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

func formatConstantDelta(field string, v float64) string {
	sign := ""
	if v > 0 {
		sign = "+"
	}
	if strings.HasSuffix(field, "_fen") || strings.Contains(field, "_fen") {
		yuan := v / 100
		return fmt.Sprintf("所有差异均为 %s%.2f 分(%s¥%.2f)", sign, v, sign, yuan)
	}
	if v == math.Trunc(v) {
		return fmt.Sprintf("所有差异均为 %s%.0f", sign, v)
	}
	return fmt.Sprintf("所有差异均为 %s%.2f", sign, v)
}

func (s *Store) collectSamplesLocked(id string, q Query, from, to time.Time) []Sample {
	byVersion := s.samples[id]
	if byVersion == nil {
		return nil
	}
	versions := make([]string, 0, len(byVersion))
	for v := range byVersion {
		if q.Version == "" || v == q.Version {
			versions = append(versions, v)
		}
	}
	sortVersions(versions)
	out := []Sample{}
	for _, v := range versions {
		for _, sm := range byVersion[v] {
			if sm.At.Before(from) || sm.At.After(to) {
				continue
			}
			out = append(out, sm)
			if len(out) >= 3 {
				return out
			}
		}
	}
	return out
}

func (s *Store) buildCutover(q Query, endpoints []EndpointRow, ev map[string]*evAcc, evClasses map[string]map[string]bool, _, _ int64) []CutoverRow {
	out := make([]CutoverRow, 0, len(endpoints))
	const minTraffic = 1000
	for _, ep := range endpoints {
		row := CutoverRow{Endpoint: ep.Endpoint}
		targetVersion := q.Version
		if targetVersion == "" {
			prefix := ep.Endpoint + "|"
			vs := []string{}
			for k := range ev {
				if strings.HasPrefix(k, prefix) {
					vs = append(vs, strings.TrimPrefix(k, prefix))
				}
			}
			targetVersion = LatestVersion(vs)
		}
		row.TargetVersion = targetVersion
		a := ev[ep.Endpoint+"|"+targetVersion]
		if a != nil {
			row.Total = a.total
			row.DiffRequests = a.diff
			row.DiffRate = rate(a.diff, a.total)
		}
		if set := evClasses[ep.Endpoint+"|"+targetVersion]; set != nil {
			row.BlockingClasses = len(set)
		}
		switch {
		case row.Total < minTraffic:
			row.Decision = "INSUFFICIENT_DATA"
			row.Reasons = append(row.Reasons, fmt.Sprintf("目标版本样本 %d，少于最低 %d，不能下结论", row.Total, minTraffic))
		case row.DiffRequests > 0:
			row.Decision = "NO_GO"
			row.Reasons = append(row.Reasons,
				fmt.Sprintf("目标版本仍有 %d 个差异请求，差异率 %.4f%%", row.DiffRequests, row.DiffRate*100),
				fmt.Sprintf("存在 %d 个未清零差异字段类别，票价/座位类差异必须为 0", row.BlockingClasses),
			)
		default:
			row.Decision = "GO"
			row.Reasons = append(row.Reasons,
				fmt.Sprintf("目标版本 %s 已有 %d 个样本", targetVersion, row.Total),
				"未发现未忽略的响应差异",
				"噪声字段和双端错误文案已按规则排除",
			)
		}
		out = append(out, row)
	}
	return out
}
