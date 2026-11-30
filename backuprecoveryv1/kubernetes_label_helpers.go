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

// Manual (non-generated) helpers. Kept out of backup_recovery_v1.go so that regeneration does not remove them.

package backuprecoveryv1

import (
	"context"
	"fmt"
	"strings"
)

// resolveKubernetesLabelNames converts params.LabelNames / params.ExcludeLabelNames (label names,
// "key:value") into LabelIds / ExcludeLabelIds, which are the protection source ids the API
// expects. It is called by CreateProtectionGroup and UpdateProtectionGroup.
//
// Label ids are specific to a registered source and change when the source is registered again,
// so they are looked up on every call. The caller's params are not modified: when names are set,
// a copy with the ids filled in is returned; otherwise params is returned as is.
func (backupRecovery *BackupRecoveryV1) resolveKubernetesLabelNames(ctx context.Context, xIBMTenantID *string, params *KubernetesProtectionGroupParams) (*KubernetesProtectionGroupParams, error) {
	if params == nil || (len(params.LabelNames) == 0 && len(params.ExcludeLabelNames) == 0) {
		return params, nil
	}
	if params.SourceID == nil {
		return nil, fmt.Errorf("kubernetesParams.sourceId is required to resolve labelNames/excludeLabelNames")
	}
	if xIBMTenantID == nil {
		return nil, fmt.Errorf("X-IBM-Tenant-Id is required to resolve labelNames/excludeLabelNames")
	}

	options := backupRecovery.NewListProtectionSourcesOptions(*xIBMTenantID)
	options.SetID(*params.SourceID)
	options.SetEnvironments([]string{"kKubernetes"})

	nodes, _, err := backupRecovery.ListProtectionSourcesWithContext(ctx, options)
	if err != nil {
		return nil, fmt.Errorf("failed to list protection sources for source id %d: %w", *params.SourceID, err)
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("no protection sources found for source id %d", *params.SourceID)
	}

	resolved := *params
	if len(params.LabelNames) > 0 {
		if len(params.LabelIds) > 0 {
			return nil, fmt.Errorf("set only one of labelIds and labelNames")
		}
		if resolved.LabelIds, err = resolveKubernetesLabelIDs(nodes, params.LabelNames); err != nil {
			return nil, err
		}
	}
	if len(params.ExcludeLabelNames) > 0 {
		if len(params.ExcludeLabelIds) > 0 {
			return nil, fmt.Errorf("set only one of excludeLabelIds and excludeLabelNames")
		}
		if resolved.ExcludeLabelIds, err = resolveKubernetesLabelIDs(nodes, params.ExcludeLabelNames); err != nil {
			return nil, err
		}
	}
	return &resolved, nil
}

// resolveKubernetesLabelIDs maps label names to ids using an already fetched source tree.
func resolveKubernetesLabelIDs(nodes []ProtectionSourceNodes, labelNames [][]string) ([][]int64, error) {
	idsByName := make(map[string]int64)
	collectKubernetesLabelIDs(nodes, idsByName)

	var missing []string
	result := make([][]int64, 0, len(labelNames))
	for _, group := range labelNames {
		ids := make([]int64, 0, len(group))
		for _, name := range group {
			id, ok := idsByName[strings.TrimSpace(name)]
			if !ok {
				missing = append(missing, name)
				continue
			}
			ids = append(ids, id)
		}
		result = append(result, ids)
	}

	if len(missing) > 0 {
		return nil, fmt.Errorf("kubernetes labels not found in source: %s", strings.Join(missing, ", "))
	}
	return result, nil
}

// collectKubernetesLabelIDs walks the tree and records label name -> id from kLabel nodes and
// from the labelAttributes of other Kubernetes nodes. The first id seen for a name wins.
func collectKubernetesLabelIDs(nodes []ProtectionSourceNodes, idsByName map[string]int64) {
	for _, node := range nodes {
		if node.ProtectionSource != nil && node.ProtectionSource.KubernetesProtectionSource != nil {
			k8s := node.ProtectionSource.KubernetesProtectionSource

			if k8s.Type != nil && *k8s.Type == KubernetesSourceRegistrationParams_KubernetesType_Klabel &&
				k8s.Name != nil && node.ProtectionSource.ID != nil {
				addKubernetesLabelID(idsByName, *k8s.Name, *node.ProtectionSource.ID)
			}

			for _, attr := range k8s.LabelAttributes {
				if attr.Name != nil && attr.ID != nil {
					addKubernetesLabelID(idsByName, *attr.Name, *attr.ID)
				}
			}
		}

		collectKubernetesLabelIDs(node.Nodes, idsByName)
		collectKubernetesLabelIDs(node.ApplicationNodes, idsByName)
	}
}

func addKubernetesLabelID(idsByName map[string]int64, name string, id int64) {
	name = strings.TrimSpace(name)
	if _, exists := idsByName[name]; !exists {
		idsByName[name] = id
	}
}
