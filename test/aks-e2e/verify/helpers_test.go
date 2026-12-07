// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

//go:build aks_e2e

// Package verify holds the automated checks of the AKS real-cluster verification kit.
// The tests read what scripts/collect.sh wrote under test/aks-e2e/out and run the KHI
// binary in job mode. Run them through scripts/verify.sh, or directly with
//
//	KHI_BIN=/path/to/khi go test -tags aks_e2e ./test/aks-e2e/verify/ -v -count=1
package verify

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

// outDir is the directory written by the scripts (test/aks-e2e/out by default).
func outDir() string {
	if dir := os.Getenv("AKS_E2E_OUT"); dir != "" {
		return dir
	}
	return filepath.Join("..", "out")
}

// ---------------------------------------------------------------------------
// Result recording: every check is a subtest named after its checklist ID.
// TestMain writes out/report.md from the recorded results.

type checkResult struct {
	ID     string
	Title  string
	Status string
	Notes  []string
}

var (
	resultsMu sync.Mutex
	results   []*checkResult
)

// check is a handle used inside a subtest to record notes for the report.
type check struct {
	t      *testing.T
	result *checkResult
}

// note records an observation, shown in the test log and in the report.
func (c *check) note(format string, args ...any) {
	c.t.Helper()
	msg := fmt.Sprintf(format, args...)
	c.t.Log(msg)
	c.result.Notes = append(c.result.Notes, msg)
}

// fail records a failed expectation without stopping the subtest.
func (c *check) fail(format string, args ...any) {
	c.t.Helper()
	msg := fmt.Sprintf(format, args...)
	c.t.Error(msg)
	c.result.Notes = append(c.result.Notes, "NG: "+msg)
}

// runCheck runs fn as a subtest named "<id> <title>" and records its result.
func runCheck(t *testing.T, id, title string, fn func(c *check)) {
	t.Helper()
	t.Run(id+"_"+strings.ReplaceAll(title, " ", "_"), func(t *testing.T) {
		result := &checkResult{ID: id, Title: title}
		resultsMu.Lock()
		results = append(results, result)
		resultsMu.Unlock()
		t.Cleanup(func() {
			// A subtest can record a failure and then skip; the failure wins.
			switch {
			case t.Failed():
				result.Status = "FAIL"
			case t.Skipped():
				result.Status = "SKIP"
			default:
				result.Status = "PASS"
			}
		})
		fn(&check{t: t, result: result})
	})
}

func TestMain(m *testing.M) {
	code := m.Run()
	if err := writeReport(filepath.Join(outDir(), "report.md")); err != nil {
		fmt.Fprintf(os.Stderr, "failed to write report: %v\n", err)
	}
	os.Exit(code)
}

func writeReport(path string) error {
	resultsMu.Lock()
	defer resultsMu.Unlock()
	if len(results) == 0 {
		return nil
	}
	counts := map[string]int{}
	var b strings.Builder
	for _, r := range results {
		counts[r.Status]++
	}
	fmt.Fprintf(&b, "# AKS verification report\n\nGenerated at %s\n\n", time.Now().UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "PASS %d / FAIL %d / SKIP %d\n\n", counts["PASS"], counts["FAIL"], counts["SKIP"])
	b.WriteString("| ID | Check | Result | Notes |\n| --- | --- | --- | --- |\n")
	for _, r := range results {
		notes := strings.ReplaceAll(strings.Join(r.Notes, "<br>"), "|", "\\|")
		notes = strings.ReplaceAll(notes, "\n", " ")
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", r.ID, r.Title, r.Status, notes)
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// ---------------------------------------------------------------------------
// Inputs written by the scripts.

// loadShellEnv reads `export KEY='VALUE'` lines (out/env.sh, out/workload-window.sh).
func loadShellEnv(t *testing.T, name string) map[string]string {
	t.Helper()
	f, err := os.Open(filepath.Join(outDir(), name))
	if err != nil {
		t.Skipf("%s not found (run the scripts first): %v", name, err)
	}
	defer f.Close()
	env := map[string]string{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(key, "#") {
			continue
		}
		env[key] = strings.Trim(value, `'"`)
	}
	return env
}

// rows is the JSON array of objects printed by `az monitor log-analytics query -o json`.
type rows []map[string]any

// loadRows reads out/checks/<name>.json. Callers ask only for tables that are enabled,
// so a missing file means collect.sh did not produce it and the check fails.
func loadRows(c *check, name string) rows {
	c.t.Helper()
	path := filepath.Join(outDir(), "checks", name+".json")
	if errText, err := os.ReadFile(path + ".err"); err == nil {
		c.fail("query %s failed: %s", name, firstLine(string(errText), 300))
		c.t.FailNow()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		c.fail("%s not found: collect.sh check did not produce it", path)
		c.t.FailNow()
	}
	var r rows
	if err := json.Unmarshal(data, &r); err != nil {
		c.fail("%s is not a JSON array: %v", path, err)
		c.t.FailNow()
	}
	return r
}

func firstLine(s string, max int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > max {
		s = s[:max] + "..."
	}
	return s
}

// str returns a cell as a string. The CLI prints most cells as strings already.
func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

// num returns a cell as a number, or -1 when it is empty or not a number.
func num(v any) float64 {
	s := str(v)
	if s == "" {
		return -1
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return -1
	}
	return f
}

// truthy accepts true, "true" and "True".
func truthy(v any) bool {
	return strings.EqualFold(str(v), "true")
}

// column returns the set of values of a column.
func (r rows) column(name string) map[string]bool {
	set := map[string]bool{}
	for _, row := range r {
		set[str(row[name])] = true
	}
	return set
}

// sum adds up a numeric column, ignoring empty cells.
func (r rows) sum(name string) float64 {
	total := 0.0
	for _, row := range r {
		if v := num(row[name]); v > 0 {
			total += v
		}
	}
	return total
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// exportPath returns out/export/<name>. Callers ask only for sources that are enabled,
// so a missing file means the export failed and the check fails.
func exportPath(c *check, name string) string {
	c.t.Helper()
	path := filepath.Join(outDir(), "export", name)
	if _, err := os.Stat(path); err != nil {
		c.fail("%s not found: collect.sh export did not produce it", path)
		c.t.FailNow()
	}
	return path
}

// jsonlStats mirrors section 4 of the PR #1 guide.
type jsonlStats struct {
	Lines, ValidJSON, ReadByKHI int
}

func readJSONL(path string) (jsonlStats, error) {
	f, err := os.Open(path)
	if err != nil {
		return jsonlStats{}, err
	}
	defer f.Close()
	var s jsonlStats
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 64*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		s.Lines++
		var ev map[string]any
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		s.ValidJSON++
		verb := str(ev["verb"])
		if str(ev["stage"]) == "ResponseComplete" && str(ev["kind"]) == "Event" && ev["objectRef"] != nil &&
			verb != "get" && verb != "list" && verb != "watch" {
			s.ReadByKHI++
		}
	}
	return s, scanner.Err()
}

// ---------------------------------------------------------------------------
// KHI job mode and result summary.

// khiRun is the outcome of one KHI job-mode run.
type khiRun struct {
	Name     string
	File     string
	Duration time.Duration
	Summary  *khiSummary
	Err      error
	LogTail  string
}

var (
	khiRunsMu sync.Mutex
	khiRuns   = map[string]*khiRun{}
)

// runKHI runs KHI in job mode once per name (results are cached across tests).
func runKHI(c *check, name, inspectionType string, values map[string]any) *khiRun {
	c.t.Helper()
	khiBin := os.Getenv("KHI_BIN")
	if khiBin == "" {
		c.t.Skip("KHI_BIN is not set. scripts/verify.sh builds KHI with PR #2/#3 and sets it.")
	}
	khiRunsMu.Lock()
	defer khiRunsMu.Unlock()
	if run, ok := khiRuns[name]; ok {
		return run
	}
	khiDir := filepath.Join(outDir(), "khi")
	dataDir := filepath.Join(khiDir, "data-"+name)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		c.t.Fatal(err)
	}
	valuesJSON, _ := json.Marshal(values)
	run := &khiRun{Name: name, File: filepath.Join(khiDir, name+".khi")}
	_ = os.Remove(run.File)
	timeout := 20 * time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, khiBin,
		"--job-mode",
		"--no-color",
		"--data-destination-folder="+dataDir,
		"--temporary-folder="+dataDir,
		"--job-inspection-type="+inspectionType,
		"--job-inspection-features=ALL",
		"--job-inspection-values="+string(valuesJSON),
		"--job-export-destination="+run.File,
	)
	logPath := filepath.Join(khiDir, name+".log")
	logFile, err := os.Create(logPath)
	if err != nil {
		c.t.Fatal(err)
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	start := time.Now()
	runErr := cmd.Run()
	run.Duration = time.Since(start)
	logFile.Close()
	logText, _ := os.ReadFile(logPath)
	run.LogTail = errorLines(string(logText))
	if runErr == nil {
		if _, statErr := os.Stat(run.File); statErr != nil {
			runErr = fmt.Errorf("KHI exited without writing %s", run.File)
		}
	}
	if runErr != nil {
		run.Err = fmt.Errorf("KHI job %s failed: %v (log: %s) %s", name, runErr, logPath, run.LogTail)
	} else {
		run.Summary, run.Err = summarizeKHIFile(run.File)
	}
	khiRuns[name] = run
	return run
}

// errorLines picks the ERROR lines of a KHI log.
func errorLines(log string) string {
	var lines []string
	for _, line := range strings.Split(log, "\n") {
		if strings.Contains(line, "ERROR") {
			lines = append(lines, firstLine(line, 400))
		}
	}
	if len(lines) > 5 {
		lines = lines[len(lines)-5:]
	}
	return strings.Join(lines, " / ")
}

// khiResource is one resource timeline: [cluster] > apiVersion > kind > namespace > resource.
type khiResource struct {
	APIVersion, Kind, Namespace, Name string
	Revisions, Events                 int
	Errors                            int
	// States lists every state seen on the timeline, in order (for notes only).
	States []string
	// FinalState is the state of the last revision in the timeline.
	FinalState string
}

// Key identifies a resource independent of the apiVersion spelling.
func (r khiResource) Key() string {
	return r.Kind + "/" + r.Namespace + "/" + r.Name
}

type khiSummary struct {
	Timelines int
	Resources map[string]khiResource
}

// summarizeKHIFile loads a .khi file with the same code the KHI server uses for MCP and
// returns the resource-level timelines.
func summarizeKHIFile(path string) (*khiSummary, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	wb, err := workbench.NewFromReader(ctx, "verify", "verify", f, stat.Size(), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to load %s: %w", path, err)
	}
	includeEmpty := false
	tree, err := wb.SearchTimelines(ctx, workbench.Filter{ExcludeTimelinesWithoutLogs: &includeEmpty}, 32, 1_000_000)
	if err != nil {
		return nil, fmt.Errorf("failed to list timelines of %s: %w", path, err)
	}
	summary := &khiSummary{Timelines: len(tree.Nodes), Resources: map[string]khiResource{}}
	for _, node := range tree.Nodes {
		segments, err := wb.TimelineSegments(node.ID)
		if err != nil || len(segments) != 5 {
			continue
		}
		res := khiResource{
			APIVersion: segments[1].Name,
			Kind:       segments[2].Name,
			Namespace:  segments[3].Name,
			Name:       segments[4].Name,
			Revisions:  node.RevisionCount,
			Events:     node.EventCount,
		}
		for _, sev := range node.SeverityCounts {
			if strings.EqualFold(sev.Severity.GetLabel(), "ERROR") || strings.EqualFold(sev.Severity.GetLabel(), "FATAL") {
				res.Errors += sev.Count
			}
		}
		for _, group := range node.StateSummary.Prefix {
			res.States = append(res.States, group.States...)
		}
		for _, group := range node.StateSummary.Suffix {
			res.States = append(res.States, group.States...)
		}
		res.States = append(res.States, node.StateSummary.OmittedStates...)
		res.FinalState = finalState(node.StateSummary.Prefix, node.StateSummary.Suffix)
		summary.Resources[res.Key()] = res
	}
	return summary, nil
}

// namespaceKeys returns the resource keys in the khi-e2e namespace (and the namespace itself).
func (s *khiSummary) namespaceKeys() map[string]bool {
	keys := map[string]bool{}
	for key, res := range s.Resources {
		if res.Namespace == workloadNamespace || (res.Kind == "namespace" && res.Name == workloadNamespace) {
			keys[key] = true
		}
	}
	return keys
}

// finalState returns the last state of a revision state summary: the end of the suffix
// when the summary was truncated, otherwise the end of the prefix.
func finalState(prefix, suffix []workbench.RevisionStateStep) string {
	steps := prefix
	if len(suffix) > 0 {
		steps = suffix
	}
	if len(steps) == 0 || len(steps[len(steps)-1].States) == 0 {
		return ""
	}
	states := steps[len(steps)-1].States
	return states[len(states)-1]
}
