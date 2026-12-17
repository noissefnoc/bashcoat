package report

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/noissefnoc/bashcoat/internal/trace"
)

const thresholdEpsilon = 1e-9

// Thresholds configures minimum required total coverage percentages (0-100).
// Nil pointers disable the corresponding threshold check.
type Thresholds struct {
	MinLineCoverage *float64
	MinFuncCoverage *float64
}

// ThresholdViolation describes a failed coverage threshold check.
type ThresholdViolation struct {
	Metric   string // "line" or "function"
	Actual   float64
	Required float64
	Hit      int
	Found    int
}

// Message returns a human-readable description of the threshold failure.
func (v ThresholdViolation) Message() string {
	reqStr := formatThresholdPercent(v.Required)
	if v.Found == 0 {
		return fmt.Sprintf("%s coverage N/A (0/0) is below minimum %s", v.Metric, reqStr)
	}
	actStr := formatActualPercent(v.Actual, v.Required)
	return fmt.Sprintf("%s coverage %s (%d/%d) is below minimum %s", v.Metric, actStr, v.Hit, v.Found, reqStr)
}

// CheckThresholds evaluates total line and function coverage across profiles
// against the configured thresholds and returns any violations.
func CheckThresholds(profiles []*trace.Profile, t Thresholds) []ThresholdViolation {
	if t.MinLineCoverage == nil && t.MinFuncCoverage == nil {
		return nil
	}

	var totalLinesFound, totalLinesHit int
	var totalFuncsFound, totalFuncsHit int
	for _, p := range profiles {
		totalLinesFound += p.LinesFound
		totalLinesHit += p.LinesHit
		totalFuncsFound += p.FunctionsFound
		totalFuncsHit += p.FunctionsHit
	}

	var violations []ThresholdViolation
	if t.MinLineCoverage != nil {
		if v, failed := checkMetric("line", totalLinesHit, totalLinesFound, *t.MinLineCoverage); failed {
			violations = append(violations, v)
		}
	}
	if t.MinFuncCoverage != nil {
		if v, failed := checkMetric("function", totalFuncsHit, totalFuncsFound, *t.MinFuncCoverage); failed {
			violations = append(violations, v)
		}
	}
	return violations
}

func checkMetric(metric string, hit, found int, required float64) (ThresholdViolation, bool) {
	actual := 0.0
	if found > 0 {
		actual = float64(hit) * 100.0 / float64(found)
	}
	if actual+thresholdEpsilon < required {
		return ThresholdViolation{
			Metric:   metric,
			Actual:   actual,
			Required: required,
			Hit:      hit,
			Found:    found,
		}, true
	}
	return ThresholdViolation{}, false
}

func formatThresholdPercent(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s + "%"
}

func formatActualPercent(actual, required float64) string {
	for _, prec := range []int{1, 2, 4, 6} {
		pow := math.Pow(10, float64(prec))
		if math.Round(actual*pow)/pow < required {
			return fmt.Sprintf("%.*f%%", prec, actual)
		}
	}
	return strconv.FormatFloat(actual, 'f', -1, 64) + "%"
}
