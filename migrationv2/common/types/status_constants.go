/*******************************************************************************
 * IBM Confidential
 * OCO Source Materials
 * (C) Copyright IBM Corp. 2026 All Rights Reserved.
 * The source code for this program is not  published or otherwise divested of
 * its trade secrets, irrespective of what has been deposited with
 * the U.S. Copyright Office.
 ******************************************************************************/
package types

// ---------------------------------------------------------------------------
// Restore (Recovery) Status
// Source: Recovery.Status, KubernetesRecoveryObjectParams.Status
// ---------------------------------------------------------------------------

const (
	RestoreStatusAccepted             = "Accepted"
	RestoreStatusRunning              = "Running"
	RestoreStatusCanceling            = "Canceling"
	RestoreStatusCanceled             = "Canceled"
	RestoreStatusFinalizing           = "Finalizing"
	RestoreStatusSucceeded            = "Succeeded"
	RestoreStatusSucceededWithWarning = "SucceededWithWarning"
	RestoreStatusFailed               = "Failed"
	RestoreStatusMissed               = "Missed"
	RestoreStatusOnHold               = "OnHold"
	RestoreStatusLegalHold            = "LegalHold"
	RestoreStatusSkipped              = "Skipped"
)

// ---------------------------------------------------------------------------
// Source Registration Authentication Status
// Source: SourceRegistrationResponseParams.AuthenticationStatus
// ---------------------------------------------------------------------------

const (
	SourceAuthStatusPending           = "Pending"
	SourceAuthStatusScheduled         = "Scheduled"
	SourceAuthStatusRefreshInProgress = "RefreshInProgress"
	SourceAuthStatusFinished          = "Finished"
)

// ---------------------------------------------------------------------------
// Backup Run Status
// Source: ProtectionGroupRun → ArchivalInfo.ArchivalTargetResults[0].Status
//         (base SDK: ArchivalTargetResult_Status_*)
// ---------------------------------------------------------------------------

const (
	BackupStatusAccepted             = "Accepted"
	BackupStatusRunning              = "Running"
	BackupStatusPaused               = "Paused"
	BackupStatusCanceling            = "Canceling"
	BackupStatusCanceled             = "Canceled"
	BackupStatusFinalizing           = "Finalizing"
	BackupStatusSucceeded            = "Succeeded"
	BackupStatusSucceededWithWarning = "SucceededWithWarning"
	BackupStatusFailed               = "Failed"
	BackupStatusMissed               = "Missed"
	BackupStatusOnHold               = "OnHold"
	BackupStatusSkipped              = "Skipped"
)
