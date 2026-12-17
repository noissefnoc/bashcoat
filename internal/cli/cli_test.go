package cli

import (
	"bytes"
	"context"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func findBash5(t *testing.T) string {
	t.Helper()
	for _, cand := range []string{"bash", "/opt/homebrew/bin/bash", "/usr/local/bin/bash"} {
		p, err := exec.LookPath(cand)
		if err != nil {
			continue
		}
		out, err := exec.Command(p, "-c", `printf '%s' "${BASH_VERSINFO[0]:-0}"`).Output()
		if err == nil {
			if major, convErr := strconv.Atoi(strings.TrimSpace(string(out))); convErr == nil && major >= 5 {
				return p
			}
		}
	}
	t.Fatal("Bash 5.0+ executable not found")
	return ""
}

func TestRun_CLI(t *testing.T) {
	bash5 := findBash5(t)
	tmpDir := t.TempDir()
	t.Chdir(tmpDir)

	targetPath := filepath.Join(tmpDir, "sample.sh")
	lcovPath := filepath.Join(tmpDir, "nested", "dir", "coverage.lcov")

	script := `#!/usr/bin/env bash
greet() {
    echo "hi $1"
}
greet "user"
`
	if err := os.WriteFile(targetPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	args := []string{
		"-t", targetPath,
		"-o", lcovPath,
		"--",
		bash5, targetPath,
	}

	code := Run(context.Background(), args, strings.NewReader(""), stdout, stderr)
	if code != 0 {
		t.Errorf("expected exit code 0, got %d (stderr: %s)", code, stderr.String())
	}

	lcovBytes, err := os.ReadFile(lcovPath)
	if err != nil {
		t.Fatalf("failed to read generated LCOV file: %v", err)
	}
	lcovStr := string(lcovBytes)
	for _, want := range []string{"SF:sample.sh", "FN:2,greet", "FNDA:1,greet", "FNF:1", "FNH:1", "end_of_record"} {
		if !strings.Contains(lcovStr, want) {
			t.Errorf("LCOV missing %q:\n%s", want, lcovStr)
		}
	}

	if !strings.Contains(stdout.String(), "Coverage") || !strings.Contains(stdout.String(), "Funcs") || !strings.Contains(stdout.String(), "1/1") || !strings.Contains(stdout.String(), "100.0%") {
		t.Errorf("expected summary table with function coverage in stdout, got:\n%s", stdout.String())
	}
}

func TestRun_CommaFilenameAndDashDashFlagValue(t *testing.T) {
	bash5 := findBash5(t)
	tmpDir := t.TempDir()
	t.Chdir(tmpDir)

	commaTarget := filepath.Join(tmpDir, "a,b.sh")
	if err := os.WriteFile(commaTarget, []byte("#!/usr/bin/env bash\necho comma\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	// Pass "-o --" as an output filename literally named "--", followed by real "--" separator
	args := []string{
		"-t", "a,b.sh",
		"-o", "--",
		"--",
		bash5, commaTarget,
	}

	code := Run(context.Background(), args, strings.NewReader(""), stdout, stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %s)", code, stderr.String())
	}

	if _, err := os.Stat(filepath.Join(tmpDir, "--")); err != nil {
		t.Errorf("expected literal LCOV file named '--' to be created: %v", err)
	}
}

func TestRun_MissingArgs(t *testing.T) {
	stderr := &bytes.Buffer{}
	code := Run(context.Background(), []string{}, strings.NewReader(""), &bytes.Buffer{}, stderr)
	if code != 2 {
		t.Errorf("expected code 2 for missing args, got %d", code)
	}
}

func TestRun_EmptyTargetRejectedAndQuietFlagDetection(t *testing.T) {
	stderr := &bytes.Buffer{}
	code := Run(context.Background(), []string{"-t", "", "--", "true"}, strings.NewReader(""), &bytes.Buffer{}, stderr)
	if code != 2 {
		t.Errorf("expected code 2 for empty -t, got %d", code)
	}

	if !HasQuietFlag([]string{"-q", "-t", "a.sh", "--", "bats"}) {
		t.Error("expected HasQuietFlag to detect -q")
	}
	if HasQuietFlag([]string{"-t", "a.sh", "--", "bats", "-q"}) {
		t.Error("expected HasQuietFlag to ignore -q after --")
	}
	if HasQuietFlag([]string{"-q", "-q=false", "-t", "a.sh", "--", "bats"}) {
		t.Error("expected HasQuietFlag to respect -q=false override")
	}
}

func TestRun_CoberturaFormatDefaultOutput(t *testing.T) {
	bash5 := findBash5(t)
	tmpDir := t.TempDir()
	t.Chdir(tmpDir)

	targetPath := filepath.Join(tmpDir, "sample.sh")
	script := `#!/usr/bin/env bash
greet() {
    echo "hi $1"
}
greet "user"
`
	if err := os.WriteFile(targetPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	args := []string{
		"-t", targetPath,
		"-f", "cobertura",
		"--",
		bash5, targetPath,
	}

	code := Run(context.Background(), args, strings.NewReader(""), stdout, stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d (stderr: %s)", code, stderr.String())
	}

	xmlBytes, err := os.ReadFile(filepath.Join(tmpDir, "coverage.xml"))
	if err != nil {
		t.Fatalf("expected default coverage.xml to be created: %v", err)
	}

	xmlStr := string(xmlBytes)
	if !strings.Contains(xmlStr, "coverage-04.dtd") || !strings.Contains(xmlStr, `filename="sample.sh"`) || !strings.Contains(xmlStr, `<method name="greet"`) {
		t.Errorf("unexpected Cobertura XML content:\n%s", xmlStr)
	}

	var parsed struct {
		XMLName      xml.Name `xml:"coverage"`
		LineRate     float64  `xml:"line-rate,attr"`
		LinesValid   int      `xml:"lines-valid,attr"`
		LinesCovered int      `xml:"lines-covered,attr"`
	}
	if err := xml.Unmarshal(xmlBytes, &parsed); err != nil {
		t.Fatalf("generated coverage.xml is not valid XML: %v\n%s", err, xmlStr)
	}
	if parsed.LineRate != 1 || parsed.LinesValid == 0 || parsed.LinesCovered != parsed.LinesValid {
		t.Errorf("unexpected parsed Cobertura stats: %+v", parsed)
	}

	// Default lcov.info should NOT be created when -f cobertura is used
	if _, err := os.Stat(filepath.Join(tmpDir, "lcov.info")); !os.IsNotExist(err) {
		t.Errorf("expected lcov.info not to exist when -f cobertura is set, stat err: %v", err)
	}
}

func TestRun_CoberturaFormatExplicitOutputAndDisable(t *testing.T) {
	bash5 := findBash5(t)
	tmpDir := t.TempDir()
	t.Chdir(tmpDir)

	targetPath := filepath.Join(tmpDir, "sample.sh")
	if err := os.WriteFile(targetPath, []byte("#!/usr/bin/env bash\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	customOut := filepath.Join(tmpDir, "reports", "cobertura.xml")
	stderr := &bytes.Buffer{}
	code := Run(context.Background(), []string{
		"-t", targetPath,
		"-format", "COBERTURA",
		"-o", customOut,
		"--",
		bash5, targetPath,
	}, strings.NewReader(""), &bytes.Buffer{}, stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %s)", code, stderr.String())
	}
	if _, err := os.Stat(customOut); err != nil {
		t.Fatalf("expected custom output file %s: %v", customOut, err)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "coverage.xml")); !os.IsNotExist(err) {
		t.Errorf("expected default coverage.xml not to be created when -o is explicit")
	}

	// Explicit -o "" disables file output even for cobertura format
	stderr.Reset()
	code = Run(context.Background(), []string{
		"-t", targetPath,
		"-f", "cobertura",
		"-o", "",
		"--",
		bash5, targetPath,
	}, strings.NewReader(""), &bytes.Buffer{}, stderr)
	if code != 0 {
		t.Fatalf("expected exit 0 when -o '' disables output, got %d (stderr: %s)", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "coverage.xml")); !os.IsNotExist(err) {
		t.Errorf("expected no coverage.xml when -o '' is set")
	}
}

func TestRun_InvalidFormatRejected(t *testing.T) {
	stderr := &bytes.Buffer{}
	code := Run(context.Background(), []string{"-f", "json", "-t", "nonexistent.sh", "--", "true"}, strings.NewReader(""), &bytes.Buffer{}, stderr)
	if code != 2 {
		t.Errorf("expected exit code 2 for unsupported format, got %d", code)
	}
	if !strings.Contains(stderr.String(), "unsupported format") {
		t.Errorf("expected unsupported format error message, got:\n%s", stderr.String())
	}
}

func TestSplitFlagAndCmdArgs_FormatFlag(t *testing.T) {
	flagArgs, cmdArgs := splitFlagAndCmdArgs([]string{"-f", "--", "-t", "a.sh", "--", "bats", "test.bats"})
	if strings.Join(flagArgs, " ") != "-f -- -t a.sh" {
		t.Errorf("unexpected flagArgs: %v", flagArgs)
	}
	if strings.Join(cmdArgs, " ") != "bats test.bats" {
		t.Errorf("unexpected cmdArgs: %v", cmdArgs)
	}
}

func TestSplitFlagAndCmdArgs_ThresholdFlags(t *testing.T) {
	for _, flagName := range []string{"-min-coverage", "--min-coverage", "-min-func-coverage", "--min-func-coverage"} {
		flagArgs, cmdArgs := splitFlagAndCmdArgs([]string{flagName, "--", "-t", "a.sh", "--", "bats", "test.bats"})
		wantFlags := flagName + " -- -t a.sh"
		if strings.Join(flagArgs, " ") != wantFlags {
			t.Errorf("%s: got flagArgs %q, want %q", flagName, strings.Join(flagArgs, " "), wantFlags)
		}
		if strings.Join(cmdArgs, " ") != "bats test.bats" {
			t.Errorf("%s: unexpected cmdArgs: %v", flagName, cmdArgs)
		}
	}
}

func TestRun_InvalidThresholdFlags(t *testing.T) {
	invalidArgs := [][]string{
		{"-min-coverage", "-1", "-t", "a.sh", "--", "true"},
		{"-min-coverage", "100.1", "-t", "a.sh", "--", "true"},
		{"-min-coverage", "abc", "-t", "a.sh", "--", "true"},
		{"-min-coverage", "NaN", "-t", "a.sh", "--", "true"},
		{"-min-coverage", "Inf", "-t", "a.sh", "--", "true"},
		{"-min-func-coverage", "-0.1", "-t", "a.sh", "--", "true"},
		{"-min-func-coverage", "101", "-t", "a.sh", "--", "true"},
	}

	for _, args := range invalidArgs {
		stderr := &bytes.Buffer{}
		code := Run(context.Background(), args, strings.NewReader(""), &bytes.Buffer{}, stderr)
		if code != 2 {
			t.Errorf("args %v: expected exit code 2, got %d (stderr: %s)", args, code, stderr.String())
		}
	}
}

func TestRun_MinCoverageAndMinFuncCoverage(t *testing.T) {
	bash5 := findBash5(t)
	tmpDir := t.TempDir()
	t.Chdir(tmpDir)

	targetPath := filepath.Join(tmpDir, "partial.sh")
	script := `#!/usr/bin/env bash
used_fn() {
    echo "used"
}
unused_fn() {
    echo "unused 1"
    echo "unused 2"
}
used_fn
`
	if err := os.WriteFile(targetPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// Executable lines: 3 (hit), 6 (miss), 7 (miss), 9 (hit) -> 2/4 = 50.0% lines
	// Functions: used_fn (hit), unused_fn (miss) -> 1/2 = 50.0% funcs

	t.Run("meets_both_thresholds", func(t *testing.T) {
		stdout := &bytes.Buffer{}
		stderr := &bytes.Buffer{}
		code := Run(context.Background(), []string{
			"-t", targetPath,
			"-o", "",
			"-min-coverage", "50",
			"-min-func-coverage", "50",
			"--",
			bash5, targetPath,
		}, strings.NewReader(""), stdout, stderr)
		if code != 0 {
			t.Fatalf("expected exit 0, got %d (stderr: %s)", code, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("expected empty stderr, got: %s", stderr.String())
		}
	})

	t.Run("fails_line_threshold_still_writes_report_and_summary", func(t *testing.T) {
		stdout := &bytes.Buffer{}
		stderr := &bytes.Buffer{}
		lcovPath := filepath.Join(tmpDir, "threshold.lcov")
		code := Run(context.Background(), []string{
			"-t", targetPath,
			"-o", lcovPath,
			"-min-coverage", "80",
			"--",
			bash5, targetPath,
		}, strings.NewReader(""), stdout, stderr)
		if code != 1 {
			t.Fatalf("expected exit 1, got %d (stderr: %s)", code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "line coverage 50.0% (2/4) is below minimum 80.0%") {
			t.Errorf("unexpected stderr: %s", stderr.String())
		}
		if !strings.Contains(stdout.String(), "partial.sh") {
			t.Errorf("expected summary table in stdout, got:\n%s", stdout.String())
		}
		if _, err := os.Stat(lcovPath); err != nil {
			t.Errorf("expected report file to be written despite threshold failure: %v", err)
		}
	})

	t.Run("fails_both_thresholds", func(t *testing.T) {
		stderr := &bytes.Buffer{}
		code := Run(context.Background(), []string{
			"-t", targetPath,
			"-o", "",
			"-min-coverage", "75",
			"-min-func-coverage", "80",
			"--",
			bash5, targetPath,
		}, strings.NewReader(""), &bytes.Buffer{}, stderr)
		if code != 1 {
			t.Fatalf("expected exit 1, got %d", code)
		}
		errStr := stderr.String()
		if !strings.Contains(errStr, "line coverage 50.0% (2/4) is below minimum 75.0%") {
			t.Errorf("missing line violation in stderr:\n%s", errStr)
		}
		if !strings.Contains(errStr, "function coverage 50.0% (1/2) is below minimum 80.0%") {
			t.Errorf("missing function violation in stderr:\n%s", errStr)
		}
	})

	t.Run("quiet_still_reports_threshold_error", func(t *testing.T) {
		stdout := &bytes.Buffer{}
		stderr := &bytes.Buffer{}
		code := Run(context.Background(), []string{
			"-q",
			"-t", targetPath,
			"-o", "",
			"-min-coverage", "90",
			"--",
			bash5, targetPath,
		}, strings.NewReader(""), stdout, stderr)
		if code != 1 {
			t.Fatalf("expected exit 1, got %d", code)
		}
		if strings.Contains(stdout.String(), "Coverage") {
			t.Errorf("expected summary table suppressed by -q, got:\n%s", stdout.String())
		}
		if !strings.Contains(stderr.String(), "line coverage 50.0% (2/4) is below minimum 90.0%") {
			t.Errorf("expected threshold error on stderr even with -q, got:\n%s", stderr.String())
		}
	})

	t.Run("preserves_test_command_exit_code", func(t *testing.T) {
		stderr := &bytes.Buffer{}
		code := Run(context.Background(), []string{
			"-t", targetPath,
			"-o", "",
			"-min-coverage", "100",
			"--",
			bash5, "-c", "exit 42",
		}, strings.NewReader(""), &bytes.Buffer{}, stderr)
		if code != 42 {
			t.Fatalf("expected test command exit code 42, got %d (stderr: %s)", code, stderr.String())
		}
		if strings.Contains(stderr.String(), "below minimum") {
			t.Errorf("expected no threshold error when test command already failed, got:\n%s", stderr.String())
		}
	})
}

func TestRun_ShowUncovered(t *testing.T) {
	bash5 := findBash5(t)
	tmpDir := t.TempDir()
	t.Chdir(tmpDir)

	partialPath := filepath.Join(tmpDir, "partial.sh")
	partialScript := `#!/usr/bin/env bash
used_fn() {
    echo "used"
}
unused_fn() {
    echo "unused 1"
    echo "unused 2"
}
used_fn
`
	if err := os.WriteFile(partialPath, []byte(partialScript), 0o755); err != nil {
		t.Fatal(err)
	}

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	code := Run(context.Background(), []string{
		"-t", partialPath,
		"-o", "",
		"-show-uncovered",
		"--",
		bash5, partialPath,
	}, strings.NewReader(""), stdout, stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %s)", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"Uncovered:\n", "  partial.sh\n", "    lines: 6-7\n", "    funcs: unused_fn\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q:\n%s", want, out)
		}
	}

	// Quiet suppresses uncovered details along with summary
	stdout.Reset()
	code = Run(context.Background(), []string{
		"-q",
		"-t", partialPath,
		"-o", "",
		"-show-uncovered",
		"--",
		bash5, partialPath,
	}, strings.NewReader(""), stdout, stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	if strings.Contains(stdout.String(), "Uncovered:") {
		t.Errorf("expected -q to suppress uncovered summary, got:\n%s", stdout.String())
	}

	// Fully covered script shows "Uncovered: none"
	fullPath := filepath.Join(tmpDir, "full.sh")
	if err := os.WriteFile(fullPath, []byte("#!/usr/bin/env bash\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	code = Run(context.Background(), []string{
		"-t", fullPath,
		"-o", "",
		"-show-uncovered",
		"--",
		bash5, fullPath,
	}, strings.NewReader(""), stdout, stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	if !strings.Contains(stdout.String(), "Uncovered: none\n") {
		t.Errorf("expected 'Uncovered: none' for fully covered script, got:\n%s", stdout.String())
	}
}
