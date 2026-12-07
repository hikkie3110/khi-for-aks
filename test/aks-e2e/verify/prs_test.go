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

package verify

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

const (
	ossInspectionType      = "oss-kubernetes-from-files"
	ossFileField           = "khi.google.com/oss/form/kube-apiserver-audit-log-files"
	pr2InspectionType      = "azure-aks-log-analytics"
	pr2FieldPrefix         = "khi.google.com/azure/aks/form/"
	pr3InspectionType      = "azure-aks-audit-from-files"
	pr3FileField           = "khi.google.com/azure/aks-audit/form/aks-audit-log-files"
	skippedTooBigSizeValue = "skipped-too-big-size-object"
)

// runOSS runs the OSS upload mode (PR #1) on a JSONL file.
func runOSS(c *check, name, file string) *khiRun {
	c.t.Helper()
	return runKHI(c, name, ossInspectionType, map[string]any{ossFileField: file})
}

// runPR3 runs the AKS file mode (PR #3) on an export file.
func runPR3(c *check, name, file string) *khiRun {
	c.t.Helper()
	return runKHI(c, name, pr3InspectionType, map[string]any{pr3FileField: file})
}

// workloadWindow returns the time range of the last workload.sh run.
func workloadWindow(c *check) (time.Time, time.Time) {
	c.t.Helper()
	window := loadShellEnv(c.t, "workload-window.sh")
	from, err1 := time.Parse(time.RFC3339, window["WORKLOAD_FROM"])
	to, err2 := time.Parse(time.RFC3339, window["WORKLOAD_TO"])
	if err1 != nil || err2 != nil {
		c.fail("invalid workload window in workload-window.sh: %v %v", err1, err2)
		c.t.FailNow()
	}
	return from, to
}

// runPR2 runs the Log Analytics mode (PR #2) over the workload window with margins.
func runPR2(c *check, table string) *khiRun {
	c.t.Helper()
	from, to := workloadWindow(c)
	return runPR2Range(c, "pr2-"+strings.ReplaceAll(table, ":", "-"), table, from.Add(-5*time.Minute), to.Add(15*time.Minute))
}

// runPR2Range runs the Log Analytics mode (PR #2) with the given end time and a duration covering start.
func runPR2Range(c *check, name, table string, start, end time.Time) *khiRun {
	c.t.Helper()
	if os.Getenv("AKS_E2E_SKIP_PR2") != "" {
		c.t.Skip("AKS_E2E_SKIP_PR2 is set")
	}
	env := loadShellEnv(c.t, "env.sh")
	duration := end.Sub(start).Truncate(time.Minute) + time.Minute
	workspace := env["WS_RS_GUID"]
	if strings.HasPrefix(table, "AzureDiagnostics") {
		workspace = env["WS_DIAG_GUID"]
	}
	return runKHI(c, name, pr2InspectionType, map[string]any{
		pr2FieldPrefix + "workspace-id": workspace,
		pr2FieldPrefix + "cluster-name": env["AKS"],
		pr2FieldPrefix + "source-table": table,
		pr2FieldPrefix + "end-time":     end.Format(time.RFC3339),
		pr2FieldPrefix + "duration":     duration.String(),
	})
}

func kubeAuditEnabled(t *testing.T) bool {
	return loadShellEnv(t, "env.sh")["ENABLE_KUBE_AUDIT"] == "true"
}

// ---------------------------------------------------------------------------
// PR #1: OSS upload mode with files made by the guide.

func TestPR1(t *testing.T) {
	routes := map[string]string{"A": "pr1-route-a.jsonl", "B": "pr1-route-b.clean.jsonl", "C": "pr1-route-c.jsonl"}
	stats := map[string]jsonlStats{}

	runCheck(t, "1-1", "route A query works", func(c *check) {
		s, err := readJSONL(exportPath(c, routes["A"]))
		if err != nil {
			c.fail("%v", err)
			return
		}
		stats["A"] = s
		c.note("lines=%d valid=%d readByKHI=%d", s.Lines, s.ValidJSON, s.ReadByKHI)
		if s.ReadByKHI == 0 {
			c.fail("no line can be read by the OSS mode")
		}
	})

	runCheck(t, "1-2", "CLI output shape of dynamic columns (observation)", func(c *check) {
		data, err := os.ReadFile(exportPath(c, "pr1-route-a.raw.json"))
		if err != nil {
			c.fail("%v", err)
			return
		}
		var r rows
		if err := json.Unmarshal(data, &r); err != nil || len(r) == 0 {
			c.fail("cannot read rows: %v", err)
			return
		}
		_, isString := r[0]["line"].(string)
		c.note("bag_pack column is returned as a JSON string: %v (the guide handles both)", isString)
	})

	runCheck(t, "1-3", "route B (AzureDiagnostics.log_s)", func(c *check) {
		raw, err := readJSONL(exportPath(c, "pr1-route-b.jsonl"))
		if err != nil {
			c.fail("%v", err)
			return
		}
		clean, err := readJSONL(exportPath(c, routes["B"]))
		if err != nil {
			c.fail("%v", err)
			return
		}
		stats["B"] = clean
		c.note("lines=%d, broken JSON lines=%d, readByKHI=%d", raw.Lines, raw.Lines-raw.ValidJSON, clean.ReadByKHI)
		if raw.ValidJSON != raw.Lines {
			c.fail("%d log_s lines are not valid JSON (cut off?); the guide's cleaning step drops these events", raw.Lines-raw.ValidJSON)
		}
		if clean.ReadByKHI == 0 {
			c.fail("no line can be read by the OSS mode")
		}
	})

	runCheck(t, "1-4", "route C (storage blobs)", func(c *check) {
		blobDir := filepath.Join(outDir(), "export", "blobs", "insights-logs-kube-audit-admin")
		var blobs []string
		_ = filepath.Walk(blobDir, func(path string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				blobs = append(blobs, path)
			}
			return nil
		})
		if len(blobs) == 0 {
			c.fail("no blobs under %s", blobDir)
			return
		}
		pathRE := regexp.MustCompile(`(?i)resourceId=/SUBSCRIPTIONS/[^/]+/RESOURCEGROUPS/[^/]+/PROVIDERS/MICROSOFT\.CONTAINERSERVICE/MANAGEDCLUSTERS/[^/]+/y=\d{4}/m=\d{2}/d=\d{2}/h=\d{2}/m=00/PT1H\.json$`)
		rel, _ := filepath.Rel(blobDir, blobs[0])
		c.note("%d blobs, e.g. %s", len(blobs), rel)
		if !pathRE.MatchString(filepath.ToSlash(rel)) {
			c.fail("blob path differs from the guide: %s", rel)
		}
		f, err := os.Open(blobs[0])
		if err != nil {
			c.fail("%v", err)
			return
		}
		defer f.Close()
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 1024*1024), 64*1024*1024)
		if scanner.Scan() {
			var record map[string]any
			if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
				c.fail("first line of the blob is not one JSON record (JSON Lines assumed): %v", err)
			} else {
				_, hasRecords := record["records"]
				props, _ := record["properties"].(map[string]any)
				_, logIsString := props["log"].(string)
				c.note("top-level keys: %v; properties.log is a string: %v; records array: %v", mapKeys(record), logIsString, hasRecords)
				if hasRecords || !logIsString {
					c.fail("blob record shape differs from the guide (properties.log string per line)")
				}
			}
		}
		s, err := readJSONL(exportPath(c, routes["C"]))
		if err != nil {
			c.fail("%v", err)
			return
		}
		stats["C"] = s
		c.note("route C readByKHI=%d", s.ReadByKHI)
		if s.ReadByKHI == 0 {
			c.fail("no line can be read by the OSS mode")
		}
	})

	for _, route := range []string{"A", "B", "C"} {
		runCheck(t, "1-5", "KHI OSS mode shows route "+route, func(c *check) {
			assertKHIShowsWorkload(c, runOSS(c, "pr1-route-"+strings.ToLower(route), exportPath(c, routes[route])))
		})
	}

	runCheck(t, "1-6", "routes A/B/C give the same events", func(c *check) {
		if len(stats) < 2 {
			c.t.Skip("fewer than two routes available")
		}
		var counts []string
		minC, maxC := math.MaxInt, 0
		for _, r := range []string{"A", "B", "C"} {
			if s, ok := stats[r]; ok {
				counts = append(counts, fmt.Sprintf("%s=%d", r, s.ReadByKHI))
				minC = min(minC, s.ReadByKHI)
				maxC = max(maxC, s.ReadByKHI)
			}
		}
		c.note("readByKHI %s", strings.Join(counts, " "))
		if maxC > 0 && float64(maxC-minC)/float64(maxC) > 0.02 {
			c.fail("event counts differ by more than 2%%")
		}
	})
}

func mapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ---------------------------------------------------------------------------
// PR #2: Log Analytics mode.

func TestPR2(t *testing.T) {
	kubeAudit := kubeAuditEnabled(t)
	tables := []string{"AKSAuditAdmin", "AzureDiagnostics:kube-audit-admin"}
	if kubeAudit {
		tables = append(tables, "AKSAudit", "AzureDiagnostics:kube-audit")
	}

	for _, table := range tables {
		runCheck(t, "2-1", "PR #2 KQL works on "+table, func(c *check) {
			file := "pr2-query-" + table
			if strings.HasPrefix(table, "AzureDiagnostics:") {
				file = "pr2-query-AzureDiagnostics-" + strings.TrimPrefix(table, "AzureDiagnostics:")
			}
			r := loadRows(c, file)
			parsed := 0
			for _, row := range r {
				var ev map[string]any
				if json.Unmarshal([]byte(str(row["AuditLog"])), &ev) == nil && str(ev["auditID"]) != "" {
					parsed++
				}
			}
			c.note("%d rows, %d parse as audit events", len(r), parsed)
			if len(r) == 0 {
				c.fail("no rows")
			} else if parsed != len(r) {
				c.fail("%d rows are not audit event JSON", len(r)-parsed)
			}
		})
	}

	runCheck(t, "2-2", "_ResourceId filters match", func(c *check) {
		for _, name := range []string{"resourceid-AKSAuditAdmin", "diag-categories"} {
			for _, row := range loadRows(c, name) {
				c.note("%s: %s events=%s", name, str(row["_ResourceId"]), str(row["events"]))
				if !truthy(row["pr2SuffixMatch"]) {
					c.fail("PR #2 suffix filter does not match %s", str(row["_ResourceId"]))
				}
				if v, ok := row["pr1FullIdMatch"]; ok && !truthy(v) {
					c.fail("PR #1 full ID filter does not match %s", str(row["_ResourceId"]))
				}
			}
		}
	})

	runCheck(t, "2-3", "AzureDiagnostics Category values are lowercase", func(c *check) {
		cats := loadRows(c, "diag-categories").column("Category")
		c.note("categories: %v", sortedKeys(cats))
		if !cats["kube-audit-admin"] {
			c.fail("no Category exactly equal to kube-audit-admin")
		}
		if kubeAudit && !cats["kube-audit"] {
			c.fail("no Category exactly equal to kube-audit")
		}
	})

	runCheck(t, "2-4", "authentication with az login", func(c *check) {
		run := runPR2(c, "AKSAuditAdmin")
		if run.Err != nil {
			msg := run.Err.Error()
			if strings.Contains(msg, "DefaultAzureCredential") || strings.Contains(strings.ToLower(msg), "authenticat") || strings.Contains(msg, "AuthorizationFailed") || strings.Contains(msg, "403") {
				c.fail("authentication/authorization failed: %v", run.Err)
				return
			}
			c.note("the run failed for another reason (see 2-5): %v", run.Err)
			return
		}
		c.note("query succeeded with the az login credential")
	})

	runs := map[string]*khiRun{}
	for _, table := range tables {
		runCheck(t, "2-5", "KHI Log Analytics mode shows "+table, func(c *check) {
			run := runPR2(c, table)
			runs[table] = run
			assertKHIShowsWorkload(c, run)
		})
	}

	runCheck(t, "2-6", "end of the time range is not dropped", func(c *check) {
		if !workloadRanCleanup() {
			c.t.Skip("the last workload run skipped cleanup (--keep)")
		}
		cleanupEnd, ok := cleanupPhaseEnd()
		if !ok {
			c.fail("cannot find the end of the cleanup phase in workload-timeline.tsv")
			return
		}
		from, _ := workloadWindow(c)
		// End the query right after cleanup, as a user looking at "what just happened" would.
		end := cleanupEnd.Add(30 * time.Second)
		run := runPR2Range(c, "pr2-AKSAuditAdmin-ends-at-cleanup", "AKSAuditAdmin", from.Add(-5*time.Minute), end)
		if run.Err != nil {
			c.fail("%v", run.Err)
			return
		}
		c.note("query end time %s (cleanup phase ended %s)", end.Format(time.RFC3339), cleanupEnd.Format(time.RFC3339))
		for _, key := range []string{"deployment/khi-e2e/web", "namespace/cluster-scope/" + workloadNamespace} {
			res, found := run.Summary.Resources[key]
			if !found {
				c.fail("%s is missing from the run that ends right after cleanup", key)
				continue
			}
			accepted := []string{stateDeleted}
			if strings.HasPrefix(key, "namespace/") {
				accepted = append(accepted, stateBeingDeleted)
			}
			if !containsExact(accepted, res.FinalState) {
				c.fail("%s ends in %q, want %v: deletions near the end time are dropped", key, res.FinalState, accepted)
			}
		}
	})

	runCheck(t, "2-7", "same result as PR #1 route A", func(c *check) {
		run := runs["AKSAuditAdmin"]
		if run == nil {
			c.t.Skip("PR #2 AKSAuditAdmin run is not available")
		}
		pr1 := runOSS(c, "pr1-route-a", exportPath(c, "pr1-route-a.jsonl"))
		if run.Err != nil || pr1.Err != nil {
			c.t.Skip("one of the KHI runs failed (see 1-5 / 2-5)")
		}
		assertSameResources(c, pr1, run)
	})

	runCheck(t, "2-8", "partial results and window splitting", func(c *check) {
		c.t.Skip("optional and manual: run AKSAudit with a 24h duration and look for 'splitting the query window' in the KHI log")
	})
}

// ---------------------------------------------------------------------------
// PR #3: AKS export file mode.

func TestPR3(t *testing.T) {
	kubeAudit := kubeAuditEnabled(t)
	runs := map[string]*khiRun{}
	try := func(id, title, name, file string) {
		runCheck(t, id, title, func(c *check) {
			run := runPR3(c, name, exportPath(c, file))
			runs[name] = run
			assertKHIShowsWorkload(c, run)
		})
	}

	try("3-1", "reads CLI rows of AKSAuditAdmin", "pr3-aksauditadmin-cli", "pr3-AKSAuditAdmin-cli.json")
	if kubeAudit {
		try("3-1", "reads CLI rows of AKSAudit", "pr3-aksaudit-cli", "pr3-AKSAudit-cli.json")
	}
	try("3-2", "reads query REST API output", "pr3-aksauditadmin-rest", "pr3-AKSAuditAdmin-rest.json")
	try("3-3", "reads AzureDiagnostics rows", "pr3-azurediagnostics-cli", "pr3-AzureDiagnostics-cli.json")
	try("3-4", "reads concatenated storage blobs", "pr3-blobs", "pr3-blobs-kube-audit-admin.json")

	runCheck(t, "3-4", "reads one storage blob as is", func(c *check) {
		blobDir := filepath.Join(outDir(), "export", "blobs", "insights-logs-kube-audit-admin")
		var largest string
		var size int64
		_ = filepath.Walk(blobDir, func(path string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() && info.Size() > size {
				largest, size = path, info.Size()
			}
			return nil
		})
		if largest == "" {
			c.fail("no blob downloaded under %s", blobDir)
			return
		}
		run := runPR3(c, "pr3-single-blob", largest)
		if run.Err != nil {
			c.fail("%v", run.Err)
			return
		}
		c.note("%s: %d resources", filepath.Base(filepath.Dir(largest)), len(run.Summary.Resources))
		if len(run.Summary.Resources) == 0 {
			c.fail("no resource timelines")
		}
	})

	runCheck(t, "3-5", "portal export", func(c *check) {
		c.t.Skip("manual: check which formats the portal Logs > Export offers (CHECKLIST.md 3-5)")
	})

	runCheck(t, "3-6", "rows with skipped-too-big-size-object", func(c *check) {
		run := runs["pr3-aksauditadmin-cli"]
		if run == nil || run.Err != nil {
			c.t.Skip("PR #3 CLI run is not available")
		}
		skipped := map[string]bool{}
		for _, row := range loadRows(c, "too-big-AKSAuditAdmin") {
			if truthy(row["requestSkipped"]) || truthy(row["responseSkipped"]) {
				if m := regexp.MustCompile(`/configmaps/(big-\d+)`).FindStringSubmatch(str(row["RequestUri"])); m != nil {
					skipped["configmap/"+workloadNamespace+"/"+m[1]] = true
				}
			}
		}
		if len(skipped) == 0 {
			c.note("no %s value in the window; nothing to check", skippedTooBigSizeValue)
		}
		for key := range skipped {
			res, ok := run.Summary.Resources[key]
			if !ok {
				c.fail("%s (body skipped by AKS) is missing in KHI", key)
				continue
			}
			c.note("%s: %d revisions, states %v", key, res.Revisions, res.States)
		}
	})

	runCheck(t, "3-7", "all formats give the same resources", func(c *check) {
		base := runs["pr3-aksauditadmin-cli"]
		if base == nil {
			c.t.Skip("PR #3 CLI run is not available")
		}
		for _, other := range []string{"pr3-aksauditadmin-rest", "pr3-azurediagnostics-cli", "pr3-blobs"} {
			if run := runs[other]; run != nil {
				assertSameResources(c, base, run)
			}
		}
	})

	runCheck(t, "3-8", "large file (observation)", func(c *check) {
		if !kubeAudit {
			c.t.Skip("kube-audit is disabled")
		}
		run := runs["pr3-aksaudit-cli"]
		if run == nil {
			c.t.Skip("PR #3 AKSAudit run is not available")
		}
		info, err := os.Stat(exportPath(c, "pr3-AKSAudit-cli.json"))
		if err == nil {
			c.note("pr3-AKSAudit-cli.json: %.1f MB, KHI took %s", float64(info.Size())/1024/1024, run.Duration.Round(time.Second))
		}
	})
}

// cleanupPhaseEnd returns the end time of the cleanup phase of the last workload run.
func cleanupPhaseEnd() (time.Time, bool) {
	data, err := os.ReadFile(filepath.Join(outDir(), "workload-timeline.tsv"))
	if err != nil {
		return time.Time{}, false
	}
	var end time.Time
	found := false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "# workload run started") {
			found = false
		}
		fields := strings.Split(line, "\t")
		if len(fields) > 3 && fields[3] == "cleanup" {
			if t, err := time.Parse(time.RFC3339, fields[2]); err == nil {
				end, found = t, true
			}
		}
	}
	return end, found
}
