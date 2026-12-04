//go:build windows

package main

import (
	"ai-cluster/ipc"
	"ai-cluster/lifecycle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"golang.org/x/sys/windows/registry"
)

const preferencesRegistryPath = `Software\Inferion\Desktop\Stable`
const startupRegistryPath = `Software\Microsoft\Windows\CurrentVersion\Run`
const startupRegistryName = "InferionDesktopStable"

type DesktopPreferences struct {
	StartWithWindows         bool `json:"start_with_windows"`
	StartWorkerAutomatically bool `json:"start_worker_automatically"`
	StartInTray              bool `json:"start_in_tray"`
	MinimizeToTray           bool `json:"minimize_to_tray"`
	CloseToTray              bool `json:"close_to_tray"`
}

type preferencesStore struct {
	mu        sync.RWMutex
	value     DesktopPreferences
	loadError string
}

func defaultDesktopPreferences() DesktopPreferences {
	return DesktopPreferences{
		StartWorkerAutomatically: true,
		CloseToTray:              true,
	}
}

func startupCommand() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return `"` + exe + `"`, nil
}

func readStartupCommand() (string, error) {
	key, err := registry.OpenKey(
		registry.CURRENT_USER,
		startupRegistryPath,
		registry.QUERY_VALUE,
	)

	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}

	if err != nil {
		return "", err
	}

	defer key.Close()

	value, _, err := key.GetStringValue(startupRegistryName)

	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}

	return value, err
}

func writeStartupCommand(value string) error {
	key, _, err := registry.CreateKey(
		registry.CURRENT_USER,
		startupRegistryPath,
		registry.SET_VALUE,
	)

	if err != nil {
		return err
	}

	defer key.Close()

	if value == "" {
		err = key.DeleteValue(startupRegistryName)

		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}

		return err
	}

	return key.SetStringValue(startupRegistryName, value)
}

func loadDesktopPreferences() (DesktopPreferences, error) {
	prefs := defaultDesktopPreferences()

	key, err := registry.OpenKey(
		registry.CURRENT_USER,
		preferencesRegistryPath,
		registry.QUERY_VALUE,
	)

	if err == nil {
		raw, _, readErr := key.GetStringValue("Preferences")
		_ = key.Close()

		if readErr == nil {
			if err := json.Unmarshal([]byte(raw), &prefs); err != nil {
				return prefs, err
			}
		} else if !errors.Is(readErr, registry.ErrNotExist) {
			return prefs, readErr
		}
	} else if !errors.Is(err, registry.ErrNotExist) {
		return prefs, err
	}

	current, err := readStartupCommand()
	if err != nil {
		return prefs, err
	}

	expected, err := startupCommand()
	if err != nil {
		return prefs, err
	}

	prefs.StartWithWindows = current != "" && current == expected

	return prefs, nil
}

func newPreferencesStore() *preferencesStore {
	value, err := loadDesktopPreferences()

	store := &preferencesStore{value: value}

	if err != nil {
		store.value = defaultDesktopPreferences()
		store.value.StartWorkerAutomatically = false
		store.loadError = "Desktop preferences could not be loaded."
	}

	return store
}

func (p *preferencesStore) snapshot() (DesktopPreferences, string) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	return p.value, p.loadError
}

func (p *preferencesStore) save(next DesktopPreferences) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	previousStartup, err := readStartupCommand()
	if err != nil {
		return err
	}

	startup := ""

	if next.StartWithWindows {
		startup, err = startupCommand()
		if err != nil {
			return err
		}
	}

	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}

	key, _, err := registry.CreateKey(
		registry.CURRENT_USER,
		preferencesRegistryPath,
		registry.SET_VALUE,
	)

	if err != nil {
		return err
	}

	defer key.Close()

	if err := writeStartupCommand(startup); err != nil {
		return err
	}

	if err := key.SetStringValue("Preferences", string(raw)); err != nil {
		if restoreErr := writeStartupCommand(previousStartup); restoreErr != nil {
			p.loadError = "Startup preference rollback failed."

			return fmt.Errorf(
				"save failed: %v; rollback failed: %w",
				err,
				restoreErr,
			)
		}

		return err
	}

	p.value = next
	p.loadError = ""

	return nil
}

func (s *DesktopService) SavePreferences(next DesktopPreferences) string {
	if err := s.preferences.save(next); err != nil {
		return fmt.Sprintf("Unable to save preferences: %v", err)
	}

	return "Preferences saved."
}

func (s *DesktopService) GetResourcePolicy() (
	ipc.ResourcePolicy,
	error,
) {
	return lifecycle.LoadResourcePolicy()
}

func (s *DesktopService) SaveResourcePolicy(
	policy ipc.ResourcePolicy,
) string {

	if err := lifecycle.SaveResourcePolicy(
		policy,
	); err != nil {

		return fmt.Sprintf(
			"Unable to save resource policy: %v",
			err,
		)
	}

	return "Resource policy saved."
}
