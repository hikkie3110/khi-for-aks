// Copyright 2025 Google LLC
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

package aksaudit_impl

import (
	"io"
	"strings"
	"testing"

	"github.com/GoogleCloudPlatform/khi/pkg/server/upload"
)

// mockUploadStoreProvider serves a fixed body for every upload token.
type mockUploadStoreProvider struct {
	data string
}

func (m *mockUploadStoreProvider) GetUploadToken(id string) upload.UploadToken {
	return &upload.DirectUploadToken{ID: id}
}

func (m *mockUploadStoreProvider) Read(token upload.UploadToken) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(m.data)), nil
}

// TestAKSAuditLogFileVerifier verifies that uploads are accepted only when they hold at least one audit event.
func TestAKSAuditLogFileVerifier(t *testing.T) {
	testCases := []struct {
		desc    string
		data    string
		wantErr bool
	}{
		// A JSON array exported from the AKSAuditAdmin table is accepted.
		{
			desc:    "AKSAuditAdmin JSON array",
			data:    `[{"AuditId":"id-1","Stage":"ResponseComplete","Verb":"create"}]`,
			wantErr: false,
		},
		// A file holding only records of other diagnostic categories is rejected.
		{
			desc:    "no audit event",
			data:    `{"Category":"kube-apiserver","log_s":"I1201 log"}`,
			wantErr: true,
		},
		// A CSV export is rejected.
		{
			desc: "CSV body",
			data: `TimeGenerated,AuditId
2026-12-01T10:00:00Z,id-1
`,
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			verifier := &aksAuditLogFileVerifier{}

			err := verifier.Verify(&mockUploadStoreProvider{data: tc.data}, &upload.DirectUploadToken{ID: "token-1"})

			if (err != nil) != tc.wantErr {
				t.Errorf("Verify() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
