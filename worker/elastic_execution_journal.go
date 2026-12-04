package main

import (
	"ai-cluster/protocol"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

const maxElasticJournalRecordBytes = protocol.MaxInferenceResultJSONBytes + 4096

var errElasticExecutionAlreadyClaimed = errors.New("elastic execution already claimed")

var errElasticJournalConflict = errors.New("elastic execution journal conflict")

type elasticExecutionClaimRecord struct {
	Version          int       `json:"version"`
	JobID            string    `json:"job_id"`
	WorkerID         string    `json:"worker_id"`
	PlanSHA256       string    `json:"plan_sha256"`
	AssignmentSHA256 string    `json:"assignment_sha256"`
	Role             string    `json:"role"`
	ExpiresAt        time.Time `json:"expires_at"`
	ClaimedAt        time.Time `json:"claimed_at"`
}

type elasticExecutionJournal struct {
	mu sync.Mutex

	dir   string
	claim elasticExecutionClaimRecord
}

// Windows file Sync is performed below.
//
// Full directory-entry durability across power loss
// still requires Windows-specific qualification.
// Never activate automatic redispatch based solely
// on the absence of a local claim.
func syncElasticJournalDirectory(dir string) error {

	if runtime.GOOS == "windows" {
		return nil
	}

	f, err := os.Open(dir)

	if err != nil {
		return err
	}

	defer f.Close()

	return f.Sync()
}

// Exclusive creation is intentional.
//
// If a crash leaves a partial file, it must remain
// present and prevent execution or ambiguous replay.
// Never delete or replace a failed claim automatically.
func writeElasticJournalExclusive(
	path string,
	payload []byte,
) error {

	if len(payload) == 0 ||
		len(payload) > maxElasticJournalRecordBytes {

		return fmt.Errorf("invalid elastic journal record size")
	}

	file, err := os.OpenFile(
		path,
		os.O_WRONLY|os.O_CREATE|os.O_EXCL,
		0600,
	)

	if err != nil {
		return err
	}

	n, writeErr := file.Write(payload)

	if writeErr == nil && n != len(payload) {
		writeErr = io.ErrShortWrite
	}

	var syncErr error

	if writeErr == nil {
		syncErr = file.Sync()
	}

	closeErr := file.Close()

	if err := errors.Join(
		writeErr, syncErr, closeErr,
	); err != nil {
		return err
	}

	return syncElasticJournalDirectory(
		filepath.Dir(path),
	)
}

func readElasticJournalRecord(
	path string,
) ([]byte, error) {

	info, err := os.Lstat(path)

	if err != nil {
		return nil, err
	}

	if !info.Mode().IsRegular() ||
		info.Size() <= 0 ||
		info.Size() > int64(maxElasticJournalRecordBytes) {

		return nil, fmt.Errorf("invalid elastic journal file")
	}

	file, err := os.Open(path)

	if err != nil {
		return nil, err
	}

	defer file.Close()

	data, err := io.ReadAll(
		io.LimitReader(
			file,
			int64(maxElasticJournalRecordBytes)+1,
		),
	)

	if err != nil {
		return nil, err
	}

	if len(data) == 0 ||
		len(data) > maxElasticJournalRecordBytes {

		return nil, fmt.Errorf("invalid elastic journal payload")
	}

	return data, nil
}

func decodeElasticJournalRecord(
	data []byte,
	destination any,
) error {

	decoder := json.NewDecoder(
		bytes.NewReader(data),
	)

	decoder.DisallowUnknownFields()

	if err := decoder.Decode(destination); err != nil {
		return err
	}

	if decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("trailing elastic journal content")
	}

	return nil
}

// An existing directory is a consumed execution claim,
// even when claim.json is missing or unreadable.
//
// This prevents an interrupted claim from being
// silently treated as an unexecuted assignment.
func newElasticExecutionClaim(
	dataDir string,
	master string,
	nodeID string,
	job *protocol.Job,
	now time.Time,
) (*elasticExecutionJournal, error) {

	if dataDir == "" ||
		master == "" ||
		now.IsZero() ||
		job == nil ||
		job.Elastic == nil ||
		!protocol.ValidDistributedInferenceNodeID(nodeID) ||
		!protocol.ValidDistributedInferenceToken(job.ID) ||
		!protocol.ValidDistributedInferenceToken(
			job.Elastic.PlanSHA256,
		) ||
		job.WorkerID != nodeID ||
		job.Status != protocol.JobDispatched ||
		!now.Before(job.ExpiresAt) {

		return nil, fmt.Errorf("invalid elastic execution claim")
	}

	switch job.Type {

	case protocol.JobElasticInference:

		if job.Elastic.Role !=
			protocol.ElasticComputeRoleCoordinator {

			return nil, errElasticJournalConflict
		}

	case protocol.JobElasticRPCParticipant:

		if job.Elastic.Role !=
			protocol.ElasticComputeRoleParticipant {

			return nil, errElasticJournalConflict
		}

	default:

		return nil, errElasticJournalConflict
	}

	// Store only the assignment fingerprint, not
	// RPC credentials or the full inference request.
	assignment, err := json.Marshal(job)

	if err != nil {
		return nil, err
	}

	digest := sha256.Sum256(assignment)

	root := filepath.Join(
		jobStorageDir(dataDir, master, nodeID),
		"elastic-v2",
	)

	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}

	dir := filepath.Join(root, job.ID)

	// Atomic exclusion against another local
	// execution attempting to claim the same job.
	if err := os.Mkdir(dir, 0700); err != nil {

		if os.IsExist(err) {
			return nil, errElasticExecutionAlreadyClaimed
		}

		return nil, err
	}

	if err := syncElasticJournalDirectory(root); err != nil {
		return nil, err
	}

	claim := elasticExecutionClaimRecord{
		Version:          protocol.ElasticComputeProtocolVersion,
		JobID:            job.ID,
		WorkerID:         nodeID,
		PlanSHA256:       job.Elastic.PlanSHA256,
		AssignmentSHA256: hex.EncodeToString(digest[:]),
		Role:             job.Elastic.Role,
		ExpiresAt:        job.ExpiresAt.UTC(),
		ClaimedAt:        now.UTC(),
	}

	payload, err := json.Marshal(&claim)

	if err != nil {
		return nil, err
	}

	if err := writeElasticJournalExclusive(
		filepath.Join(dir, "claim.json"),
		payload,
	); err != nil {

		return nil, err
	}

	return &elasticExecutionJournal{
		dir:   dir,
		claim: claim,
	}, nil
}

func elasticJournalTerminalAction(action string) bool {

	switch action {

	case protocol.ElasticControlFinish,
		protocol.ElasticControlFailed,
		protocol.ElasticControlStopped:

		return true

	default:

		return false
	}
}

func (j *elasticExecutionJournal) intentPath(
	action string,
) string {

	return filepath.Join(
		j.dir, action+".intent.json",
	)
}

func (j *elasticExecutionJournal) ackPath(
	action string,
) string {

	return filepath.Join(
		j.dir, action+".ack.json",
	)
}

func elasticJournalRecordExists(
	path string,
) (bool, error) {

	_, err := os.Lstat(path)

	if os.IsNotExist(err) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	return true, nil
}

func (j *elasticExecutionJournal) validateRequest(
	request protocol.ElasticControlRequest,
) error {

	if err := protocol.ValidateElasticControlRequest(
		&request,
	); err != nil {

		return err
	}

	if request.JobID != j.claim.JobID ||
		request.PlanSHA256 != j.claim.PlanSHA256 {

		return errElasticJournalConflict
	}

	if request.Action == protocol.ElasticControlFinish &&
		j.claim.Role != protocol.ElasticComputeRoleCoordinator {

		return errElasticJournalConflict
	}

	return nil
}

func (j *elasticExecutionJournal) persistIntent(
	request protocol.ElasticControlRequest,
	payload []byte,
) error {

	action := request.Action

	existing, err := readElasticJournalRecord(
		j.intentPath(action),
	)

	if err == nil {

		if !bytes.Equal(existing, payload) {
			return errElasticJournalConflict
		}

		return nil
	}

	if !os.IsNotExist(err) {
		return err
	}

	var incompatible []string

	switch action {

	case protocol.ElasticControlFinish:

		incompatible = []string{
			protocol.ElasticControlFailed,
			protocol.ElasticControlStopped,
		}

	case protocol.ElasticControlFailed:

		incompatible = []string{
			protocol.ElasticControlFinish,
			protocol.ElasticControlStopped,
		}
	}

	for _, previous := range incompatible {

		exists, err := elasticJournalRecordExists(
			j.intentPath(previous),
		)

		if err != nil {
			return err
		}

		if exists {
			return errElasticJournalConflict
		}
	}

	if action == protocol.ElasticControlStopped {

		// If a terminal result or failure has already
		// been submitted, its stop authorization must
		// have been acknowledged before stopped.
		for _, previous := range []string{
			protocol.ElasticControlFinish,
			protocol.ElasticControlFailed,
		} {

			exists, err := elasticJournalRecordExists(
				j.intentPath(previous),
			)

			if err != nil {
				return err
			}

			if !exists {
				continue
			}

			priorData, err := readElasticJournalRecord(
				j.intentPath(previous),
			)

			if err != nil {
				return err
			}

			var priorRequest protocol.ElasticControlRequest

			if err := decodeElasticJournalRecord(
				priorData, &priorRequest,
			); err != nil {

				return err
			}

			if priorRequest.Action != previous {
				return errElasticJournalConflict
			}

			if err := j.validateRequest(
				priorRequest,
			); err != nil {

				return err
			}

			ack, err := j.loadAck(priorRequest)

			if err != nil {
				return err
			}

			if ack == nil || !ack.Stop {
				return errElasticJournalConflict
			}
		}
	}

	return writeElasticJournalExclusive(
		j.intentPath(action),
		payload,
	)
}

func (j *elasticExecutionJournal) loadAck(
	request protocol.ElasticControlRequest,
) (*protocol.ElasticControlResponse, error) {

	data, err := readElasticJournalRecord(
		j.ackPath(request.Action),
	)

	if os.IsNotExist(err) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var ack protocol.ElasticControlResponse

	if err := decodeElasticJournalRecord(
		data, &ack,
	); err != nil {

		return nil, err
	}

	if err := validateElasticControlResponse(
		request, ack,
	); err != nil {

		return nil, err
	}

	if !ack.Stop {
		return nil, errElasticJournalConflict
	}

	return &ack, nil
}

// This wrapper is valid only for a fresh execution
// claim held by this process.
//
// Recovery of a previous process must use a separate
// recovery protocol. A journal file is not evidence
// that the previous process tree has stopped.
func (j *elasticExecutionJournal) wrapTransport(
	next elasticControlTransport,
) elasticControlTransport {

	return func(
		ctx context.Context,
		request protocol.ElasticControlRequest,
	) (protocol.ElasticControlResponse, error) {

		var empty protocol.ElasticControlResponse

		if j == nil || next == nil || ctx == nil {
			return empty, errElasticJournalConflict
		}

		if err := j.validateRequest(request); err != nil {
			return empty, err
		}

		if !elasticJournalTerminalAction(request.Action) {

			return next(ctx, request)
		}

		j.mu.Lock()

		defer j.mu.Unlock()

		payload, err := json.Marshal(&request)

		if err != nil {
			return empty, err
		}

		// Write-ahead intent: no network transmission
		// before the terminal request is persisted.
		if err := j.persistIntent(
			request, payload,
		); err != nil {

			return empty, err
		}

		ack, err := j.loadAck(request)

		if err != nil {
			return empty, err
		}

		if ack != nil {

			// First recorded response remains immutable.
			// It is not a fresh query of global state.
			return *ack, nil
		}

		response, err := next(ctx, request)

		if err != nil {

			// Intention remains available for recovery.
			return empty, err
		}

		if err := validateElasticControlResponse(
			request, response,
		); err != nil {

			return empty, err
		}

		if !response.Stop {
			return empty, errElasticJournalConflict
		}

		responseData, err := json.Marshal(&response)

		if err != nil {
			return empty, err
		}

		if err := writeElasticJournalExclusive(
			j.ackPath(request.Action),
			responseData,
		); err != nil {

			// Master may already have committed.
			// Do not replace the existing intention.
			return empty, err
		}

		return response, nil
	}
}

// Deliberately not connected to remoteJobs.
//
// The caller must own exclusive Worker reservation,
// availability admission and maintenance access.
//
// OS cleanup proof and recovered-session handling
// are required before production activation.
func (n *NetworkManager) executeJournaledElasticAssignment(
	parent context.Context,
	dataDir string,
	master string,
	nodeID string,
	job *protocol.Job,
	limits protocol.ElasticComputeLimits,
	policy *protocol.ElasticRuntimePolicy,
	transport elasticControlTransport,
) (elasticControlledExecutionOutcome, error) {

	var empty elasticControlledExecutionOutcome

	if n == nil ||
		parent == nil ||
		parent.Err() != nil ||
		policy == nil ||
		transport == nil {

		return empty, errElasticJournalConflict
	}

	now := time.Now()

	if err := validateElasticCUDAJobAssignment(
		job, nodeID, limits, now,
	); err != nil {

		return empty, err
	}

	journal, err := newElasticExecutionClaim(
		dataDir,
		master,
		nodeID,
		job,
		now,
	)

	if err != nil {
		return empty, err
	}

	return n.executeControlledElasticAssignment(
		parent,
		dataDir,
		nodeID,
		job,
		limits,
		policy,
		journal.wrapTransport(transport),
		journal.recordLocalClean,
	)
}
