/*******************************************************************************
 * IBM Confidential
 * OCO Source Materials
 * (C) Copyright IBM Corp. 2026 All Rights Reserved.
 * The source code for this program is not  published or otherwise divested of
 * its trade secrets, irrespective of what has been deposited with
 * the U.S. Copyright Office.
 ******************************************************************************/

// Cluster-scoped resources: backup and restore examples for Kubernetes
// (ClusterRoles, ClusterRoleBindings, StorageClasses, CRDs, ...).
//
// Pick one with EXAMPLE=<n> (default 1) or run them all with EXAMPLE=all.
//
//	BACKUP  - protection group with ClusterScopedResourceInclusionPolicy
//	  1  kIncludeAll         back up every cluster-scoped resource
//	  2  kExcludeAll         back up no cluster-scoped resources
//	  3  kDependentOnly      back up only what the protected namespace depends on
//	  4  kGranularSelection  back up only the resource TYPES you list (StorageClasses)
//	  5  kGranularSelection  back up only specific INSTANCES (named ClusterRoles)
//	  6  policy omitted      the server default applies
//
//	INSPECT
//	  7  GetMetaInfo         see what a snapshot contains and get its snapshot ID
//
//	RESTORE - ClusterScopedResources on KubernetesRestoreParams
//	  8  IncludeObjects      restore only the cluster-scoped resources you select
//	  9  ExcludeObjects      restore everything except the ones you list
//	 10  snapshot only       restore every cluster-scoped resource in the snapshot
//	 11  not set             restore namespaces only, no cluster-scoped resources
//
// The request preview (no API key needed) always runs first and prints the
// exact protection-group body the SDK builds for each policy.
//
// Rules the SDK enforces before sending anything to BRS:
//   - ClusterScopedSelectedResources is required for kGranularSelection and is
//     rejected for any other policy.
//   - Every ClusterScopedSelectedResources entry needs a Name.
//   - ClusterScopedResources.SnapshotID is required for restore.
//
// Environment variables
//
//	always:        IBM_API_KEY, BRS_INSTANCE_CRN, RESOURCE_GROUP_ID
//	               IBM_REGION (default us-south), IAM_ENDPOINT / RESOURCE_CONTROLLER_ENDPOINT (optional)
//	backup (1-6):  SRC_CLUSTER_NAME, SRC_CONN_NAME, POLICY_ID, APP_NAMESPACE
//	inspect (7):   GROUP_ID, BACKUP_ID, APP_NAMESPACE
//	restore (8-11): GROUP_ID, BACKUP_ID, APP_NAMESPACE, TGT_CLUSTER_NAME, TGT_CONN_NAME
//	               SNAPSHOT_ID (optional for 8-10; looked up with GetMetaInfo when unset)
//	optional:      CLUSTER_TYPE (IKS|ROKS, default IKS), CONTAINER_ENDPOINT
//
// Usage:
//
//	EXAMPLE=4 go run ./examples/cluster-scoped-resources/
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/IBM/go-sdk-core/v5/core"
	"github.com/IBM/ibm-backup-recovery-sdk-go/backuprecoveryv1"
	"github.com/IBM/ibm-backup-recovery-sdk-go/migrationv2"
	"github.com/IBM/ibm-backup-recovery-sdk-go/migrationv2/common/config"
	"github.com/IBM/ibm-backup-recovery-sdk-go/migrationv2/common/types"
	brsK8s "github.com/IBM/ibm-backup-recovery-sdk-go/migrationv2/middlelevel/datasources/kubernetes"
)

const rbacAPIGroup = "rbac.authorization.k8s.io"

// ─── shared helpers ──────────────────────────────────────────────────────────

func initializeClient(ctx context.Context) (*migrationv2.Client, error) {
	apiKey := getEnv("IBM_API_KEY", "")
	if apiKey == "" {
		return nil, fmt.Errorf("IBM_API_KEY environment variable is required")
	}
	crn := getEnv("BRS_INSTANCE_CRN", "")
	if crn == "" {
		return nil, fmt.Errorf("BRS_INSTANCE_CRN environment variable is required")
	}

	cfg := config.DefaultConfig().
		WithRegion(getEnv("IBM_REGION", "us-south")).
		WithAPIKey(apiKey).
		WithBRSInstanceCRN(crn).
		WithResourceGroupID(getEnv("RESOURCE_GROUP_ID", "default")).
		WithTaskAPI(true)

	if iam := getEnv("IAM_ENDPOINT", ""); iam != "" {
		cfg.WithIAMEndpoint(iam)
	}
	if rc := getEnv("RESOURCE_CONTROLLER_ENDPOINT", ""); rc != "" {
		cfg.WithResourceControllerEndpoint(rc)
	}
	return migrationv2.NewClient(ctx, cfg)
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func requireEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatalf("Required environment variable %s is not set", key)
	}
	return v
}

func iamAuth() *core.IamAuthenticator {
	return &core.IamAuthenticator{
		ApiKey: getEnv("IBM_API_KEY", ""),
		URL:    getEnv("IAM_ENDPOINT", "https://iam.cloud.ibm.com"),
	}
}

// registrationFor returns the BRS registration ID of the cluster registered
// behind the named connection.
func registrationFor(ctx context.Context, client *migrationv2.Client, connName string) int64 {
	conn, sdkErr := client.TaskAPI.GetConnectionByName(ctx, connName)
	if sdkErr != nil {
		log.Fatalf("Failed to find connection %q: %v", connName, sdkErr)
	}
	reg, sdkErr := client.TaskAPI.GetRegistrationByConnection(ctx, conn.ConnectionID)
	if sdkErr != nil {
		log.Fatalf("Failed to find registration for connection %q: %v", connName, sdkErr)
	}
	return reg.RegistrationID
}

func uniqueName(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, time.Now().Unix())
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ─── request preview (offline) ───────────────────────────────────────────────

// previewRequests needs no API key. It builds the protection-group body for
// each policy and prints it, so you can see exactly what BRS will receive.
func previewRequests() {
	fmt.Println("\n=== Request preview: protection group body per policy (offline) ===")

	namespaces := []types.NamespaceData{{Id: 47764, Name: "my-app"}}
	cases := []struct {
		title  string
		params types.KubernetesProtectionParams
	}{
		{"kIncludeAll", types.KubernetesProtectionParams{
			ClusterScopedResourceInclusionPolicy: backuprecoveryv1.KubernetesProtectionGroupParams_ClusterScopedResourceInclusionPolicy_Kincludeall,
		}},
		{"kGranularSelection (storageclasses)", types.KubernetesProtectionParams{
			ClusterScopedResourceInclusionPolicy: backuprecoveryv1.KubernetesProtectionGroupParams_ClusterScopedResourceInclusionPolicy_Kgranularselection,
			ClusterScopedSelectedResources: []types.ClusterScopedSelectedResource{
				{Name: "storageclasses"},
			},
		}},
	}

	for _, c := range cases {
		params := c.params
		ds := &brsK8s.KubernetesDataSource{KubernetesProtectionParams: &params}
		body, err := json.MarshalIndent(ds.GetK8Object(namespaces), "", "  ")
		if err != nil {
			log.Fatalf("marshal: %v", err)
		}
		fmt.Printf("\n--- %s ---\n%s\n", c.title, body)
	}
}

// ─── BACKUP examples (protection group) ──────────────────────────────────────

// createProtectionGroup is the shared body of examples 1-6. Only
// KubernetesProtectionParams differs between them, and that is the part each
// example sets.
func createProtectionGroup(ctx context.Context, name string, protection *types.KubernetesProtectionParams) {
	client, err := initializeClient(ctx)
	if err != nil {
		log.Fatalf("Failed to initialize client: %v", err)
	}

	srcRegID := registrationFor(ctx, client, requireEnv("SRC_CONN_NAME"))

	dataSource, err := client.CreateDataSource(&brsK8s.KubernetesDataSourceConfig{
		ClusterName:                requireEnv("SRC_CLUSTER_NAME"),
		ClusterType:                getEnv("CLUSTER_TYPE", "IKS"),
		ContainerEndpoint:          getEnv("CONTAINER_ENDPOINT", "https://containers.cloud.ibm.com/global"),
		ContainerEndpointType:      "public",
		Authenticator:              iamAuth(),
		KubernetesProtectionParams: protection,
	})
	if err != nil {
		log.Fatalf("Failed to create data source: %v", err)
	}

	group, sdkErr := client.TaskAPI.CreateProtectionGroup(ctx, srcRegID, &types.ProtectionGroupParams{
		Name:            name,
		NumberOfBackups: 1,
		Policy:          &types.Policy{ID: requireEnv("POLICY_ID")},
	}, dataSource)
	if sdkErr != nil {
		log.Fatalf("Failed to create protection group: %v (cause: %v)", sdkErr.Message, sdkErr.Cause)
	}

	fmt.Printf("✓ Protection group created: %s (%s)\n", group.GroupName, group.ProtectionGroupID)
	fmt.Printf("  Cluster-scoped policy: %q\n", protection.ClusterScopedResourceInclusionPolicy)
}

// Example 1: back up every cluster-scoped resource.
func backupIncludeAll(ctx context.Context) {
	fmt.Println("\n=== Example 1: kIncludeAll - back up all cluster-scoped resources ===")

	createProtectionGroup(ctx, uniqueName("cs-include-all"), &types.KubernetesProtectionParams{
		IncludeNamespaces: requireEnv("APP_NAMESPACE"),
		Settings:          &types.ProtectionSetting{CSISnapshot: false},

		ClusterScopedResourceInclusionPolicy: backuprecoveryv1.KubernetesProtectionGroupParams_ClusterScopedResourceInclusionPolicy_Kincludeall,
	})
}

// Example 2: back up no cluster-scoped resources.
func backupExcludeAll(ctx context.Context) {
	fmt.Println("\n=== Example 2: kExcludeAll - back up no cluster-scoped resources ===")

	createProtectionGroup(ctx, uniqueName("cs-exclude-all"), &types.KubernetesProtectionParams{
		IncludeNamespaces: requireEnv("APP_NAMESPACE"),
		Settings:          &types.ProtectionSetting{CSISnapshot: false},

		ClusterScopedResourceInclusionPolicy: backuprecoveryv1.KubernetesProtectionGroupParams_ClusterScopedResourceInclusionPolicy_Kexcludeall,
	})
}

// Example 3: back up only cluster-scoped resources associated with the
// protected namespace, for example a ClusterRoleBinding whose subject is a
// ServiceAccount in that namespace, and the ClusterRole it points to.
func backupDependentOnly(ctx context.Context) {
	fmt.Println("\n=== Example 3: kDependentOnly - back up only what the namespace depends on ===")

	createProtectionGroup(ctx, uniqueName("cs-dependent-only"), &types.KubernetesProtectionParams{
		IncludeNamespaces: requireEnv("APP_NAMESPACE"),
		Settings:          &types.ProtectionSetting{CSISnapshot: false},

		ClusterScopedResourceInclusionPolicy: backuprecoveryv1.KubernetesProtectionGroupParams_ClusterScopedResourceInclusionPolicy_Kdependentonly,
	})
}

// Example 4: kGranularSelection by resource TYPE. Every StorageClass is backed
// up and nothing else cluster-scoped is. Name is the plural resource name.
func backupGranularByType(ctx context.Context) {
	fmt.Println("\n=== Example 4: kGranularSelection - StorageClasses only ===")

	createProtectionGroup(ctx, uniqueName("cs-granular-types"), &types.KubernetesProtectionParams{
		IncludeNamespaces: requireEnv("APP_NAMESPACE"),
		Settings:          &types.ProtectionSetting{CSISnapshot: false},

		ClusterScopedResourceInclusionPolicy: backuprecoveryv1.KubernetesProtectionGroupParams_ClusterScopedResourceInclusionPolicy_Kgranularselection,
		// Required with kGranularSelection, rejected with any other policy.
		ClusterScopedSelectedResources: []types.ClusterScopedSelectedResource{
			{Name: "storageclasses"},
		},
	})
}

// Example 5: kGranularSelection by INSTANCE. Two named ClusterRoles plus every
// StorageClass. Kind and ApiGroup are optional. Add Id (the BRS entity ID
// shown by Example 7) to an instance if you have it.
func backupGranularByInstance(ctx context.Context) {
	fmt.Println("\n=== Example 5: kGranularSelection - specific ClusterRoles + StorageClasses ===")

	createProtectionGroup(ctx, uniqueName("cs-granular-instances"), &types.KubernetesProtectionParams{
		IncludeNamespaces: requireEnv("APP_NAMESPACE"),
		Settings:          &types.ProtectionSetting{CSISnapshot: false},

		ClusterScopedResourceInclusionPolicy: backuprecoveryv1.KubernetesProtectionGroupParams_ClusterScopedResourceInclusionPolicy_Kgranularselection,
		ClusterScopedSelectedResources: []types.ClusterScopedSelectedResource{
			{
				Name:     "clusterroles",
				Kind:     "ClusterRole",
				ApiGroup: rbacAPIGroup,
				ResourceList: []types.ResourceInstance{
					{Name: "view"},
					{Name: "edit"},
				},
			},
			{Name: "storageclasses", Kind: "StorageClass", ApiGroup: "storage.k8s.io"},
		},
	})
}

// Example 6: leave the policy unset and let the server decide.
func backupDefaultPolicy(ctx context.Context) {
	fmt.Println("\n=== Example 6: policy omitted - server default ===")

	createProtectionGroup(ctx, uniqueName("cs-default"), &types.KubernetesProtectionParams{
		IncludeNamespaces: requireEnv("APP_NAMESPACE"),
		Settings:          &types.ProtectionSetting{CSISnapshot: false},
		// ClusterScopedResourceInclusionPolicy intentionally not set.
	})
}

// ─── INSPECT example ─────────────────────────────────────────────────────────

// Example 7: list what a snapshot contains. Use the snapshot ID and the
// cluster-scoped resources it lists as input to the restore examples.
func inspectSnapshot(ctx context.Context) {
	fmt.Println("\n=== Example 7: GetMetaInfo - what does the snapshot contain? ===")

	client, err := initializeClient(ctx)
	if err != nil {
		log.Fatalf("Failed to initialize client: %v", err)
	}

	metas, sdkErr := client.TaskAPI.GetMetaInfo(ctx, &types.MetaInfoParams{
		GroupID:  requireEnv("GROUP_ID"),
		BackupID: requireEnv("BACKUP_ID"),
	})
	if sdkErr != nil {
		log.Fatalf("Failed to get meta-info: %v", sdkErr)
	}

	for _, m := range metas {
		fmt.Printf("✓ Namespace %s\n", m.Namespace)
		fmt.Printf("  Snapshot ID: %s\n", m.SnapshotID)
		if m.KubernetesParams == nil {
			continue
		}
		fmt.Printf("  Includes cluster-scoped resources: %v\n", m.KubernetesParams.IncludesClusterScopedResources)
		for _, r := range m.KubernetesParams.BackedUpResources {
			if r.IsClusterScoped != nil && *r.IsClusterScoped {
				fmt.Printf("    cluster-scoped: %s/%s\n", deref(r.Kind), deref(r.Name))
			}
		}
	}
}

// ─── RESTORE examples ────────────────────────────────────────────────────────

// snapshotID returns SNAPSHOT_ID, or looks it up for APP_NAMESPACE.
func snapshotID(ctx context.Context, client *migrationv2.Client, groupID, backupID string) string {
	if id := getEnv("SNAPSHOT_ID", ""); id != "" {
		return id
	}
	namespace := requireEnv("APP_NAMESPACE")
	metas, sdkErr := client.TaskAPI.GetMetaInfo(ctx, &types.MetaInfoParams{GroupID: groupID, BackupID: backupID})
	if sdkErr != nil {
		log.Fatalf("Failed to look up the snapshot ID: %v", sdkErr)
	}
	for _, m := range metas {
		if m.Namespace == namespace {
			return m.SnapshotID
		}
	}
	log.Fatalf("No snapshot found for namespace %q in backup %s", namespace, backupID)
	return ""
}

// restoreToTarget is the shared body of examples 8-11. Only
// ClusterScopedResources differs between them; pass nil to restore namespaces
// only.
func restoreToTarget(ctx context.Context, name string, cluster func(*migrationv2.Client, string, string) *types.ClusterScopedResourcesRestoreParams) {
	client, err := initializeClient(ctx)
	if err != nil {
		log.Fatalf("Failed to initialize client: %v", err)
	}

	groupID := requireEnv("GROUP_ID")
	backupID := requireEnv("BACKUP_ID")
	tgtRegID := registrationFor(ctx, client, requireEnv("TGT_CONN_NAME"))

	var clusterScoped *types.ClusterScopedResourcesRestoreParams
	if cluster != nil {
		clusterScoped = cluster(client, groupID, backupID)
	}

	dataSource, err := client.CreateDataSource(&brsK8s.KubernetesDataSourceConfig{
		ClusterName:           requireEnv("TGT_CLUSTER_NAME"),
		ClusterType:           getEnv("CLUSTER_TYPE", "IKS"),
		ContainerEndpoint:     getEnv("CONTAINER_ENDPOINT", "https://containers.cloud.ibm.com/global"),
		ContainerEndpointType: "public",
		Authenticator:         iamAuth(),
		KubernetesRestoreParams: &types.KubernetesRestoreParams{
			RecoverToNewTarget: true,
			IncludeNamespaces:  []string{requireEnv("APP_NAMESPACE")},
			RecoverObjectSpec:  &types.RecoverObjectSpec{UseStorageClassMapping: core.BoolPtr(false)},

			ClusterScopedResources: clusterScoped,
		},
	})
	if err != nil {
		log.Fatalf("Failed to create data source: %v", err)
	}

	restore, sdkErr := client.TaskAPI.RunRestore(ctx, groupID, backupID, tgtRegID, &types.RestoreParams{Name: name}, dataSource)
	if sdkErr != nil {
		log.Fatalf("Failed to start restore: %v (cause: %v)", sdkErr.Message, sdkErr.Cause)
	}
	fmt.Printf("✓ Restore started: %s\n", restore.RestoreID)

	for {
		r, sdkErr := client.TaskAPI.GetRestore(ctx, restore.RestoreID)
		if sdkErr != nil {
			log.Fatalf("Failed to get restore status: %v", sdkErr)
		}
		switch strings.ToLower(r.Status) {
		case "succeeded", "succeededwithwarning":
			fmt.Printf("✓ Restore finished: %s\n", r.Status)
			return
		case "failed", "canceled":
			log.Fatalf("Restore ended with status %s: %v", r.Status, r.Messages)
		}
		time.Sleep(15 * time.Second)
	}
}

// Example 8: restore only the cluster-scoped resources you select. Select by
// ResourceKind + ResourceApiGroup (see Example 7 for what the snapshot holds).
// The SDK looks the rest up (plural name, version, scope) with GetMetaInfo and
// returns an error if the type is not a cluster-scoped resource of the snapshot.
// Selecting individual instances through ResourceList has not been verified.
func restoreSelected(ctx context.Context) {
	fmt.Println("\n=== Example 8: restore only selected cluster-scoped resources ===")

	restoreToTarget(ctx, uniqueName("cs-restore-selected"),
		func(client *migrationv2.Client, groupID, backupID string) *types.ClusterScopedResourcesRestoreParams {
			return &types.ClusterScopedResourcesRestoreParams{
				SnapshotID: snapshotID(ctx, client, groupID, backupID),
				IncludeObjects: &types.K8sObject{
					SelectedResources: []types.ResourceInfo{
						{
							ResourceKind:     "ClusterRole",
							ResourceApiGroup: rbacAPIGroup,
							ResourceList:     []types.ResourceInstance{{Name: "my-app-role"}},
						},
						{
							ResourceKind:     "ClusterRoleBinding",
							ResourceApiGroup: rbacAPIGroup,
							ResourceList:     []types.ResourceInstance{{Name: "my-app-role-binding"}},
						},
					},
				},
			}
		})
}

// Example 9: restore the snapshot's cluster-scoped resources except the ones
// listed.
func restoreExcluding(ctx context.Context) {
	fmt.Println("\n=== Example 9: restore everything except the excluded cluster-scoped resources ===")

	restoreToTarget(ctx, uniqueName("cs-restore-exclude"),
		func(client *migrationv2.Client, groupID, backupID string) *types.ClusterScopedResourcesRestoreParams {
			return &types.ClusterScopedResourcesRestoreParams{
				SnapshotID: snapshotID(ctx, client, groupID, backupID),
				ExcludeObjects: &types.K8sObject{
					SelectedResources: []types.ResourceInfo{
						{
							ResourceKind:     "StorageClass",
							ResourceApiGroup: "storage.k8s.io",
							ResourceList:     []types.ResourceInstance{{Name: "ibmc-vpc-block-5iops-tier"}},
						},
					},
				},
			}
		})
}

// Example 10: SnapshotID alone restores every cluster-scoped resource in that
// snapshot.
func restoreSnapshotOnly(ctx context.Context) {
	fmt.Println("\n=== Example 10: restore all cluster-scoped resources in the snapshot ===")

	restoreToTarget(ctx, uniqueName("cs-restore-snapshot-only"),
		func(client *migrationv2.Client, groupID, backupID string) *types.ClusterScopedResourcesRestoreParams {
			return &types.ClusterScopedResourcesRestoreParams{
				SnapshotID: snapshotID(ctx, client, groupID, backupID),
			}
		})
}

// Example 11: leave ClusterScopedResources unset. Only the namespace-scoped
// objects are restored.
func restoreWithoutClusterScoped(ctx context.Context) {
	fmt.Println("\n=== Example 11: restore namespaces only, no cluster-scoped resources ===")

	restoreToTarget(ctx, uniqueName("cs-restore-none"), nil)
}

// ─── main ────────────────────────────────────────────────────────────────────

func main() {
	fmt.Println("==============================================")
	fmt.Println("Cluster-Scoped Resources Examples")
	fmt.Println("==============================================")

	// Runs without an API key.
	previewRequests()

	if os.Getenv("IBM_API_KEY") == "" {
		fmt.Println("\n⚠️  IBM_API_KEY not set. Skipping backup/restore examples.")
		fmt.Println("To run them, set:")
		fmt.Println("  export IBM_API_KEY='your-api-key'")
		fmt.Println("  export BRS_INSTANCE_CRN='crn:v1:...' RESOURCE_GROUP_ID='...' IBM_REGION='us-east'")
		fmt.Println("  export APP_NAMESPACE='my-app'")
		fmt.Println("  export SRC_CLUSTER_NAME='...' SRC_CONN_NAME='...' POLICY_ID='...'   (examples 1-6)")
		fmt.Println("  export GROUP_ID='...' BACKUP_ID='...'                                (examples 7-11)")
		fmt.Println("  export TGT_CLUSTER_NAME='...' TGT_CONN_NAME='...'                    (examples 8-11)")
		fmt.Println("  export EXAMPLE='4'  (options: 1-11 or all)")
		fmt.Println("\n==============================================")
		fmt.Println("Examples completed!")
		fmt.Println("==============================================")
		return
	}

	ctx := context.Background()
	examples := map[string]func(context.Context){
		"1":  backupIncludeAll,
		"2":  backupExcludeAll,
		"3":  backupDependentOnly,
		"4":  backupGranularByType,
		"5":  backupGranularByInstance,
		"6":  backupDefaultPolicy,
		"7":  inspectSnapshot,
		"8":  restoreSelected,
		"9":  restoreExcluding,
		"10": restoreSnapshotOnly,
		"11": restoreWithoutClusterScoped,
	}

	choice := getEnv("EXAMPLE", "1")
	switch {
	case choice == "all":
		// Backup examples create protection groups; inspect/restore use an existing backup.
		for _, n := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"} {
			examples[n](ctx)
		}
	case examples[choice] != nil:
		examples[choice](ctx)
	default:
		fmt.Printf("\n⚠️  Unknown EXAMPLE=%q. Valid options: 1-11, all\n", choice)
	}

	fmt.Println("\n==============================================")
	fmt.Println("Examples completed!")
	fmt.Println("==============================================")
}
