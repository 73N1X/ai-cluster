package main

import (
	"ai-cluster/protocol"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const elasticCleanupEvidenceFilename = "local-clean.json"

// Called only by the owner of a fresh execution claim,
// after the execution lifecycle reports local cleanup.
//
// This is persisted executor evidence, not independent
// proof of cleanup for an unknown recovered execution.
func (j *elasticExecutionJournal) recordLocalClean() error {

	if j == nil {
		return errElasticJournalConflict
	}

	j.mu.Lock()
	defer j.mu.Unlock()

	payload, err := json.Marshal(&j.claim)
	if err != nil {
		return err
	}

	return writeElasticJournalExclusive(
		filepath.Join(j.dir, elasticCleanupEvidenceFilename),
		payload,
	)
}

func (j *elasticExecutionJournal) hasLocalClean() (bool, error) {

	expected, err := json.Marshal(&j.claim)
	if err != nil {
		return false, err
	}

	actual, err := readElasticJournalRecord(
		filepath.Join(j.dir, elasticCleanupEvidenceFilename),
	)

	if os.IsNotExist(err) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	if !bytes.Equal(expected, actual) {
		return false, errElasticJournalConflict
	}

	return true, nil
}

func elasticJournalDirectory(path string) error {

	info, err := os.Lstat(path)
	if err != nil {
		return err
	}

	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errElasticJournalConflict
	}

	return nil
}

// Loading a claim permits inspection only.
// It never grants permission to execute the assignment.
func loadRecoveredElasticJournal(
	dir string,
) (*elasticExecutionJournal, error) {

	if err := elasticJournalDirectory(dir); err != nil {
		return nil, err
	}

	payload, err := readElasticJournalRecord(
		filepath.Join(dir, "claim.json"),
	)
	if err != nil {
		return nil, err
	}

	var claim elasticExecutionClaimRecord

	if err := decodeElasticJournalRecord(
		payload, &claim,
	); err != nil {
		return nil, err
	}

	if claim.Version != protocol.ElasticComputeProtocolVersion ||
		claim.JobID != filepath.Base(dir) ||
		!protocol.ValidDistributedInferenceToken(claim.JobID) ||
		!protocol.ValidDistributedInferenceToken(claim.PlanSHA256) ||
		!protocol.ValidDistributedInferenceToken(claim.AssignmentSHA256) ||
		!protocol.ValidDistributedInferenceNodeID(claim.WorkerID) ||
		claim.ClaimedAt.IsZero() ||
		!claim.ClaimedAt.Before(claim.ExpiresAt) {

		return nil, errElasticJournalConflict
	}

	switch claim.Role {

	case protocol.ElasticComputeRoleCoordinator,
		protocol.ElasticComputeRoleParticipant:

	default:
		return nil, errElasticJournalConflict
	}

	canonical, err := json.Marshal(&claim)
	if err != nil {
		return nil, err
	}

	if !bytes.Equal(canonical, payload) {
		return nil, errElasticJournalConflict
	}

	return &elasticExecutionJournal{
		dir:   dir,
		claim: claim,
	}, nil
}

func (j *elasticExecutionJournal) readIntent(
	action string,
) (*protocol.ElasticControlRequest, error) {

	if !elasticJournalTerminalAction(action) {
		return nil, errElasticJournalConflict
	}

	data, err := readElasticJournalRecord(
		j.intentPath(action),
	)

	if os.IsNotExist(err) {

		exists, checkErr := elasticJournalRecordExists(
			j.ackPath(action),
		)

		if checkErr != nil {
			return nil, checkErr
		}

		if exists {
			return nil, errElasticJournalConflict
		}

		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var request protocol.ElasticControlRequest

	if err := decodeElasticJournalRecord(
		data, &request,
	); err != nil {
		return nil, err
	}

	if request.Action != action {
		return nil, errElasticJournalConflict
	}

	if err := j.validateRequest(request); err != nil {
		return nil, err
	}

	canonical, err := json.Marshal(&request)
	if err != nil {
		return nil, err
	}

	if !bytes.Equal(canonical, data) {
		return nil, errElasticJournalConflict
	}

	return &request, nil
}

// A resolved local journal requires persisted cleanup
// evidence and a valid stopped acknowledgement.
//
// Global finalization is not required for this local
// classification. Master leases remain authoritative.
func (j *elasticExecutionJournal) resolved() (bool, error) {

	clean, err := j.hasLocalClean()
	if err != nil {
		return false, err
	}

	requests := make(map[string]*protocol.ElasticControlRequest)
	acks := make(map[string]*protocol.ElasticControlResponse)

	for _, action := range []string{
		protocol.ElasticControlFinish,
		protocol.ElasticControlFailed,
		protocol.ElasticControlStopped,
	} {

		request, err := j.readIntent(action)
		if err != nil {
			return false, err
		}

		if request == nil {
			continue
		}

		requests[action] = request

		ack, err := j.loadAck(*request)
		if err != nil {
			return false, err
		}

		acks[action] = ack
	}

	if requests[protocol.ElasticControlFinish] != nil &&
		requests[protocol.ElasticControlFailed] != nil {

		return false, errElasticJournalConflict
	}

	if requests[protocol.ElasticControlStopped] == nil {
		return false, nil
	}

	for _, action := range []string{
		protocol.ElasticControlFinish,
		protocol.ElasticControlFailed,
	} {

		if requests[action] != nil && acks[action] == nil {
			return false, errElasticJournalConflict
		}
	}

	stopped := acks[protocol.ElasticControlStopped]

	return clean && stopped != nil && stopped.Stop, nil
}

// Inspect all elastic journal namespaces in this Worker
// data directory. Expired claims are never discarded.
//
// Must run under exclusive execution/recovery ownership.
// The startup integration will establish that ownership.
func elasticLocalQuarantineRequired(
	dataDir string,
) (bool, error) {

	if dataDir == "" {
		return true, errElasticJournalConflict
	}

	root := filepath.Join(dataDir, "jobs")

	if err := elasticJournalDirectory(root); err != nil {

		if os.IsNotExist(err) {
			return false, nil
		}

		return true, err
	}

	namespaces, err := os.ReadDir(root)
	if err != nil {
		return true, err
	}

	for _, namespace := range namespaces {

		if namespace.Type()&os.ModeSymlink != 0 {
			return true, errElasticJournalConflict
		}

		if !namespace.IsDir() {
			continue
		}

		elasticRoot := filepath.Join(
			root,
			namespace.Name(),
			"elastic-v2",
		)

		if err := elasticJournalDirectory(elasticRoot); err != nil {

			if os.IsNotExist(err) {
				continue
			}

			return true, err
		}

		claims, err := os.ReadDir(elasticRoot)
		if err != nil {
			return true, err
		}

		for _, entry := range claims {

			journal, err := loadRecoveredElasticJournal(
				filepath.Join(elasticRoot, entry.Name()),
			)

			if err != nil {
				return true, err
			}

			resolved, err := journal.resolved()

			if err != nil {
				return true, err
			}

			if !resolved {
				return true, nil
			}
		}
	}

	return false, nil
}

func refreshElasticQuarantine(
	dataDir string,
	availability *availabilityController,
) error {

	if availability == nil {
		return errElasticJournalConflict
	}

	blocked, err := elasticLocalQuarantineRequired(dataDir)

	if !availability.SetBlock(
		availabilityElasticQuarantine,
		blocked || err != nil,
	) {

		return errors.Join(
			errElasticJournalConflict,
			err,
		)
	}

	if blocked || err != nil {

		return errors.Join(
			fmt.Errorf(
				"unresolved elastic execution journal",
			),
			errElasticLocalCleanupUnconfirmed,
			err,
		)
	}

	return nil
}
