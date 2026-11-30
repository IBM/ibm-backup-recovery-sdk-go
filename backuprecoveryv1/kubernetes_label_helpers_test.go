/**
 * (C) Copyright IBM Corp. 2026.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package backuprecoveryv1

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/IBM/go-sdk-core/v5/core"
	"github.com/stretchr/testify/require"
)

func labelNode(id int64, name string) ProtectionSourceNodes {
	return ProtectionSourceNodes{ProtectionSource: &ProtectionSourceNode{
		ID: core.Int64Ptr(id),
		KubernetesProtectionSource: &KubernetesProtectionSource{
			Name: core.StringPtr(name),
			Type: core.StringPtr(KubernetesSourceRegistrationParams_KubernetesType_Klabel),
		},
	}}
}

func labelTree() []ProtectionSourceNodes {
	return []ProtectionSourceNodes{{
		ProtectionSource: &ProtectionSourceNode{
			ID: core.Int64Ptr(1),
			KubernetesProtectionSource: &KubernetesProtectionSource{
				Name: core.StringPtr("cluster"),
				Type: core.StringPtr("kCluster"),
				LabelAttributes: []KubernetesLabelAttribute{
					{ID: core.Int64Ptr(500), Name: core.StringPtr("app:web")},
				},
			},
		},
		Nodes: []ProtectionSourceNodes{
			labelNode(10, "brs-test:include"),
			labelNode(11, "brs-test:exclude"),
			// Same name again with another id: the first one wins.
			labelNode(99, "brs-test:include"),
		},
		ApplicationNodes: []ProtectionSourceNodes{
			{Nodes: []ProtectionSourceNodes{labelNode(12, "team:a")}},
		},
	}}
}

func TestResolveKubernetesLabelIDs(t *testing.T) {
	tests := []struct {
		name    string
		names   [][]string
		want    [][]int64
		wantErr string
	}{
		{name: "single label", names: [][]string{{"brs-test:include"}}, want: [][]int64{{10}}},
		{name: "AND within a group, OR across groups", names: [][]string{{"brs-test:include", "brs-test:exclude"}, {"team:a"}}, want: [][]int64{{10, 11}, {12}}},
		{name: "label found through labelAttributes", names: [][]string{{"app:web"}}, want: [][]int64{{500}}},
		{name: "label found in nested applicationNodes", names: [][]string{{"team:a"}}, want: [][]int64{{12}}},
		{name: "duplicate name uses first id", names: [][]string{{"brs-test:include"}}, want: [][]int64{{10}}},
		{name: "names are trimmed", names: [][]string{{"  brs-test:exclude "}}, want: [][]int64{{11}}},
		{name: "unknown label", names: [][]string{{"nope:nope"}}, wantErr: "nope:nope"},
		{name: "all missing labels are reported", names: [][]string{{"a:b"}, {"brs-test:include", "c:d"}}, wantErr: "a:b, c:d"},
		{name: "matching is case sensitive", names: [][]string{{"BRS-TEST:include"}}, wantErr: "BRS-TEST:include"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveKubernetesLabelIDs(labelTree(), tt.names)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestCollectKubernetesLabelIDs_IgnoresIncompleteNodes(t *testing.T) {
	nodes := []ProtectionSourceNodes{
		{}, // no protection source
		{ProtectionSource: &ProtectionSourceNode{}},                                                          // no kubernetes source
		{ProtectionSource: &ProtectionSourceNode{KubernetesProtectionSource: &KubernetesProtectionSource{}}}, // no type/name
		{ProtectionSource: &ProtectionSourceNode{ // kLabel without id
			KubernetesProtectionSource: &KubernetesProtectionSource{
				Name: core.StringPtr("x:y"), Type: core.StringPtr(KubernetesSourceRegistrationParams_KubernetesType_Klabel)},
		}},
		{ProtectionSource: &ProtectionSourceNode{ // non-label node with a name is not a label
			ID: core.Int64Ptr(7),
			KubernetesProtectionSource: &KubernetesProtectionSource{
				Name: core.StringPtr("ns"), Type: core.StringPtr("kNamespace")},
		}},
	}
	ids := map[string]int64{}
	collectKubernetesLabelIDs(nodes, ids)
	require.Empty(t, ids)
}

// fakeBRS serves the source tree and records the protection group request bodies.
type fakeBRS struct {
	server      *httptest.Server
	listCalls   int32
	listQuery   map[string]string
	listTenant  string
	groupBody   map[string]interface{}
	groupMethod string
	groupPath   string
}

func newFakeBRS(t *testing.T, tree []ProtectionSourceNodes, listStatus int) (*fakeBRS, *BackupRecoveryV1) {
	t.Helper()
	f := &fakeBRS{}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/irisservices/api/v1/public/protectionSources":
			atomic.AddInt32(&f.listCalls, 1)
			f.listTenant = r.Header.Get("X-IBM-Tenant-Id")
			f.listQuery = map[string]string{}
			for k, v := range r.URL.Query() {
				f.listQuery[k] = v[0]
			}
			if listStatus != 0 && listStatus != http.StatusOK {
				w.WriteHeader(listStatus)
				_, _ = w.Write([]byte(`{"message":"boom"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(tree)
		default:
			f.groupMethod, f.groupPath = r.Method, r.URL.Path
			_ = json.NewDecoder(r.Body).Decode(&f.groupBody)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(f.server.Close)

	client, err := NewBackupRecoveryV1(&BackupRecoveryV1Options{
		URL:           f.server.URL + "/v2",
		Authenticator: &core.NoAuthAuthenticator{},
	})
	require.NoError(t, err)
	return f, client
}

func (f *fakeBRS) k8sParams(t *testing.T) map[string]interface{} {
	t.Helper()
	params, ok := f.groupBody["kubernetesParams"].(map[string]interface{})
	require.True(t, ok, "kubernetesParams missing in %v", f.groupBody)
	return params
}

type groupFlow struct {
	name   string
	method string
	run    func(c *BackupRecoveryV1, p *KubernetesProtectionGroupParams) error
}

func groupFlows() []groupFlow {
	return []groupFlow{
		{"create", http.MethodPost, func(c *BackupRecoveryV1, p *KubernetesProtectionGroupParams) error {
			o := c.NewCreateProtectionGroupOptions("tenant/", "pg", "policy", "kKubernetes").SetKubernetesParams(p)
			_, _, err := c.CreateProtectionGroup(o)
			return err
		}},
		{"update", http.MethodPut, func(c *BackupRecoveryV1, p *KubernetesProtectionGroupParams) error {
			o := c.NewUpdateProtectionGroupOptions("pg-id", "tenant/", "pg", "policy", "kKubernetes").SetKubernetesParams(p)
			_, _, err := c.UpdateProtectionGroup(o)
			return err
		}},
	}
}

func TestProtectionGroup_ResolvesLabelNames(t *testing.T) {
	for _, flow := range groupFlows() {
		t.Run(flow.name, func(t *testing.T) {
			t.Run("include and exclude names become ids", func(t *testing.T) {
				f, c := newFakeBRS(t, labelTree(), 0)
				params := &KubernetesProtectionGroupParams{
					SourceID:          core.Int64Ptr(42),
					LabelNames:        [][]string{{"brs-test:include"}},
					ExcludeLabelNames: [][]string{{"brs-test:exclude", "team:a"}},
				}
				require.NoError(t, flow.run(c, params))

				require.Equal(t, flow.method, f.groupMethod)
				sent := f.k8sParams(t)
				require.Equal(t, []interface{}{[]interface{}{float64(10)}}, sent["labelIds"])
				require.Equal(t, []interface{}{[]interface{}{float64(11), float64(12)}}, sent["excludeLabelIds"])
				require.NotContains(t, sent, "labelNames")
				require.NotContains(t, sent, "excludeLabelNames")
				require.NotContains(t, sent, "LabelNames")
				require.NotContains(t, sent, "ExcludeLabelNames")
			})

			t.Run("only include names", func(t *testing.T) {
				f, c := newFakeBRS(t, labelTree(), 0)
				require.NoError(t, flow.run(c, &KubernetesProtectionGroupParams{
					SourceID: core.Int64Ptr(42), LabelNames: [][]string{{"app:web"}},
				}))
				sent := f.k8sParams(t)
				require.Equal(t, []interface{}{[]interface{}{float64(500)}}, sent["labelIds"])
				require.NotContains(t, sent, "excludeLabelIds")
			})

			t.Run("only exclude names", func(t *testing.T) {
				f, c := newFakeBRS(t, labelTree(), 0)
				require.NoError(t, flow.run(c, &KubernetesProtectionGroupParams{
					SourceID: core.Int64Ptr(42), ExcludeLabelNames: [][]string{{"brs-test:exclude"}},
				}))
				sent := f.k8sParams(t)
				require.Equal(t, []interface{}{[]interface{}{float64(11)}}, sent["excludeLabelIds"])
				require.NotContains(t, sent, "labelIds")
			})

			t.Run("source tree is requested for the right source, environment and tenant", func(t *testing.T) {
				f, c := newFakeBRS(t, labelTree(), 0)
				require.NoError(t, flow.run(c, &KubernetesProtectionGroupParams{
					SourceID: core.Int64Ptr(42), LabelNames: [][]string{{"team:a"}},
				}))
				require.EqualValues(t, 1, atomic.LoadInt32(&f.listCalls))
				require.Equal(t, "tenant/", f.listTenant)
				require.Equal(t, "42", f.listQuery["id"])
				require.Equal(t, "kKubernetes", f.listQuery["environments"])
			})

			t.Run("other params are kept", func(t *testing.T) {
				f, c := newFakeBRS(t, labelTree(), 0)
				require.NoError(t, flow.run(c, &KubernetesProtectionGroupParams{
					SourceID:               core.Int64Ptr(42),
					LabelNames:             [][]string{{"team:a"}},
					EnableIndexing:         core.BoolPtr(true),
					SnapshotTimeoutSeconds: core.Int64Ptr(600),
				}))
				sent := f.k8sParams(t)
				require.EqualValues(t, 42, sent["sourceId"])
				require.Equal(t, true, sent["enableIndexing"])
				require.EqualValues(t, 600, sent["snapshotTimeoutSeconds"])
			})

			t.Run("caller params are not modified", func(t *testing.T) {
				_, c := newFakeBRS(t, labelTree(), 0)
				params := &KubernetesProtectionGroupParams{
					SourceID: core.Int64Ptr(42), LabelNames: [][]string{{"team:a"}},
				}
				require.NoError(t, flow.run(c, params))
				require.Nil(t, params.LabelIds)
				require.Equal(t, [][]string{{"team:a"}}, params.LabelNames)
			})

			t.Run("label ids are passed through without a source lookup", func(t *testing.T) {
				f, c := newFakeBRS(t, labelTree(), 0)
				require.NoError(t, flow.run(c, &KubernetesProtectionGroupParams{
					SourceID: core.Int64Ptr(42), LabelIds: [][]int64{{7, 8}}, ExcludeLabelIds: [][]int64{{9}},
				}))
				require.Zero(t, atomic.LoadInt32(&f.listCalls))
				sent := f.k8sParams(t)
				require.Equal(t, []interface{}{[]interface{}{float64(7), float64(8)}}, sent["labelIds"])
				require.Equal(t, []interface{}{[]interface{}{float64(9)}}, sent["excludeLabelIds"])
			})

			t.Run("no source lookup and no SourceID needed when no names are set", func(t *testing.T) {
				f, c := newFakeBRS(t, labelTree(), 0)
				require.NoError(t, flow.run(c, &KubernetesProtectionGroupParams{EnableIndexing: core.BoolPtr(true)}))
				require.Zero(t, atomic.LoadInt32(&f.listCalls))
			})

			t.Run("no kubernetes params", func(t *testing.T) {
				f, c := newFakeBRS(t, labelTree(), 0)
				require.NoError(t, flow.run(c, nil))
				require.Zero(t, atomic.LoadInt32(&f.listCalls))
				require.NotContains(t, f.groupBody, "kubernetesParams")
			})
		})
	}
}

func TestProtectionGroup_LabelNameErrors(t *testing.T) {
	for _, flow := range groupFlows() {
		t.Run(flow.name, func(t *testing.T) {
			cases := []struct {
				name       string
				tree       []ProtectionSourceNodes
				listStatus int
				params     *KubernetesProtectionGroupParams
				wantErr    string
				wantList   bool
			}{
				{
					name:    "missing SourceID",
					tree:    labelTree(),
					params:  &KubernetesProtectionGroupParams{LabelNames: [][]string{{"team:a"}}},
					wantErr: "sourceId is required",
				},
				{
					name:     "unknown label",
					tree:     labelTree(),
					params:   &KubernetesProtectionGroupParams{SourceID: core.Int64Ptr(42), LabelNames: [][]string{{"nope:nope"}}},
					wantErr:  "nope:nope",
					wantList: true,
				},
				{
					name:     "unknown exclude label",
					tree:     labelTree(),
					params:   &KubernetesProtectionGroupParams{SourceID: core.Int64Ptr(42), ExcludeLabelNames: [][]string{{"nope:nope"}}},
					wantErr:  "nope:nope",
					wantList: true,
				},
				{
					name:     "names and ids both set",
					tree:     labelTree(),
					params:   &KubernetesProtectionGroupParams{SourceID: core.Int64Ptr(42), LabelNames: [][]string{{"team:a"}}, LabelIds: [][]int64{{1}}},
					wantErr:  "labelIds and labelNames",
					wantList: true,
				},
				{
					name:     "exclude names and exclude ids both set",
					tree:     labelTree(),
					params:   &KubernetesProtectionGroupParams{SourceID: core.Int64Ptr(42), ExcludeLabelNames: [][]string{{"team:a"}}, ExcludeLabelIds: [][]int64{{1}}},
					wantErr:  "excludeLabelIds and excludeLabelNames",
					wantList: true,
				},
				{
					name:     "empty source tree",
					tree:     []ProtectionSourceNodes{},
					params:   &KubernetesProtectionGroupParams{SourceID: core.Int64Ptr(42), LabelNames: [][]string{{"team:a"}}},
					wantErr:  "no protection sources found for source id 42",
					wantList: true,
				},
				{
					name:       "source tree request fails",
					tree:       labelTree(),
					listStatus: http.StatusInternalServerError,
					params:     &KubernetesProtectionGroupParams{SourceID: core.Int64Ptr(42), LabelNames: [][]string{{"team:a"}}},
					wantErr:    "failed to list protection sources for source id 42",
					wantList:   true,
				},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					f, c := newFakeBRS(t, tc.tree, tc.listStatus)
					err := flow.run(c, tc.params)
					require.ErrorContains(t, err, tc.wantErr)
					// The protection group must not be sent when resolving fails.
					require.Empty(t, f.groupMethod)
					if tc.wantList {
						require.EqualValues(t, 1, atomic.LoadInt32(&f.listCalls))
					} else {
						require.Zero(t, atomic.LoadInt32(&f.listCalls))
					}
				})
			}
		})
	}
}

func TestProtectionGroup_NoTenantID(t *testing.T) {
	_, c := newFakeBRS(t, labelTree(), 0)
	params := &KubernetesProtectionGroupParams{SourceID: core.Int64Ptr(42), LabelNames: [][]string{{"team:a"}}}
	_, err := c.resolveKubernetesLabelNames(context.Background(), nil, params)
	require.ErrorContains(t, err, "X-IBM-Tenant-Id is required")
}

func TestResolveKubernetesLabelNames_NoNames(t *testing.T) {
	_, c := newFakeBRS(t, labelTree(), 0)

	got, err := c.resolveKubernetesLabelNames(context.Background(), core.StringPtr("tenant/"), nil)
	require.NoError(t, err)
	require.Nil(t, got)

	params := &KubernetesProtectionGroupParams{LabelIds: [][]int64{{1}}}
	got, err = c.resolveKubernetesLabelNames(context.Background(), core.StringPtr("tenant/"), params)
	require.NoError(t, err)
	require.Same(t, params, got)
}

func TestKubernetesLabelNamesAreNotMarshalled(t *testing.T) {
	b, err := json.Marshal(&KubernetesProtectionGroupParams{
		LabelNames:        [][]string{{"a:b"}},
		ExcludeLabelNames: [][]string{{"c:d"}},
		LabelIds:          [][]int64{{1}},
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"labelIds":[[1]]}`, string(b))
}
