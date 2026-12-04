package main

import (
	"context"
	"encoding/hex"
	"time"
)

type managementRequest struct {
	Node   string            `json:"node_id"`
	ID     string            `json:"command_id,omitempty"`
	Result *managementReport `json:"result,omitempty"`
}
type managementReport struct {
	GPUs    int    `json:"gpus"`
	Active  int    `json:"active_jobs"`
	Control bool   `json:"control"`
	Update  string `json:"update"`
}
type managementOffer struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Expires int64  `json:"expires_at"`
}

// Explicit local opt-in only. No shell, file access, process termination or arbitrary parameters.
func runRemoteManagement(ctx context.Context, master, token, id string, hardware *hardwareCache) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var pending *managementRequest
	for ctx.Err() == nil {
		if pending != nil {
			status, err := post(ctx, master, token, "/api/v1/nodes/management", pending, 200, nil)
			if err == nil || status == 400 || status == 401 || status == 403 || status == 404 || status == 409 {
				pending = nil
			}
		} else {
			var reply struct {
				Command *managementOffer `json:"command"`
			}
			_, err := post(ctx, master, token, "/api/v1/nodes/management", managementRequest{Node: id}, 200, &reply)
			if err == nil && reply.Command != nil {
				c := reply.Command
				b, e := hex.DecodeString(c.ID)
				now := time.Now().Unix()
				if e == nil && len(b) == 32 && c.Expires > now && c.Expires <= now+120 && (c.Kind == "diagnostics" || c.Kind == "check_update") {
					gpus, _ := hardware.snapshot()
					report := &managementReport{GPUs: len(gpus), Active: activeRemoteReservations.Active(), Control: workerControlConnected()}
					if c.Kind == "check_update" {
						report.Update = "error"
						if maintenanceGate.TryLock() {
							func() {
								defer maintenanceGate.Unlock()
								checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
								defer cancel()
								m, e := checkForUpdate(checkCtx)
								switch {
								case e != nil:
									report.Update = "error"
								case m != nil:
									report.Update = "available"
								default:
									report.Update = "current"
								}
							}()
						}
					}
					pending = &managementRequest{Node: id, ID: c.ID, Result: report}
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
