package store

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"sort"
	"sync"
	"time"

	"ferryshadow/internal/compare"
	"ferryshadow/internal/model"
)

type Key struct {
	Hour     int64
	Endpoint string
	Version  string
	ClassID  string
}

type BaseAgg struct {
	Total            int
	DiffRequests     int
	NoiseIgnored     int
	ErrorTextIgnored int
	Features         map[string]int
}

type ClassAgg struct {
	Count    int
	Field    string
	Kind     string
	Path     string
	Deltas   map[string]int
	Features map[string]int
}

type Sample struct {
	ID        string              `json:"id"`
	ClassID   string              `json:"class_id"`
	RequestID string              `json:"request_id"`
	At        time.Time           `json:"at"`
	Version   string              `json:"version"`
	Request   model.Request       `json:"request"`
	Diffs     []compare.FieldDiff `json:"diffs"`
	OldJSON   string              `json:"old_json"`
	NewJSON   string              `json:"new_json"`
}

type ClassMeta struct {
	ID       string `json:"id"`
	Endpoint string `json:"endpoint"`
	Field    string `json:"field"`
	Kind     string `json:"kind"`
}

type Record struct {
	At      time.Time
	Version string
	Request model.Request
	Result  compare.Result
	Old     *model.Response
	New     *model.Response
}

type Store struct {
	mu       sync.RWMutex
	base     map[Key]*BaseAgg
	classes  map[Key]*ClassAgg
	meta     map[string]ClassMeta
	versions map[string]bool
	samples  map[string]map[string][]Sample
}

func New() *Store {
	return &Store{
		base:     make(map[Key]*BaseAgg),
		classes:  make(map[Key]*ClassAgg),
		meta:     make(map[string]ClassMeta),
		versions: make(map[string]bool),
		samples:  make(map[string]map[string][]Sample),
	}
}

func ClassID(endpoint model.Endpoint, field, kind string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(string(endpoint) + "|" + field + "|" + kind))
	return fmt.Sprintf("c_%016x", h.Sum64())
}

func (s *Store) Record(rec Record) {
	s.mu.Lock()
	defer s.mu.Unlock()

	hour := rec.At.Truncate(time.Hour).Unix()
	endpoint := string(rec.Request.Endpoint)
	s.versions[rec.Version] = true

	bk := Key{Hour: hour, Endpoint: endpoint, Version: rec.Version}
	b := s.base[bk]
	if b == nil {
		b = &BaseAgg{Features: map[string]int{}}
		s.base[bk] = b
	}
	b.Total++
	if !rec.Result.Match {
		b.DiffRequests++
	}
	b.NoiseIgnored += rec.Result.IgnoredNoiseFields
	b.ErrorTextIgnored += rec.Result.IgnoredErrorTextFields
	for k, v := range rec.Request.Features() {
		if k == "endpoint" {
			continue
		}
		b.Features[k+"="+v]++
	}

	seenClasses := map[string]bool{}
	for _, d := range rec.Result.Diffs {
		id := ClassID(rec.Request.Endpoint, d.Field, d.Kind)
		ck := Key{Hour: hour, Endpoint: endpoint, Version: rec.Version, ClassID: id}
		a := s.classes[ck]
		if a == nil {
			a = &ClassAgg{
				Field:    d.Field,
				Kind:     d.Kind,
				Path:     d.Path,
				Deltas:   map[string]int{},
				Features: map[string]int{},
			}
			s.classes[ck] = a
		}
		if d.Delta != nil {
			a.Deltas[fmt.Sprintf("%.2f", *d.Delta)]++
		}
		if _, ok := s.meta[id]; !ok {
			s.meta[id] = ClassMeta{ID: id, Endpoint: endpoint, Field: d.Field, Kind: d.Kind}
		} else {
			// Keep a concrete indexed path if the first one was normalized oddly.
			if s.meta[id].Field == "" {
				m := s.meta[id]
				m.Field = d.Field
				m.Kind = d.Kind
				s.meta[id] = m
			}
		}

		if !seenClasses[id] {
			seenClasses[id] = true
			a.Count++
			for k, v := range rec.Request.Features() {
				if k == "endpoint" {
					continue
				}
				a.Features[k+"="+v]++
			}
			s.maybeAddSampleLocked(id, rec)
		}
	}
}

func (s *Store) maybeAddSampleLocked(classID string, rec Record) {
	byVersion := s.samples[classID]
	if byVersion == nil {
		byVersion = map[string][]Sample{}
		s.samples[classID] = byVersion
	}
	if len(byVersion[rec.Version]) >= 3 {
		return
	}
	oldJSON := mustIndent(rec.Old)
	newJSON := mustIndent(rec.New)
	sample := Sample{
		ID:        fmt.Sprintf("%s-%s", rec.Request.ID, classID),
		ClassID:   classID,
		RequestID: rec.Request.ID,
		At:        rec.At,
		Version:   rec.Version,
		Request:   rec.Request,
		Diffs:     append([]compare.FieldDiff(nil), rec.Result.Diffs...),
		OldJSON:   oldJSON,
		NewJSON:   newJSON,
	}
	byVersion[rec.Version] = append(byVersion[rec.Version], sample)
}

func mustIndent(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return ""
	}
	return string(b)
}

func (s *Store) Versions() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.versions))
	for v := range s.versions {
		out = append(out, v)
	}
	sortVersions(out)
	return out
}

func sortVersions(vs []string) {
	sort.Slice(vs, func(i, j int) bool {
		return compareVersion(vs[i], vs[j]) > 0
	})
}

func compareVersion(a, b string) int {
	pa := parseVersion(a)
	pb := parseVersion(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func LatestVersion(vs []string) string {
	if len(vs) == 0 {
		return ""
	}
	cp := append([]string(nil), vs...)
	sortVersions(cp)
	return cp[0]
}
