package main

import "sync"

// Inference jobs may acquire shared access.
// Provisioning, recovery and updates require exclusive access.
var maintenanceGate sync.RWMutex
