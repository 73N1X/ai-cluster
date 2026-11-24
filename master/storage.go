package main

import (
	"database/sql"
	"os"

	_ "modernc.org/sqlite"
)

var db *sql.DB

func initStorage() error {
	path := os.Getenv("CLUSTER_DB")

	if path == "" {
		path = "/opt/ai-cluster/data/cluster.db"
	}

	var err error

	db, err = sql.Open("sqlite", path)
	if err != nil {
		return err
	}

	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	statements := []string{
		`PRAGMA journal_mode = WAL`,
		`PRAGMA busy_timeout = 5000`,
		`PRAGMA foreign_keys = ON`,

		`CREATE TABLE IF NOT EXISTS invitations (
            code_hash TEXT PRIMARY KEY,
            created_at INTEGER NOT NULL,
            expires_at INTEGER NOT NULL,
            used_at INTEGER
        )`,

		`CREATE TABLE IF NOT EXISTS nodes (
            id TEXT PRIMARY KEY,
            payload TEXT NOT NULL,
            credential_hash TEXT NOT NULL UNIQUE,
            registered_at INTEGER NOT NULL,
            last_seen INTEGER NOT NULL,
            revoked INTEGER NOT NULL DEFAULT 0
        )`,

		`CREATE INDEX IF NOT EXISTS idx_nodes_last_seen
         ON nodes(last_seen)`,
	}

	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			return err
		}
	}

	return nil
}
