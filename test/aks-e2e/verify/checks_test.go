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
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const workloadNamespace = "khi-e2e"

// expectedResource is a resource that workload.sh creates and that every mode should show.
type expectedResource struct {
	Key          string // kind/namespace/name as in khiResource.Key
	MinRevisions int
	Deleted      bool // the cleanup phase deletes it (checked only when the workload ran cleanup)
	Errors       bool // at least one ERROR log is expected on it
	// FinalStates are the accepted states of the last revision when Deleted is set.
	// Empty means exactly stateDeleted.
	FinalStates []string
}

const (
	stateDeleted      = "Resource is deleted"
	stateBeingDeleted = "Resource is being deleted"
)

var expectedResources = []expectedResource{
	{Key: "deployment/khi-e2e/web", MinRevisions: 6, Deleted: true},
	{Key: "configmap/khi-e2e/web-config", MinRevisions: 2},
	{Key: "service/khi-e2e/web", MinRevisions: 1},
	{Key: "job/khi-e2e/hello", MinRevisions: 1},
	{Key: "secret/khi-e2e/app-secret", MinRevisions: 1},
	{Key: "widget/khi-e2e/sample", MinRevisions: 2, Deleted: true},
	{Key: "deployment/khi-e2e/bad-image", MinRevisions: 1, Deleted: true},
	{Key: "pod/khi-e2e/crashloop", MinRevisions: 1, Deleted: true},
	{Key: "configmap/khi-e2e/big-520000", MinRevisions: 1},
	{Key: "configmap/khi-e2e/forbidden-cm", MinRevisions: 1, Errors: true},
	// The namespace controller removes the namespace after finalization, which may leave
	// no audit event of the final removal, so "being deleted" is also accepted.
	{Key: "namespace/cluster-scope/khi-e2e", MinRevisions: 1, Deleted: true, FinalStates: []string{stateDeleted, stateBeingDeleted}},
}

// workloadRanCleanup reports whether the last workload.sh run included the cleanup phase.
func workloadRanCleanup() bool {
	data, err := os.ReadFile(filepath.Join(outDir(), "workload-timeline.tsv"))
	if err != nil {
		return false
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	start := 0
	for i, line := range lines {
		if strings.HasPrefix(line, "# workload run started") {
			start = i
		}
	}
	for _, line := range lines[start:] {
		if fields := strings.Split(line, "\t"); len(fields) > 3 && fields[3] == "cleanup" {
			return true
		}
	}
	return false
}

// assertKHIShowsWorkload checks that a KHI result contains what workload.sh did.
func assertKHIShowsWorkload(c *check, run *khiRun) {
	c.t.Helper()
	if run.Err != nil {
		c.fail("%v", run.Err)
		return
	}
	s := run.Summary
	c.note("%s: %d timelines, %d resources, %d in %s, took %s", run.Name, s.Timelines, len(s.Resources), len(s.namespaceKeys()), workloadNamespace, run.Duration.Round(time.Second))
	cleanup := workloadRanCleanup()
	for _, want := range expectedResources {
		got, ok := s.Resources[want.Key]
		if !ok {
			c.fail("%s is missing", want.Key)
			continue
		}
		if got.Revisions < want.MinRevisions {
			c.fail("%s has %d revisions, want >= %d", want.Key, got.Revisions, want.MinRevisions)
		}
		if want.Errors && got.Errors == 0 {
			c.fail("%s has no ERROR log (the 403 response should be one)", want.Key)
		}
		if want.Deleted && cleanup && !endsDeleted(got, want.FinalStates) {
			c.fail("%s ends in %q, want %v (states: %v)", want.Key, got.FinalState, acceptedFinalStates(want.FinalStates), got.States)
		}
	}
	if web, ok := s.Resources["deployment/khi-e2e/web"]; ok {
		c.note("deployment/web: %d revisions, states %v, final %q", web.Revisions, web.States, web.FinalState)
	}
	// Wrong key names inside ObjectRef end up as "unknown" names or everything under cluster-scope.
	var unknown []string
	for key, res := range s.Resources {
		if res.Name == "unknown" || res.Kind == "unknown" || res.Namespace == "unknown" {
			unknown = append(unknown, key)
		}
		if res.Namespace == "cluster-scope" && res.Kind != "namespace" && res.Kind != "node" &&
			res.Kind != "customresourcedefinition" && strings.HasPrefix(res.Name, "web") {
			c.fail("%s is shown as cluster-scoped; objectRef.namespace was probably not read", key)
		}
	}
	if len(unknown) > 0 {
		c.fail("resources with an unknown kind/namespace/name: %v", unknown)
	}
}

func acceptedFinalStates(states []string) []string {
	if len(states) == 0 {
		return []string{stateDeleted}
	}
	return states
}

// endsDeleted reports whether the last revision of the resource is one of the accepted states.
func endsDeleted(res khiResource, accepted []string) bool {
	return containsExact(acceptedFinalStates(accepted), res.FinalState)
}

// assertSameResources compares the khi-e2e resources and revision counts of two KHI results.
func assertSameResources(c *check, a, b *khiRun) {
	c.t.Helper()
	if a.Err != nil || b.Err != nil {
		c.note("cannot compare %s with %s: one of the KHI runs failed (see its own check)", a.Name, b.Name)
		return
	}
	ak, bk := a.Summary.namespaceKeys(), b.Summary.namespaceKeys()
	var onlyA, onlyB, revDiff []string
	for k := range ak {
		if !bk[k] {
			onlyA = append(onlyA, k)
		} else if ra, rb := a.Summary.Resources[k].Revisions, b.Summary.Resources[k].Revisions; ra != rb {
			revDiff = append(revDiff, fmt.Sprintf("%s(%d vs %d)", k, ra, rb))
		}
	}
	for k := range bk {
		if !ak[k] {
			onlyB = append(onlyB, k)
		}
	}
	c.note("%s vs %s: %d / %d resources", a.Name, b.Name, len(ak), len(bk))
	if len(onlyA) > 0 {
		c.fail("only in %s: %v", a.Name, onlyA)
	}
	if len(onlyB) > 0 {
		c.fail("only in %s: %v", b.Name, onlyB)
	}
	if len(revDiff) > 0 {
		c.fail("revision counts differ: %v", revDiff)
	}
}

// ---------------------------------------------------------------------------
// Common checks (C-*)

func TestCommon(t *testing.T) {
	env := loadShellEnv(t, "env.sh")
	kubeAudit := env["ENABLE_KUBE_AUDIT"] == "true"

	runCheck(t, "C-1", "diagnostic settings", func(c *check) {
		data, err := os.ReadFile(filepath.Join(outDir(), "diagnostic-settings.json"))
		if err != nil {
			c.fail("diagnostic-settings.json not found (written by up.sh): %v", err)
			return
		}
		var settings []struct {
			Name            string   `json:"name"`
			Workspace       string   `json:"workspace"`
			Storage         string   `json:"storage"`
			DestinationType *string  `json:"destinationType"`
			Logs            []string `json:"logs"`
		}
		if err := json.Unmarshal(data, &settings); err != nil {
			c.fail("cannot parse diagnostic-settings.json: %v", err)
			return
		}
		wantLogs := []string{"kube-audit-admin"}
		if kubeAudit {
			wantLogs = append(wantLogs, "kube-audit")
		}
		var foundRS, foundDiag bool
		for _, s := range settings {
			dest := ""
			if s.DestinationType != nil {
				dest = *s.DestinationType
			}
			c.note("%s: workspace=%s storage=%s destinationType=%q logs=%v", s.Name, filepath.Base(s.Workspace), filepath.Base(s.Storage), dest, s.Logs)
			for _, l := range wantLogs {
				if !containsExact(s.Logs, l) {
					c.fail("%s does not send %s", s.Name, l)
				}
			}
			switch {
			case strings.EqualFold(dest, "Dedicated") && strings.EqualFold(s.Workspace, env["WS_RS_ID"]):
				foundRS = true
			case dest == "" && strings.EqualFold(s.Workspace, env["WS_DIAG_ID"]) && s.Storage != "":
				foundDiag = true
			}
		}
		if !foundRS {
			c.fail("no resource-specific (Dedicated) setting to %s", env["WS_RS"])
		}
		if !foundDiag {
			c.fail("no AzureDiagnostics setting to %s with a storage account", env["WS_DIAG"])
		}
	})

	runCheck(t, "C-2", "tables and blob containers exist", func(c *check) {
		for _, name := range []string{"stage-time-AKSAuditAdmin", "diag-log-s-health"} {
			if r := loadRows(c, name); len(r) == 0 {
				c.fail("%s returned no rows: no logs in the window", name)
			}
		}
		if kubeAudit {
			if r := loadRows(c, "stage-time-AKSAudit"); len(r) == 0 {
				c.fail("AKSAudit has no rows in the window")
			}
		}
		containers := []string{"insights-logs-kube-audit-admin"}
		if kubeAudit {
			containers = append(containers, "insights-logs-kube-audit")
		}
		for _, container := range containers {
			matches, _ := filepath.Glob(filepath.Join(outDir(), "export", "blobs", container, "*"))
			if len(matches) == 0 {
				c.fail("no blobs downloaded from %s", container)
			}
		}
	})

	runCheck(t, "C-3", "ingestion delay (observation)", func(c *check) {
		r := loadRows(c, "stage-time-AKSAuditAdmin")
		maxLag, sumAvg, n := 0.0, 0.0, 0.0
		for _, row := range r {
			maxLag = math.Max(maxLag, num(row["maxIngestLagSec"]))
			if v := num(row["avgIngestLagSec"]); v >= 0 {
				sumAvg += v
				n++
			}
		}
		if n > 0 {
			c.note("ingestion delay: avg %.0fs, max %.0fs", sumAvg/n, maxLag)
		}
		if maxLag > 3600 {
			c.fail("max ingestion delay %.0fs is over an hour", maxLag)
		}
	})

	runCheck(t, "C-4", "ingested volume (observation)", func(c *check) {
		for _, ws := range []string{"usage-rs", "usage-diag"} {
			for _, row := range loadRows(c, ws) {
				c.note("%s %s: %s MB in the last day", ws, str(row["DataType"]), str(row["MB"]))
			}
		}
	})

	runCheck(t, "C-5", "kube-audit-admin has no get/list", func(c *check) {
		verbs := loadRows(c, "verbs-AKSAuditAdmin").column("Verb")
		c.note("verbs: %v", sortedKeys(verbs))
		for _, v := range []string{"get", "list"} {
			if verbs[v] {
				c.fail("AKSAuditAdmin contains verb %q", v)
			}
		}
		c.note("watch present: %v", verbs["watch"])
	})

	requiredColumns := []string{"AuditId", "Level", "Stage", "RequestUri", "Verb", "User", "ImpersonatedUser", "SourceIps",
		"UserAgent", "ObjectRef", "ResponseStatus", "RequestObject", "ResponseObject", "RequestReceivedTime",
		"StageReceivedTime", "Annotations", "_ResourceId", "TimeGenerated"}
	for _, table := range []string{"AKSAuditAdmin", "AKSAudit"} {
		runCheck(t, "C-6", "columns of "+table, func(c *check) {
			if table == "AKSAudit" && !kubeAudit {
				c.t.Skip("kube-audit is disabled")
			}
			r := loadRows(c, "schema-"+table)
			types := map[string]string{}
			for _, row := range r {
				types[str(row["ColumnName"])] = str(row["ColumnType"])
			}
			for _, col := range requiredColumns {
				if _, ok := types[col]; !ok {
					c.fail("column %s is missing", col)
				}
			}
			c.note("types: ObjectRef=%s User=%s RequestObject=%s StageReceivedTime=%s", types["ObjectRef"], types["User"], types["RequestObject"], types["StageReceivedTime"])
			if t := types["StageReceivedTime"]; t != "" && t != "datetime" {
				c.fail("StageReceivedTime is %s, want datetime", t)
			}
		})
	}

	runCheck(t, "C-7", "camelCase keys inside dynamic columns", func(c *check) {
		r := loadRows(c, "dynamic-keys-AKSAuditAdmin")
		keys := map[string]map[string]bool{}
		for _, row := range r {
			col := str(row["col"])
			if keys[col] == nil {
				keys[col] = map[string]bool{}
			}
			keys[col][str(row["k"])] = true
		}
		want := map[string][]string{
			"ObjectRef":      {"resource", "namespace", "name", "apiVersion"},
			"User":           {"username"},
			"ResponseStatus": {"code"},
		}
		for col, ks := range want {
			c.note("%s keys: %v", col, sortedKeys(keys[col]))
			for _, k := range ks {
				if !keys[col][k] {
					c.fail("%s has no key %q", col, k)
				}
			}
		}
		if !keys["ObjectRef"]["apiGroup"] {
			c.note("ObjectRef never has apiGroup (unexpected: deployments are in group apps)")
		}
	})

	runCheck(t, "C-8", "StageReceivedTime equals stageTimestamp", func(c *check) {
		for _, row := range loadRows(c, "stage-time-AKSAuditAdmin") {
			if n := num(row["nullStageReceivedTime"]); n > 0 {
				c.fail("%v rows with empty StageReceivedTime (stage %s)", n, str(row["Stage"]))
			}
		}
		r := loadRows(c, "rs-vs-diag")
		if len(r) == 0 {
			c.fail("rs-vs-diag returned nothing")
			return
		}
		row := r[0]
		c.note("joined %s events", str(row["both"]))
		for _, col := range []string{"stageTimeMismatch", "requestTimeMismatch"} {
			if num(row[col]) != 0 {
				c.fail("%s = %s (see checks/rs-vs-diag-samples.json)", col, str(row[col]))
			}
		}
	})

	runCheck(t, "C-9", "resource-specific and AzureDiagnostics hold the same events", func(c *check) {
		r := loadRows(c, "rs-vs-diag")
		if len(r) == 0 {
			c.fail("rs-vs-diag returned nothing")
			return
		}
		row := r[0]
		both, onlyRS, onlyDiag := num(row["both"]), num(row["onlyResourceSpecific"]), num(row["onlyAzureDiagnostics"])
		c.note("both=%v onlyResourceSpecific=%v onlyAzureDiagnostics=%v", both, onlyRS, onlyDiag)
		if both <= 0 {
			c.fail("no event matched by auditID between the two workspaces")
		} else if (onlyRS+onlyDiag)/both > 0.02 {
			c.fail("more than 2%% of events exist in only one mode")
		}
		for _, col := range []string{"objectRefMismatch", "userMismatch", "statusCodeMismatch"} {
			if num(row[col]) != 0 {
				c.fail("%s = %s", col, str(row[col]))
			}
		}
	})

	runCheck(t, "C-10", "Stage values", func(c *check) {
		stages := loadRows(c, "stage-time-AKSAuditAdmin").column("Stage")
		c.note("stages: %v", sortedKeys(stages))
		if !stages["ResponseComplete"] {
			c.fail("no ResponseComplete stage")
		}
	})

	runCheck(t, "C-11", "large objects (observation)", func(c *check) {
		re := regexp.MustCompile(`/configmaps/(big-\d+)`)
		skipped := map[string]bool{}
		for _, row := range loadRows(c, "too-big-AKSAuditAdmin") {
			m := re.FindStringSubmatch(str(row["RequestUri"]))
			name := "(other)"
			if m != nil {
				name = m[1]
			}
			if truthy(row["requestSkipped"]) || truthy(row["responseSkipped"]) {
				skipped[name] = true
			}
		}
		c.note("skipped-too-big-size-object in AKSAuditAdmin for: %v", sortedKeys(skipped))
		for _, row := range loadRows(c, "diag-log-s-health") {
			c.note("AzureDiagnostics %s: events=%s broken=%s maxLen=%s skippedMarker=%s", str(row["Category"]), str(row["events"]), str(row["broken"]), str(row["maxLen"]), str(row["skippedTooBig"]))
		}
	})

	runCheck(t, "C-12", "secret audit level (observation)", func(c *check) {
		levels := map[string]bool{}
		for _, row := range loadRows(c, "workload-AKSAuditAdmin") {
			if str(row["resource"]) == "secrets" {
				levels[str(row["Level"])] = true
				c.note("secrets %s code=%s level=%s events=%s", str(row["Verb"]), str(row["code"]), str(row["Level"]), str(row["events"]))
			}
		}
		if len(levels) == 0 {
			c.fail("no audit event for secrets in %s", workloadNamespace)
		}
	})
}

func containsExact(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
