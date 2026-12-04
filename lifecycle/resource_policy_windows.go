//go:build windows

package lifecycle

import (
	"ai-cluster/ipc"
	"encoding/json"
	"errors"

	"golang.org/x/sys/windows/registry"
)

const resourcePolicyRegistryPath = `Software\Inferion\Worker\Stable`

func LoadResourcePolicy() (
	ipc.ResourcePolicy,
	error,
) {

	policy := ipc.DefaultResourcePolicy()

	key, err := registry.OpenKey(
		registry.CURRENT_USER,
		resourcePolicyRegistryPath,
		registry.QUERY_VALUE,
	)

	if errors.Is(err, registry.ErrNotExist) {
		return policy, nil
	}

	if err != nil {
		return policy, err
	}

	defer key.Close()

	raw, _, err := key.GetStringValue(
		"ResourcePolicy",
	)

	if errors.Is(err, registry.ErrNotExist) {
		return policy, nil
	}

	if err != nil {
		return policy, err
	}

	if err := json.Unmarshal(
		[]byte(raw), &policy,
	); err != nil {

		return ipc.DefaultResourcePolicy(), err
	}

	if err := policy.Validate(); err != nil {
		return ipc.DefaultResourcePolicy(), err
	}

	return policy, nil
}

func SaveResourcePolicy(
	policy ipc.ResourcePolicy,
) error {

	if err := policy.Validate(); err != nil {
		return err
	}

	raw, err := json.Marshal(policy)

	if err != nil {
		return err
	}

	key, _, err := registry.CreateKey(
		registry.CURRENT_USER,
		resourcePolicyRegistryPath,
		registry.SET_VALUE,
	)

	if err != nil {
		return err
	}

	defer key.Close()

	return key.SetStringValue(
		"ResourcePolicy",
		string(raw),
	)
}
