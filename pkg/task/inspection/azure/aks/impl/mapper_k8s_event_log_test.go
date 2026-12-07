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

package azureaks_impl

import (
	"context"
	"testing"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/patternfinder"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	ossk8s "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/oss/k8s"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testchangeset"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testlog"
)

const testPodUID = "a1b2c3d4-e5f6-7890-abcd-ef0123456789"

// TestProcessAKSEventLog verifies log metadata and UID substitution in the summary.
func TestProcessAKSEventLog(t *testing.T) {
	timestamp := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	testCases := []struct {
		name        string
		event       ossk8s.OSSK8sEventFieldSet
		wantSummary string
	}{
		// Event without UID keeps the message as is.
		{
			name:        "without UID",
			event:       ossk8s.OSSK8sEventFieldSet{Reason: "Scheduled", Message: "Successfully assigned default/p to node-1"},
			wantSummary: "【Scheduled】Successfully assigned default/p to node-1",
		},
		// Event with a known UID replaces it with a readable resource name.
		{
			name:        "with UID",
			event:       ossk8s.OSSK8sEventFieldSet{Reason: "SuccessfulCreate", Message: "Created pod (UID: " + testPodUID + ")"},
			wantSummary: "【SuccessfulCreate】Created pod (UID: 【my-pod (Namespace: default, APIVersion: core/v1, Kind: pod)】)",
		},
		// Event with an empty message has only the reason.
		{
			name:        "empty message",
			event:       ossk8s.OSSK8sEventFieldSet{Reason: "Scheduled"},
			wantSummary: "【Scheduled】",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cs, err := processAKSEventLog(testlog.NewMockLog(timestamp, tc.event), newTestPodFinder())

			if err != nil {
				t.Fatalf("processAKSEventLog() returned unexpected error: %v", err)
			}
			testchangeset.AssertLog(t, cs).
				HasTimestamp(timestamp).
				HasSeverity(inspectioncore.SeverityUnknown).
				HasLogType(k8saudit.LogTypeEvent).
				HasSummary(tc.wantSummary)
		})
	}
}

// TestMapAKSEventLog verifies events are staged on the involved resource and on resources referenced by UID.
func TestMapAKSEventLog(t *testing.T) {
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	deployment := ossk8s.OSSK8sEventFieldSet{APIVersion: "apps/v1", ResourceKind: "deployment", Namespace: "default", Resource: "d"}
	testCases := []struct {
		name           string
		message        string
		finder         patternfinder.PatternFinder[*k8saudit.ResourceIdentity]
		wantPodEvent   bool
		wantEventCount int
	}{
		// Message without UID stages only the involved resource.
		{
			name:           "involved resource only",
			message:        "Scaled up",
			finder:         newTestPodFinder(),
			wantEventCount: 1,
		},
		// Message with a known UID also stages the referenced resource.
		{
			name:           "UID referenced resource",
			message:        "Created pod " + testPodUID,
			finder:         newTestPodFinder(),
			wantPodEvent:   true,
			wantEventCount: 2,
		},
		// A nil finder skips UID lookup.
		{
			name:           "nil finder",
			message:        "Created pod " + testPodUID,
			wantEventCount: 1,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
			event := deployment
			event.Message = tc.message

			cs, err := mapAKSEventLog(ctx, testlog.NewMockLog(event), tc.finder)

			if err != nil {
				t.Fatalf("mapAKSEventLog() returned unexpected error: %v", err)
			}
			asserter := testchangeset.AssertTimeline(t, cs).
				HasEvent(k8saudit.MustResourceTimeline(ctx, "cluster", deployment.ResourceIdentity())).
				HasEventCount(tc.wantEventCount)
			if tc.wantPodEvent {
				asserter.HasEvent(podTimeline(ctx))
			}
		})
	}
}

func newTestPodFinder() patternfinder.PatternFinder[*k8saudit.ResourceIdentity] {
	finder := patternfinder.NewNaivePatternFinder[*k8saudit.ResourceIdentity]()
	_ = finder.AddPattern(testPodUID, &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "pod", Namespace: "default", Name: "my-pod"})
	return finder
}

func podTimeline(ctx context.Context) *khifilev6.TimelinePath {
	return k8saudit.MustResourceTimeline(ctx, "cluster", &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "pod", Namespace: "default", Name: "my-pod"})
}
