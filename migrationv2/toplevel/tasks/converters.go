/*******************************************************************************
 * IBM Confidential
 * OCO Source Materials
 * (C) Copyright IBM Corp. 2026 All Rights Reserved.
 * The source code for this program is not  published or otherwise divested of
 * its trade secrets, irrespective of what has been deposited with
 * the U.S. Copyright Office.
 ******************************************************************************/
package tasks

import (
	"fmt"
	"time"

	"github.com/IBM/ibm-backup-recovery-sdk-go/backuprecoveryv1"
	"github.com/IBM/ibm-backup-recovery-sdk-go/migrationv2/common/types"
	"github.com/IBM/ibm-backup-recovery-sdk-go/migrationv2/middlelevel/connectors"
)

// normalizeBackupStatus maps raw BRS ArchivalTargetResult status strings to the
// well-known types.BackupStatus* constants. Unknown values are returned as-is.
func normalizeBackupStatus(raw string) string {
	switch raw {
	case backuprecoveryv1.ArchivalTargetResult_Status_Accepted:
		return types.BackupStatusAccepted
	case backuprecoveryv1.ArchivalTargetResult_Status_Running:
		return types.BackupStatusRunning
	case backuprecoveryv1.ArchivalTargetResult_Status_Paused:
		return types.BackupStatusPaused
	case backuprecoveryv1.ArchivalTargetResult_Status_Canceling:
		return types.BackupStatusCanceling
	case backuprecoveryv1.ArchivalTargetResult_Status_Canceled:
		return types.BackupStatusCanceled
	case backuprecoveryv1.ArchivalTargetResult_Status_Finalizing:
		return types.BackupStatusFinalizing
	case backuprecoveryv1.ArchivalTargetResult_Status_Succeeded:
		return types.BackupStatusSucceeded
	case backuprecoveryv1.ArchivalTargetResult_Status_Succeededwithwarning:
		return types.BackupStatusSucceededWithWarning
	case backuprecoveryv1.ArchivalTargetResult_Status_Failed:
		return types.BackupStatusFailed
	case backuprecoveryv1.ArchivalTargetResult_Status_Missed:
		return types.BackupStatusMissed
	case backuprecoveryv1.ArchivalTargetResult_Status_Onhold:
		return types.BackupStatusOnHold
	case backuprecoveryv1.ArchivalTargetResult_Status_Skipped:
		return types.BackupStatusSkipped
	default:
		return raw
	}
}

// normalizeRestoreStatus maps raw BRS Recovery status strings to the
// well-known types.RestoreStatus* constants. Unknown values are returned as-is.
func normalizeRestoreStatus(raw string) string {
	switch raw {
	case backuprecoveryv1.Recovery_Status_Accepted:
		return types.RestoreStatusAccepted
	case backuprecoveryv1.Recovery_Status_Running:
		return types.RestoreStatusRunning
	case backuprecoveryv1.Recovery_Status_Canceling:
		return types.RestoreStatusCanceling
	case backuprecoveryv1.Recovery_Status_Canceled:
		return types.RestoreStatusCanceled
	case backuprecoveryv1.Recovery_Status_Finalizing:
		return types.RestoreStatusFinalizing
	case backuprecoveryv1.Recovery_Status_Succeeded:
		return types.RestoreStatusSucceeded
	case backuprecoveryv1.Recovery_Status_Succeededwithwarning:
		return types.RestoreStatusSucceededWithWarning
	case backuprecoveryv1.Recovery_Status_Failed:
		return types.RestoreStatusFailed
	case backuprecoveryv1.Recovery_Status_Missed:
		return types.RestoreStatusMissed
	case backuprecoveryv1.Recovery_Status_Onhold:
		return types.RestoreStatusOnHold
	case backuprecoveryv1.Recovery_Status_Legalhold:
		return types.RestoreStatusLegalHold
	case backuprecoveryv1.Recovery_Status_Skipped:
		return types.RestoreStatusSkipped
	default:
		return raw
	}
}

// normalizeRegistrationStatus maps raw BRS AuthenticationStatus strings to the
// well-known types.SourceAuthStatus* constants. Unknown values are returned as-is.
func normalizeRegistrationStatus(raw string) string {
	switch raw {
	case backuprecoveryv1.SourceRegistrationResponseParams_AuthenticationStatus_Pending:
		return types.SourceAuthStatusPending
	case backuprecoveryv1.SourceRegistrationResponseParams_AuthenticationStatus_Scheduled:
		return types.SourceAuthStatusScheduled
	case backuprecoveryv1.SourceRegistrationResponseParams_AuthenticationStatus_Refreshinprogress:
		return types.SourceAuthStatusRefreshInProgress
	case backuprecoveryv1.SourceRegistrationResponseParams_AuthenticationStatus_Finished:
		return types.SourceAuthStatusFinished
	default:
		return raw
	}
}

// buildConnectionResults converts DataSourceConnectionList into a slice of ConnectionResult
func buildConnectionResults(list *backuprecoveryv1.DataSourceConnectionList) []*types.ConnectionResult {
	if list == nil || len(list.Connections) == 0 {
		return []*types.ConnectionResult{}
	}

	results := make([]*types.ConnectionResult, len(list.Connections))

	for i, conn := range list.Connections {
		results[i] = &types.ConnectionResult{
			ConnectionName:    safeString(conn.ConnectionName),
			ConnectionID:      safeString(conn.ConnectionID),
			Type:              safeString(conn.ConnectionEnvType),
			RegistrationToken: safeString(conn.RegistrationToken),
			CreatedAt:         time.Now(),
		}
	}

	return results
}

// buildRegistrationResults converts SourceRegistrations into a slice of RegistrationResult
func buildRegistrationResults(src *backuprecoveryv1.SourceRegistrations) []*types.RegistrationResult {
	if src == nil || src.Registrations == nil || len(src.Registrations) == 0 {
		return []*types.RegistrationResult{}
	}

	results := make([]*types.RegistrationResult, 0, len(src.Registrations))

	for _, reg := range src.Registrations {
		results = append(results, buildSingleRegistrationResult(reg))
	}

	return results
}

// buildSingleRegistrationResult maps a single SourceRegistrationResponseParams to RegistrationResult
func buildSingleRegistrationResult(data backuprecoveryv1.SourceRegistrationResponseParams) *types.RegistrationResult {
	return &types.RegistrationResult{
		RegistrationID: safeInt64(data.ID),
		SourceName:     extractSourceName(data.SourceInfo),
		Status:         normalizeRegistrationStatus(safeString(data.AuthenticationStatus)),
		ConnectionID:   fmt.Sprintf("%d", *data.ConnectionID),
		CreatedAt:      time.Now(),
	}
}

// extractSourceName safely retrieves source name from SourceInfo
func extractSourceName(info *backuprecoveryv1.Object) string {
	if info != nil && info.SourceName != nil {
		return *info.SourceName
	}

	return ""
}

// safeString safely dereferences a string pointer
func safeString(ptr *string) string {
	if ptr != nil {
		return *ptr
	}

	return ""
}

// safeInt64 safely dereferences an int64 pointer
func safeInt64(ptr *int64) int64 {
	if ptr != nil {
		return *ptr
	}

	return 0
}

func convertConnectorResponse(connectorsList []backuprecoveryv1.DataSourceConnector) []*connectors.ConnectorResult {
	results := make([]*connectors.ConnectorResult, 0, len(connectorsList))

	for _, connector := range connectorsList {
		res := &connectors.ConnectorResult{}

		if connector.ConnectionID != nil {
			res.ConnectionID = *connector.ConnectionID
		}

		if connector.ConnectorID != nil {
			res.ConnectorID = *connector.ConnectorID
		}

		res.Status = getStatus(&connector)

		results = append(results, res)
	}

	return results
}

func getStatus(connector *backuprecoveryv1.DataSourceConnector) string {
	if connector == nil || connector.ConnectivityStatus == nil {
		return "Unknown"
	}

	if *connector.ConnectivityStatus.IsConnected {
		return "Healthy"
	}

	return "Unhealthy"
}
