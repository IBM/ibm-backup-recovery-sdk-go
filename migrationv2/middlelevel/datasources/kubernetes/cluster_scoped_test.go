package kubernetes

import (
	"context"
	"errors"
	"testing"

	"github.com/IBM/go-sdk-core/v5/core"
	"github.com/IBM/ibm-backup-recovery-sdk-go/backuprecoveryv1"
	"github.com/IBM/ibm-backup-recovery-sdk-go/migrationv2/common/logger"
	testmockrs "github.com/IBM/ibm-backup-recovery-sdk-go/migrationv2/common/testing"
	"github.com/IBM/ibm-backup-recovery-sdk-go/migrationv2/common/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func TestGetK8Object_ClusterScopedResourceInclusionPolicy(t *testing.T) {
	tests := []struct {
		name     string
		policy   string
		expected *string
	}{
		{name: "Empty policy leaves field unset", policy: "", expected: nil},
		{name: "Whitespace policy leaves field unset", policy: "   ", expected: nil},
		{name: "kIncludeAll", policy: "kIncludeAll", expected: core.StringPtr("kIncludeAll")},
		{name: "kExcludeAll", policy: "kExcludeAll", expected: core.StringPtr("kExcludeAll")},
		{name: "kDependentOnly", policy: "kDependentOnly", expected: core.StringPtr("kDependentOnly")},
		{name: "kGranularSelection", policy: "kGranularSelection", expected: core.StringPtr("kGranularSelection")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ds := &KubernetesDataSource{
				KubernetesProtectionParams: &types.KubernetesProtectionParams{
					ClusterScopedResourceInclusionPolicy: tt.policy,
				},
				logger: logger.NewNoop(),
			}

			result := ds.GetK8Object([]types.NamespaceData{{Id: 1, Name: "ns-1"}})

			assert.NotNil(t, result)
			assert.Equal(t, tt.expected, result.ClusterScopedResourceInclusionPolicy)
		})
	}
}

func TestRecoverNamespace_ClusterScopedResources(t *testing.T) {
	protectionRun := &backuprecoveryv1.ProtectionGroupRun{
		Objects: []backuprecoveryv1.ObjectRunResult{
			{
				Object: &backuprecoveryv1.ObjectSummary{
					ID:   core.Int64Ptr(1),
					Name: core.StringPtr("app-1"),
				},
				ArchivalInfo: &backuprecoveryv1.ArchivalRun{
					ArchivalTargetResults: []backuprecoveryv1.ArchivalTargetResult{
						{SnapshotID: core.StringPtr("snap-1")},
					},
				},
			},
		},
	}

	backedUp := []backuprecoveryv1.ResourceInfo{
		{Kind: core.StringPtr("ClusterRole"), ApiGroup: core.StringPtr("rbac.authorization.k8s.io"), Name: core.StringPtr("clusterroles"), Version: core.StringPtr("v1"), IsClusterScoped: core.BoolPtr(true)},
		{Kind: core.StringPtr("StorageClass"), ApiGroup: core.StringPtr("storage.k8s.io"), Name: core.StringPtr("storageclasses"), Version: core.StringPtr("v1"), IsClusterScoped: core.BoolPtr(true)},
		// Namespaced: must never match a cluster-scoped selection.
		{Kind: core.StringPtr("Role"), ApiGroup: core.StringPtr("rbac.authorization.k8s.io"), Name: core.StringPtr("roles"), Version: core.StringPtr("v1"), IsClusterScoped: core.BoolPtr(false)},
		// Same kind as a backed-up one, other API group.
		{Kind: core.StringPtr("Widget"), ApiGroup: core.StringPtr("a.example.com"), Name: core.StringPtr("widgets"), Version: core.StringPtr("v1"), IsClusterScoped: core.BoolPtr(true)},
	}

	newDataSourceWithMeta := func(metaErr error) (*KubernetesDataSource, *testmockrs.MockBRSClient) {
		mockBRSClient := new(testmockrs.MockBRSClient)
		mockBRSWrapper := new(MockBRSClientWrapper)
		mockBRSWrapper.On("GetTenantId").Return("test-tenant-id")
		mockBRSWrapper.On("GetBRSClient").Return(mockBRSClient)
		mockBRSClient.On("GetProtectionGroupRun", mock.Anything).Return(protectionRun, &core.DetailedResponse{}, nil)
		if metaErr != nil {
			mockBRSClient.On("ConstructMetaInfoWithContext", mock.Anything, mock.Anything).
				Return(nil, &core.DetailedResponse{}, metaErr)
		} else {
			mockBRSClient.On("ConstructMetaInfoWithContext", mock.Anything, mock.Anything).
				Return(&backuprecoveryv1.ConstructMetaInfoResult{
					KubernetesParams: &backuprecoveryv1.ConstructMetaInfoResultKubernetesParams{BackedUpResources: backedUp},
				}, &core.DetailedResponse{}, nil)
		}
		return createTestKubernetesDataSource("test", &KubernetesDataSourceConfig{ClusterName: "test-cluster"}, mockBRSWrapper), mockBRSClient
	}
	newDataSource := func() *KubernetesDataSource {
		ds, _ := newDataSourceWithMeta(nil)
		return ds
	}
	restoreWith := func(ds *KubernetesDataSource, cs *types.ClusterScopedResourcesRestoreParams) (*backuprecoveryv1.RecoverKubernetesParamsRecoverNamespaceParams, error) {
		return ds.RecoverNamespace(context.Background(), "group", "backup", 1,
			&types.KubernetesRestoreParams{RecoverObjectSpec: &types.RecoverObjectSpec{}, ClusterScopedResources: cs},
			&types.RestoreParams{Name: "r"})
	}

	t.Run("Not set - RecoverClusterScopedResources is nil", func(t *testing.T) {
		result, err := newDataSource().RecoverNamespace(context.Background(), "group", "backup", 1,
			&types.KubernetesRestoreParams{RecoverObjectSpec: &types.RecoverObjectSpec{}},
			&types.RestoreParams{Name: "r"})

		assert.NoError(t, err)
		assert.Nil(t, result.KubernetesTargetParams.RecoverClusterScopedResources)
	})

	t.Run("Snapshot only", func(t *testing.T) {
		result, err := newDataSource().RecoverNamespace(context.Background(), "group", "backup", 1,
			&types.KubernetesRestoreParams{
				RecoverObjectSpec:      &types.RecoverObjectSpec{},
				ClusterScopedResources: &types.ClusterScopedResourcesRestoreParams{SnapshotID: "snap-1"},
			},
			&types.RestoreParams{Name: "r"})

		assert.NoError(t, err)
		cs := result.KubernetesTargetParams.RecoverClusterScopedResources
		assert.NotNil(t, cs)
		assert.Equal(t, "snap-1", *cs.SnapshotID)
		assert.Nil(t, cs.IncludedClusterScopedResources)
		assert.Nil(t, cs.ExcludedClusterScopedResources)
	})

	t.Run("Include and exclude resources", func(t *testing.T) {
		result, err := newDataSource().RecoverNamespace(context.Background(), "group", "backup", 1,
			&types.KubernetesRestoreParams{
				RecoverObjectSpec: &types.RecoverObjectSpec{},
				ClusterScopedResources: &types.ClusterScopedResourcesRestoreParams{
					SnapshotID: "snap-1",
					IncludeObjects: &types.K8sObject{
						SelectedResources: []types.ResourceInfo{
							{
								ResourceKind:     "ClusterRole",
								ResourceApiGroup: "rbac.authorization.k8s.io",
								ResourceList:     []types.ResourceInstance{{Id: 10, Name: "admin"}},
							},
						},
					},
					ExcludeObjects: &types.K8sObject{
						SelectedResources: []types.ResourceInfo{
							{ResourceKind: "StorageClass", ResourceApiGroup: "storage.k8s.io"},
						},
					},
				},
			},
			&types.RestoreParams{Name: "r"})

		assert.NoError(t, err)
		cs := result.KubernetesTargetParams.RecoverClusterScopedResources
		assert.NotNil(t, cs)

		assert.Len(t, cs.IncludedClusterScopedResources.SelectedResources, 1)
		inc := cs.IncludedClusterScopedResources.SelectedResources[0]
		assert.Equal(t, "ClusterRole", *inc.Kind)
		assert.Equal(t, "rbac.authorization.k8s.io", *inc.ApiGroup)
		assert.Equal(t, "admin", *inc.ResourceList[0].Name)
		// Resolved from the snapshot's backed-up resources.
		assert.Equal(t, "clusterroles", *inc.Name)
		assert.Equal(t, "v1", *inc.Version)
		assert.True(t, *inc.IsClusterScoped)

		assert.Len(t, cs.ExcludedClusterScopedResources.SelectedResources, 1)
		exc := cs.ExcludedClusterScopedResources.SelectedResources[0]
		assert.Equal(t, "StorageClass", *exc.Kind)
		assert.Equal(t, "storageclasses", *exc.Name)
	})

	selection := func(kind, group string) *types.ClusterScopedResourcesRestoreParams {
		return &types.ClusterScopedResourcesRestoreParams{
			SnapshotID: "snap-1",
			IncludeObjects: &types.K8sObject{
				SelectedResources: []types.ResourceInfo{{ResourceKind: kind, ResourceApiGroup: group}},
			},
		}
	}

	t.Run("Selection not in snapshot returns error", func(t *testing.T) {
		result, err := restoreWith(newDataSource(), selection("PersistentVolume", ""))
		assert.Error(t, err)
		assert.Nil(t, result)
		assert.Contains(t, err.Error(), "PersistentVolume")
	})

	t.Run("Namespaced resource is not matched", func(t *testing.T) {
		result, err := restoreWith(newDataSource(), selection("Role", "rbac.authorization.k8s.io"))
		assert.Error(t, err)
		assert.Nil(t, result)
	})

	t.Run("Same kind in another API group is not matched", func(t *testing.T) {
		result, err := restoreWith(newDataSource(), selection("Widget", "b.example.com"))
		assert.Error(t, err)
		assert.Nil(t, result)

		result, err = restoreWith(newDataSource(), selection("Widget", "a.example.com"))
		assert.NoError(t, err)
		assert.Equal(t, "widgets", *result.KubernetesTargetParams.RecoverClusterScopedResources.IncludedClusterScopedResources.SelectedResources[0].Name)
	})

	t.Run("No meta-info call without a selection", func(t *testing.T) {
		ds, client := newDataSourceWithMeta(nil)
		_, err := restoreWith(ds, &types.ClusterScopedResourcesRestoreParams{SnapshotID: "snap-1"})
		assert.NoError(t, err)
		client.AssertNotCalled(t, "ConstructMetaInfoWithContext", mock.Anything, mock.Anything)
	})

	t.Run("Meta-info called once for include and exclude", func(t *testing.T) {
		ds, client := newDataSourceWithMeta(nil)
		cs := selection("ClusterRole", "rbac.authorization.k8s.io")
		cs.ExcludeObjects = &types.K8sObject{SelectedResources: []types.ResourceInfo{{ResourceKind: "StorageClass", ResourceApiGroup: "storage.k8s.io"}}}
		_, err := restoreWith(ds, cs)
		assert.NoError(t, err)
		client.AssertNumberOfCalls(t, "ConstructMetaInfoWithContext", 1)
	})

	t.Run("Meta-info error is propagated", func(t *testing.T) {
		ds, _ := newDataSourceWithMeta(errors.New("boom"))
		result, err := restoreWith(ds, selection("ClusterRole", "rbac.authorization.k8s.io"))
		assert.Error(t, err)
		assert.Nil(t, result)
		assert.Contains(t, err.Error(), "boom")
	})

	t.Run("Missing snapshot ID returns error", func(t *testing.T) {
		result, err := newDataSource().RecoverNamespace(context.Background(), "group", "backup", 1,
			&types.KubernetesRestoreParams{
				RecoverObjectSpec:      &types.RecoverObjectSpec{},
				ClusterScopedResources: &types.ClusterScopedResourcesRestoreParams{},
			},
			&types.RestoreParams{Name: "r"})

		assert.Error(t, err)
		assert.Nil(t, result)
		assert.Contains(t, err.Error(), "ClusterScopedResources.SnapshotID is required")
	})
}

func TestGetK8Object_ClusterScopedSelectedResources(t *testing.T) {
	ns := []types.NamespaceData{{Id: 1, Name: "ns-1"}}

	t.Run("Granular selection maps into includeParams.selectedResources", func(t *testing.T) {
		ds := &KubernetesDataSource{
			KubernetesProtectionParams: &types.KubernetesProtectionParams{
				ClusterScopedResourceInclusionPolicy: "kGranularSelection",
				ClusterScopedSelectedResources: []types.ClusterScopedSelectedResource{
					{Name: "storageclasses"},
					{Name: "clusterroles", Kind: "ClusterRole", ApiGroup: "rbac.authorization.k8s.io",
						ResourceList: []types.ResourceInstance{{Id: 7, Name: "admin"}, {Name: "viewer"}}},
				},
			},
			logger: logger.NewNoop(),
		}

		result := ds.GetK8Object(ns)

		assert.Equal(t, "kGranularSelection", *result.ClusterScopedResourceInclusionPolicy)
		assert.NotNil(t, result.IncludeParams)
		sel := result.IncludeParams.SelectedResources
		assert.Len(t, sel, 2)

		assert.Equal(t, "storageclasses", *sel[0].Name)
		assert.Nil(t, sel[0].Kind)
		assert.Nil(t, sel[0].ApiGroup)
		assert.Empty(t, sel[0].ResourceList)

		assert.Equal(t, "clusterroles", *sel[1].Name)
		assert.Equal(t, "ClusterRole", *sel[1].Kind)
		assert.Equal(t, "rbac.authorization.k8s.io", *sel[1].ApiGroup)
		assert.Len(t, sel[1].ResourceList, 2)
		assert.Equal(t, int64(7), *sel[1].ResourceList[0].EntityID)
		assert.Equal(t, "admin", *sel[1].ResourceList[0].Name)
		assert.Nil(t, sel[1].ResourceList[1].EntityID)
	})

	t.Run("Selection coexists with the PVC label filter", func(t *testing.T) {
		ds := &KubernetesDataSource{
			KubernetesProtectionParams: &types.KubernetesProtectionParams{
				ClusterScopedResourceInclusionPolicy: "kGranularSelection",
				ClusterScopedSelectedResources:       []types.ClusterScopedSelectedResource{{Name: "storageclasses"}},
				Settings: &types.ProtectionSetting{
					Labels: types.Labels{PersistentVolumeClaim: types.KeyValueFilter{LogicRule: "MatchAll", Inclusion: "app:web"}},
				},
			},
			logger: logger.NewNoop(),
		}

		result := ds.GetK8Object(ns)

		assert.Len(t, result.IncludeParams.SelectedResources, 1)
		assert.Equal(t, "AND", *result.IncludeParams.LabelCombinationMethod)
		assert.Len(t, result.IncludeParams.LabelVector, 1)
		assert.Equal(t, "app", *result.IncludeParams.LabelVector[0].Key)
	})

	t.Run("No selection leaves includeParams without selectedResources", func(t *testing.T) {
		ds := &KubernetesDataSource{
			KubernetesProtectionParams: &types.KubernetesProtectionParams{ClusterScopedResourceInclusionPolicy: "kIncludeAll"},
			logger:                     logger.NewNoop(),
		}

		result := ds.GetK8Object(ns)

		assert.Nil(t, result.IncludeParams)
	})
}

func TestValidateClusterScopedSelection(t *testing.T) {
	sel := []types.ClusterScopedSelectedResource{{Name: "storageclasses"}}

	tests := []struct {
		name    string
		params  *types.KubernetesProtectionParams
		wantErr string
	}{
		{"No policy, no selection", &types.KubernetesProtectionParams{}, ""},
		{"kIncludeAll, no selection", &types.KubernetesProtectionParams{ClusterScopedResourceInclusionPolicy: "kIncludeAll"}, ""},
		{"kGranularSelection with selection", &types.KubernetesProtectionParams{
			ClusterScopedResourceInclusionPolicy: "kGranularSelection", ClusterScopedSelectedResources: sel}, ""},
		{"kGranularSelection without selection", &types.KubernetesProtectionParams{
			ClusterScopedResourceInclusionPolicy: "kGranularSelection"}, "is required when"},
		{"Selection with kIncludeAll", &types.KubernetesProtectionParams{
			ClusterScopedResourceInclusionPolicy: "kIncludeAll", ClusterScopedSelectedResources: sel}, "can only be set when"},
		{"Selection without policy", &types.KubernetesProtectionParams{ClusterScopedSelectedResources: sel}, "can only be set when"},
		{"Selection with blank name", &types.KubernetesProtectionParams{
			ClusterScopedResourceInclusionPolicy: "kGranularSelection",
			ClusterScopedSelectedResources:       []types.ClusterScopedSelectedResource{{Name: "  "}}}, "Name is required"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateClusterScopedSelection(tt.params)
			if tt.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			assert.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}
