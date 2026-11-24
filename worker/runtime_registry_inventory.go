package main

import (
	"ai-cluster/protocol"
	"fmt"
	"sort"
)

func reconcileInstalledRuntimeIDs(
	catalog *protocol.RuntimeCatalog,
	previous []string,
	newlyInstalled string,
) ([]string, error) {

	if catalog == nil {
		return nil, fmt.Errorf("runtime catalog unavailable")
	}

	authorized := make(map[string]bool)

	for _, distribution := range catalog.Runtimes {
		authorized[distribution.ID] = true
	}

	if !authorized[newlyInstalled] {
		return nil, fmt.Errorf(
			"installed runtime is not authorized",
		)
	}

	installed := make(map[string]bool)

	for _, id := range previous {

		if authorized[id] {
			installed[id] = true
		}
	}

	installed[newlyInstalled] = true

	ids := make([]string, 0, len(installed))

	for id := range installed {
		ids = append(ids, id)
	}

	sort.Strings(ids)

	return ids, nil
}
