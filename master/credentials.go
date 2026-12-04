package main

import (
	"ai-cluster/protocol"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
)

func generateSecret() (string, error) {
	raw := make([]byte, 32)

	if _, err := rand.Read(raw); err != nil {
		return "", err
	}

	return hex.EncodeToString(raw), nil
}

func hashSecret(secret string) string {
	hash := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(hash[:])
}

func bearerToken(r *http.Request) string {
	value := r.Header.Get("Authorization")

	if !strings.HasPrefix(value, "Bearer ") {
		return ""
	}

	secret := strings.TrimPrefix(value, "Bearer ")

	if len(secret) != 64 {
		return ""
	}

	if _, err := hex.DecodeString(secret); err != nil {
		return ""
	}

	return secret
}

func apiError(w http.ResponseWriter, status int, msg string) {
	respond(w, status, map[string]string{"error": msg})
}

func createInvitation(w http.ResponseWriter, r *http.Request) {
	code, err := generateSecret()
	if err != nil {
		apiError(w, 500, "secret generation failed")
		return
	}

	now := time.Now().UTC()
	expires := now.Add(24 * time.Hour)

	_, err = db.ExecContext(r.Context(),
		`INSERT INTO invitations
        (code_hash, created_at, expires_at)
        VALUES (?, ?, ?)`,
		hashSecret(code), now.Unix(), expires.Unix(),
	)

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	w.Header().Set("Cache-Control", "no-store")

	respond(w, 201, map[string]any{
		"invitation": code,
		"expires_at": expires,
		"single_use": true,
	})
}

func enrollNode(w http.ResponseWriter, r *http.Request) {
	invitation := bearerToken(r)

	if invitation == "" {
		apiError(w, 401, "invalid invitation")
		return
	}

	node, ok := decodeNode(w, r)
	if !ok {
		return
	}

	if err := validateComputeTelemetry(&node); err != nil {
		node.Compute = nil
	}

	credential, err := generateSecret()
	if err != nil {
		apiError(w, 500, "secret generation failed")
		return
	}

	now := time.Now().UTC()

	node.Registered = now
	node.LastSeen = now
	node.Address = ""

	payload, err := json.Marshal(node)
	if err != nil {
		apiError(w, 500, "encoding failed")
		return
	}

	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		apiError(w, 500, "storage error")
		return
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(r.Context(),
		`UPDATE invitations SET used_at = ?
         WHERE code_hash = ?
         AND used_at IS NULL
         AND expires_at > ?`,
		now.Unix(), hashSecret(invitation), now.Unix(),
	)

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	affected, err := result.RowsAffected()
	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	if affected != 1 {
		apiError(w, 401, "invalid or expired invitation")
		return
	}

	var existing int

	err = tx.QueryRowContext(r.Context(),
		`SELECT COUNT(*) FROM nodes WHERE id = ?`,
		node.ID,
	).Scan(&existing)

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	if existing != 0 {
		apiError(w, 409, "node already enrolled")
		return
	}

	_, err = tx.ExecContext(r.Context(),
		`INSERT INTO nodes
        (id, payload, credential_hash,
         registered_at, last_seen, revoked)
        VALUES (?, ?, ?, ?, ?, 0)`,
		node.ID, string(payload),
		hashSecret(credential),
		now.Unix(), now.Unix(),
	)

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	if err := tx.Commit(); err != nil {
		apiError(w, 500, "storage error")
		return
	}

	w.Header().Set("Cache-Control", "no-store")

	respond(w, 201, map[string]any{
		"status":            "enrolled",
		"node_id":           node.ID,
		"worker_token":      credential,
		"heartbeat_seconds": 5,
		"timeout_seconds":   20,
	})
}

func authenticatedHeartbeat(
	w http.ResponseWriter,
	r *http.Request,
) {
	credential := bearerToken(r)

	if credential == "" {
		apiError(w, 401, "invalid credential")
		return
	}

	node, ok := decodeNode(w, r)
	if !ok {
		return
	}

	if err := validateComputeTelemetry(&node); err != nil {
		node.Compute = nil
	}

	hash := hashSecret(credential)

	var registered int64

	err := db.QueryRowContext(r.Context(),
		`SELECT registered_at FROM nodes
         WHERE id = ? AND credential_hash = ?
         AND revoked = 0`,
		node.ID, hash,
	).Scan(&registered)

	if errors.Is(err, sql.ErrNoRows) {
		apiError(w, 401, "invalid or revoked credential")
		return
	}

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	node.Registered = time.Unix(registered, 0).UTC()
	node.LastSeen = time.Now().UTC()
	node.Address = ""

	if err := validateNetworkTelemetry(&node); err != nil {
		log.Printf("Node network telemetry rejected: %v", err)

		apiError(w, 400, err.Error())
		return
	}

	payload, err := json.Marshal(node)
	if err != nil {
		apiError(w, 500, "encoding failed")
		return
	}

	result, err := db.ExecContext(r.Context(),
		`UPDATE nodes SET payload = ?, last_seen = ?
         WHERE id = ? AND credential_hash = ?
         AND revoked = 0`,
		string(payload),
		node.LastSeen.Unix(),
		node.ID, hash,
	)

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	affected, err := result.RowsAffected()
	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	if affected != 1 {
		apiError(w, 401, "invalid or revoked credential")
		return
	}

	job, err := dispatchJob(
		r.Context(), node, hash,
	)

	if err != nil {
		apiError(w, 500, "job dispatch failed")
		return
	}

	w.Header().Set("Cache-Control", "no-store")

	respond(w, 200, protocol.HeartbeatResponse{
		Status: "ok",
		Job:    job,
	})
}

func revokeNode(w http.ResponseWriter, r *http.Request) {
	var request struct {
		NodeID string `json:"node_id"`
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)

	if err := json.NewDecoder(r.Body).Decode(&request); err != nil ||
		request.NodeID == "" {
		apiError(w, 400, "invalid node id")
		return
	}

	result, err := db.ExecContext(r.Context(),
		`UPDATE nodes SET revoked = 1 WHERE id = ?`,
		request.NodeID,
	)

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	affected, err := result.RowsAffected()
	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	if affected == 0 {
		apiError(w, 404, "node not found")
		return
	}

	respond(w, 200, map[string]string{
		"status":  "revoked",
		"node_id": request.NodeID,
	})
}

func loadNodes() ([]protocol.Node, error) {
	rows, err := db.Query(
		`SELECT payload FROM nodes WHERE revoked = 0`,
	)

	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]protocol.Node, 0)

	for rows.Next() {
		var payload string
		var node protocol.Node

		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}

		if err := json.Unmarshal([]byte(payload), &node); err != nil {
			return nil, err
		}

		result = append(result, node)
	}

	return result, rows.Err()
}

func persistentListNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := loadNodes()

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	respond(w, 200, nodes)
}

func persistentClusterStatus(
	w http.ResponseWriter,
	r *http.Request,
) {
	nodes, err := loadNodes()

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	status := protocol.ClusterStatus{
		Version:    Version,
		TotalNodes: len(nodes),
		Inference:  false,
	}

	for _, node := range nodes {
		if time.Since(node.LastSeen) > NodeTimeout {
			status.OfflineNodes++
			continue
		}

		status.OnlineNodes++

		if !node.Available {
			continue
		}

		for _, gpu := range node.GPUs {
			status.TotalGPUs++
			status.VRAMTotalMB += gpu.VRAMTotalMB
			status.VRAMFreeMB += gpu.VRAMFreeMB
		}
	}

	respond(w, 200, status)
}
