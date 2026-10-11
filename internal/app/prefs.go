package app

// UI preferences (dashboard layout, notes) live in the settings table under
// a "ui." prefix. They are not part of model.Settings because the engine
// never reads them.

// LoadPref decodes a stored UI preference into v; false when missing.
func (s *Service) LoadPref(key string, v any) bool {
	ok, err := s.st.GetJSON("ui."+key, v)
	return err == nil && ok
}

// SavePref stores a UI preference.
func (s *Service) SavePref(key string, v any) error { return s.st.SetJSON("ui."+key, v) }
