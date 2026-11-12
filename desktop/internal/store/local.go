package store

// The few keys the Tauri app keeps in its window's localStorage, such as
// the promotions' "promotion:<id>:showed", live here under the same
// names. They change no action or history item, so they are saved without
// running the change listeners.

// GetItem returns the value of key, and "" when there is none.
func (s *Store) GetItem(key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.Local[key]
}

// SetItem sets key to value and saves.
func (s *Store) SetItem(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.Local == nil {
		s.d.Local = map[string]string{}
	}
	if s.d.Local[key] == value {
		return nil
	}
	s.d.Local[key] = value
	return s.save()
}

// RemoveItem removes key and saves.
func (s *Store) RemoveItem(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.d.Local[key]; !ok {
		return nil
	}
	delete(s.d.Local, key)
	return s.save()
}
