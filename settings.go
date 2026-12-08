package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

var tokenPattern = regexp.MustCompile(`^[!-~]+$`)

type connectionSettings struct {
	Token string `json:"token"`
}

type settingsStore struct {
	mu       sync.RWMutex
	filename string
	settings connectionSettings
}

func openSettings(dir string) (*settingsStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	store := &settingsStore{filename: filepath.Join(dir, "yunxiao.json")}
	data, err := os.ReadFile(store.filename)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &store.settings); err != nil {
		return nil, err
	}
	if !validToken(store.settings.Token) {
		return nil, errors.New("invalid saved token")
	}
	return store, nil
}

func validToken(token string) bool {
	return len(token) <= 1024 && tokenPattern.MatchString(token)
}

func (s *settingsStore) get() connectionSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings
}

func (s *settingsStore) save(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := connectionSettings{Token: token}
	file, err := os.CreateTemp(filepath.Dir(s.filename), ".yunxiao-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(next)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), s.filename); err != nil {
		return err
	}
	s.settings = next
	return nil
}
