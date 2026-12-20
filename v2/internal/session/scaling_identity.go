package session

import "gal-launcher-v2/internal/domain"

// ScalingIdentities returns a copy, never a PID supplied by the frontend.
func (m *Manager) ScalingIdentities(gameID, sessionID string) ([]domain.ProcessIdentity, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.active[sessionID]
	if s == nil || s.GameID != gameID || s.finishing || s.Timer.Completion != nil {
		return nil, false
	}
	return append([]domain.ProcessIdentity(nil), s.TrackedIdentities...), true
}
