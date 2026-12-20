// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

var prepareConfigRestoreSnapshotsFn = configrestore.PrepareSnapshots
var persistConfigRestoreJournalIntentFn = configrestore.PersistJournalIntent
var executeConfigRestoreTransactionFn = configrestore.ExecuteConfigSetTransaction
var inspectLiveConfigRestoreSetFn = inspectDryRunConfigRestoreSet

type configRestoreLiveSetRequest struct {
	Materialized    *configrestore.MaterializedSet
	TransactionRoot string
	Lineage         configrestore.JournalLineage
	Registry        configrestore.RegistryMutator
	Observer        configrestore.TransactionObserver
	Ready           func(*configrestore.PreparedSet)
	Boundary        configrestore.HostBoundary
}

type configRestoreSetOutcome struct {
	Status      planner.TerminalStatus
	Reason      *planner.ResolutionReason
	Err         error
	CanContinue bool
	Prepared    *configrestore.PreparedSet
	// Refusal is the bounded cause of a desktop refusal that the set raised while
	// it was prepared; it shows in the resolution message and the item errors.
	Refusal string
}

func executeLiveConfigRestoreSet(ctx context.Context, request configRestoreLiveSetRequest) configRestoreSetOutcome {
	prepared, err := prepareConfigRestoreSnapshotsFn(ctx, configrestore.SnapshotRequest{
		Set: request.Materialized, TransactionRoot: request.TransactionRoot, RegistryReader: request.Registry,
		Boundary: request.Boundary,
	})
	if err != nil {
		return prepareFailedConfigRestoreSet(err)
	}
	if preparedConfigRestoreAlreadyCurrent(prepared) {
		reason := planner.ReasonAlreadyUpToDate
		return configRestoreSetOutcome{
			Status: planner.StatusSkipped, Reason: &reason, CanContinue: true, Prepared: prepared,
		}
	}

	intent, err := persistConfigRestoreJournalIntentFn(ctx, configrestore.JournalIntentRequest{
		Prepared: prepared, TransactionRoot: request.TransactionRoot, Lineage: request.Lineage,
	})
	if err != nil {
		return failedConfigRestoreSet(planner.ReasonJournalIntentFailed, err, false, prepared)
	}
	if request.Ready != nil {
		request.Ready(prepared)
	}
	transaction, transactionErr := executeConfigRestoreTransactionFn(ctx, configrestore.TransactionRequest{
		Prepared: prepared, Intent: intent, Registry: request.Registry, Observer: request.Observer,
		Boundary: request.Boundary,
	})
	if transaction == nil {
		return failedConfigRestoreSet(planner.ReasonCommitFailed, transactionErr, false, prepared)
	}
	status := publicConfigRestoreTransactionStatus(transaction.Status())
	var reason *planner.ResolutionReason
	if transaction.Reason() != "" {
		value := planner.ResolutionReason(transaction.Reason())
		reason = &value
	}
	return configRestoreSetOutcome{
		Status: status, Reason: reason, Err: transactionErr,
		CanContinue: transaction.CanContinue(), Prepared: prepared,
	}
}

func failedConfigRestoreSet(
	reason planner.ResolutionReason,
	err error,
	canContinue bool,
	prepared *configrestore.PreparedSet,
) configRestoreSetOutcome {
	return configRestoreSetOutcome{
		Status: planner.StatusFailed, Reason: &reason, Err: err,
		CanContinue: canContinue, Prepared: prepared,
	}
}

// prepareFailedConfigRestoreSet classifies a failure to prepare a set. A desktop
// backend refusal wrote nothing to any target, so it is not a backup failure: the
// set is skipped under the reason that classifyConfigRestoreDesktopFailure gives,
// with the cause in the message. Any other preparation failure is a backup failure.
func prepareFailedConfigRestoreSet(err error) configRestoreSetOutcome {
	failure, ok := classifyConfigRestoreDesktopFailure(err)
	if !ok {
		return failedConfigRestoreSet(planner.ReasonBackupFailed, err, true, nil)
	}
	return configRestoreSetOutcome{
		Status: planner.StatusSkipped, Reason: &failure.Reason, Err: failure.Err, CanContinue: true,
		Refusal: failure.Cause,
	}
}

func preparedConfigRestoreAlreadyCurrent(prepared *configrestore.PreparedSet) bool {
	actions := prepared.Actions()
	if len(actions) == 0 {
		return true
	}
	for _, action := range actions {
		prior := action.Prior()
		desired := action.Desired()
		if prior.Kind != desired.Kind || prior.Digest != desired.Digest {
			return false
		}
	}
	return true
}

func publicConfigRestoreTransactionStatus(status configrestore.TransactionStatus) planner.TerminalStatus {
	switch status {
	case configrestore.TransactionRestored:
		return planner.StatusRestored
	case configrestore.TransactionRolledBack:
		return planner.StatusRolledBack
	case configrestore.TransactionRollbackFailed:
		return planner.StatusRollbackFailed
	default:
		return planner.StatusFailed
	}
}
