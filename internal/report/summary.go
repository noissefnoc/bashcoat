package report

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/noissefnoc/bashcoat/internal/trace"
)

// SummaryOptions configures terminal summary rendering.
type SummaryOptions struct {
	ShowUncovered bool
}

// WriteSummary formats profiles into a clean, human-readable terminal table.
func WriteSummary(w io.Writer, profiles []*trace.Profile) error {
	return WriteSummaryWithOptions(w, profiles, SummaryOptions{})
}

// WriteSummaryWithOptions formats profiles into a clean, human-readable terminal table
// with optional uncovered line ranges and uncovered function names.
func WriteSummaryWithOptions(w io.Writer, profiles []*trace.Profile, opts SummaryOptions) error {
	if len(profiles) == 0 {
		_, err := fmt.Fprintln(w, "No coverage profiles collected.")
		return err
	}

	sortedProfiles := make([]*trace.Profile, len(profiles))
	copy(sortedProfiles, profiles)
	sort.Slice(sortedProfiles, func(i, j int) bool {
		return sortedProfiles[i].SourceFile < sortedProfiles[j].SourceFile
	})

	maxFileLen := 4 // "File"
	if len(sortedProfiles) > 1 {
		maxFileLen = 5 // "Total"
	}
	maxFuncsLen := 5 // "Funcs"
	totalFound := 0
	totalHit := 0
	totalFuncsFound := 0
	totalFuncsHit := 0

	for _, p := range sortedProfiles {
		if width := displayWidth(p.SourceFile); width > maxFileLen {
			maxFileLen = width
		}
		if fStr := fmt.Sprintf("%d/%d", p.FunctionsHit, p.FunctionsFound); len(fStr) > maxFuncsLen {
			maxFuncsLen = len(fStr)
		}
		totalFound += p.LinesFound
		totalHit += p.LinesHit
		totalFuncsFound += p.FunctionsFound
		totalFuncsHit += p.FunctionsHit
	}
	if len(sortedProfiles) > 1 {
		if fStr := fmt.Sprintf("%d/%d", totalFuncsHit, totalFuncsFound); len(fStr) > maxFuncsLen {
			maxFuncsLen = len(fStr)
		}
	}

	sep := fmt.Sprintf("%s-+-------+---------+----------+-%s-+---------",
		strings.Repeat("-", maxFileLen), strings.Repeat("-", maxFuncsLen))

	// Header
	if _, err := fmt.Fprintf(w, "\n%s | Lines | Covered | Coverage | %*s |   Fn Cov\n",
		padRightDisplay("File", maxFileLen), maxFuncsLen, "Funcs"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, sep); err != nil {
		return err
	}

	// Rows
	for _, p := range sortedProfiles {
		fStr := fmt.Sprintf("%d/%d", p.FunctionsHit, p.FunctionsFound)
		if _, err := fmt.Fprintf(w, "%s | %5d | %7d | %s | %*s | %s\n",
			padRightDisplay(p.SourceFile, maxFileLen), p.LinesFound, p.LinesHit, formatCoverage(p.LinesFound, p.LinesHit),
			maxFuncsLen, fStr, formatCoverage(p.FunctionsFound, p.FunctionsHit)); err != nil {
			return err
		}
	}

	// Footer total
	if len(sortedProfiles) > 1 {
		if _, err := fmt.Fprintln(w, sep); err != nil {
			return err
		}
		fStr := fmt.Sprintf("%d/%d", totalFuncsHit, totalFuncsFound)
		if _, err := fmt.Fprintf(w, "%s | %5d | %7d | %s | %*s | %s\n",
			padRightDisplay("Total", maxFileLen), totalFound, totalHit, formatCoverage(totalFound, totalHit),
			maxFuncsLen, fStr, formatCoverage(totalFuncsFound, totalFuncsHit)); err != nil {
			return err
		}
	}

	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}

	if opts.ShowUncovered {
		if err := writeUncoveredDetails(w, sortedProfiles); err != nil {
			return err
		}
	}

	return nil
}

func writeUncoveredDetails(w io.Writer, profiles []*trace.Profile) error {
	type fileUncovered struct {
		sourceFile string
		lineRanges string
		funcs      []string
	}

	var items []fileUncovered
	for _, p := range profiles {
		lines := collectUncoveredLines(p.Hits)
		funcs := collectUncoveredFuncs(p.Functions)
		if len(lines) == 0 && len(funcs) == 0 {
			continue
		}
		items = append(items, fileUncovered{
			sourceFile: p.SourceFile,
			lineRanges: formatLineRanges(lines),
			funcs:      funcs,
		})
	}

	if len(items) == 0 {
		_, err := fmt.Fprint(w, "Uncovered: none\n\n")
		return err
	}

	if _, err := fmt.Fprintln(w, "Uncovered:"); err != nil {
		return err
	}
	for _, item := range items {
		if _, err := fmt.Fprintf(w, "  %s\n", item.sourceFile); err != nil {
			return err
		}
		if item.lineRanges != "" {
			if _, err := fmt.Fprintf(w, "    lines: %s\n", item.lineRanges); err != nil {
				return err
			}
		}
		if len(item.funcs) > 0 {
			if _, err := fmt.Fprintf(w, "    funcs: %s\n", strings.Join(item.funcs, ", ")); err != nil {
				return err
			}
		}
	}
	_, err := fmt.Fprintln(w)
	return err
}

func collectUncoveredLines(hits map[int]int) []int {
	if len(hits) == 0 {
		return nil
	}
	var lines []int
	for line, count := range hits {
		if count == 0 {
			lines = append(lines, line)
		}
	}
	sort.Ints(lines)
	return lines
}

func collectUncoveredFuncs(funcs []trace.FunctionCoverage) []string {
	if len(funcs) == 0 {
		return nil
	}
	var uncovered []string
	for _, fn := range funcs {
		if fn.LinesHit == 0 {
			uncovered = append(uncovered, fn.Name)
		}
	}
	return uncovered
}

func formatLineRanges(lines []int) string {
	if len(lines) == 0 {
		return ""
	}
	var parts []string
	start := lines[0]
	end := lines[0]
	for _, line := range lines[1:] {
		if line == end {
			continue
		}
		if line == end+1 {
			end = line
			continue
		}
		parts = append(parts, formatRange(start, end))
		start = line
		end = line
	}
	parts = append(parts, formatRange(start, end))
	return strings.Join(parts, ", ")
}

func formatRange(start, end int) string {
	if start == end {
		return strconv.Itoa(start)
	}
	return fmt.Sprintf("%d-%d", start, end)
}

func formatCoverage(found, hit int) string {
	if found == 0 {
		return fmt.Sprintf("%8s", "N/A")
	}
	pct := float64(hit) / float64(found) * 100.0
	return fmt.Sprintf("%7.1f%%", pct)
}

func padRightDisplay(s string, width int) string {
	n := displayWidth(s)
	if n >= width {
		return s
	}
	return s + strings.Repeat(" ", width-n)
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += runeDisplayWidth(r)
	}
	return w
}

func runeDisplayWidth(r rune) int {
	if r < 0x20 || (r >= 0x7f && r < 0xa0) {
		return 0
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) {
		return 0
	}
	if unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r) ||
		(r >= 0x2E80 && r <= 0x303F) ||
		(r >= 0x3190 && r <= 0x33FF) ||
		(r >= 0xFF01 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x1F300 && r <= 0x1FAFF) {
		return 2
	}
	return 1
}
