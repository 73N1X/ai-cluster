package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"
)

func initNetworkAPI(mux *http.ServeMux) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS network_provisioning (
			node_id TEXT PRIMARY KEY,
			last_issued INTEGER NOT NULL,
			FOREIGN KEY(node_id) REFERENCES nodes(id)
		)
	`)
	if err != nil {
		return err
	}

	mux.HandleFunc(
		"POST /api/v1/nodes/network/provision",
		provisionNodeNetwork,
	)

	return nil
}

func provisionNodeNetwork(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	credential := bearerToken(r)
	if credential == "" {
		apiError(w, 401, "invalid credential")
		return
	}

	ctx, cancel := context.WithTimeout(
		r.Context(), 8*time.Second,
	)
	defer cancel()

	hash := hashSecret(credential)
	var nodeID string

	err := db.QueryRowContext(ctx, `
		SELECT id FROM nodes
		WHERE credential_hash = ?
		AND revoked = 0
	`, hash).Scan(&nodeID)

	if errors.Is(err, sql.ErrNoRows) {
		apiError(w, 401, "invalid or revoked credential")
		return
	}

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	now := time.Now().Unix()

	result, err := db.ExecContext(ctx, `
		INSERT INTO network_provisioning
			(node_id, last_issued)
		SELECT id, ? FROM nodes
		WHERE id = ? AND revoked = 0
		ON CONFLICT(node_id) DO UPDATE SET
			last_issued = excluded.last_issued
		WHERE network_provisioning.last_issued <= ?
	`, now, nodeID, now-600)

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
		w.Header().Set("Retry-After", "600")
		apiError(w, 429, "network provisioning unavailable")
		return
	}

	key, err := createNetworkAuthKey(ctx)
	if err != nil {
		apiError(w, 503, "network provisioning failed")
		return
	}

	var active int

	err = db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM nodes
		WHERE id = ? AND credential_hash = ?
		AND revoked = 0
	`, nodeID, hash).Scan(&active)

	if err != nil || active != 1 {
		apiError(w, 403, "node no longer authorized")
		return
	}

	respond(w, 200, map[string]any{
		"status":     "provisioned",
		"auth_key":   key,
		"hostname":   "cluster-" + nodeID,
		"expires_in": 600,
	})
}
