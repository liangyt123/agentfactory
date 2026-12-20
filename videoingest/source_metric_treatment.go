package videoingest

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	MetricForwardTarget = "forward_target_not_actual"
	MetricFloorFootnote = "exact_floor_as_footnote"
	MetricFixedUtilized = "fixed_capacity_remainder"
)

type SourceMetricTreatment struct {
	Mode            string `json:"presentation"`
	Spoken          string `json:"approved_spoken_value,omitempty"`
	UsedTenths      int    `json:"capacity_used_tenths,omitempty"`
	RemainingTenths int    `json:"capacity_remainder_tenths,omitempty"`
}

var dollarsInHundredMillion = regexp.MustCompile(`^([1-9][0-9]{0,7})亿美元$`)
var exactUtilization = regexp.MustCompile(`^(100|[1-9]?[0-9])\.([0-9])%$`)

func sourceInteger(s string, match *regexp.Regexp) int {
	if v := match.FindStringSubmatch(s); len(v) == 2 {
		if n, e := strconv.Atoi(v[1]); e == nil {
			return n
		}
	}
	return -1
}

func CapacityTenths(s string) (int, error) {
	m := exactUtilization.FindStringSubmatch(s)
	if len(m) != 3 {
		return 0, errors.New("capacity needs a verified percentage with one decimal place")
	}
	d, _ := strconv.Atoi(m[1] + m[2])
	if d < 0 || d > 1000 {
		return 0, errors.New("capacity denominator exceeds full capacity")
	}
	return d, nil
}

func (m SourceMetricTreatment) Validate(d SourceEvidenceScene) error {
	if d.ValidateFields() != nil {
		return errors.New("invalid source metric")
	}
	zero := m.UsedTenths == 0 && m.RemainingTenths == 0
	switch m.Mode {
	case MetricForwardTarget:
		if d.Job == EvidenceForward && strings.Contains(d.Context, "目标") && zero && m.Spoken == "" {
			return nil
		}
	case MetricFloorFootnote:
		n, k := sourceInteger(d.Value, dollarsInHundredMillion), sourceInteger(m.Spoken, dollarsInHundredMillion)
		if d.Job == EvidenceActual && strings.Contains(d.Metric, "底价") && strings.Contains(d.Context, "非收入") && zero && n > 0 && k >= 0 && n != k && k == (n+5)/10*10 {
			return nil
		}
	case MetricFixedUtilized:
		n, e := CapacityTenths(d.Value)
		if e == nil && d.Job == EvidenceOperation && d.Metric == "利用率" && m.Spoken == "" && m.UsedTenths == n && m.RemainingTenths == 1000-n {
			return nil
		}
	}
	return fmt.Errorf("unverified factual presentation %s", m.Mode)
}
