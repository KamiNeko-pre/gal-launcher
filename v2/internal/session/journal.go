package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"gal-launcher-v2/internal/domain"
)

const SnapshotClockVersion = "monotonic-v1"

// SessionSnapshot persists crash-recovery state for an active session.
// Duration recovery uses SnapshotSeconds directly (NEVER wall-clock delta!).
type SessionSnapshot struct {
	ISOImagePath       string                   `json:"isoImagePath,omitempty"`
	ISOAttachmentToken string                   `json:"isoAttachmentToken,omitempty"`
	legacyEvidenceOnly bool                     // Imported legacy record has timing evidence but never had process identities.
	GameID             string                   `json:"gameId"`
	SessionID          string                   `json:"sessionId"`
	StartedAt          string                   `json:"startedAt"`
	MonitorRoot        string                   `json:"monitorRoot,omitempty"`
	TrackedIdentities  []domain.ProcessIdentity `json:"trackedIdentities,omitempty"`
	SnapshotSeconds    int64                    `json:"snapshotSeconds"`
	SnapshotClock      string                   `json:"snapshotClock"`
	SnapshotAt         string                   `json:"snapshotAt"`
	ISOLeaseID         string                   `json:"isoLeaseId,omitempty"`
	TrackPlayTime      bool                     `json:"trackPlayTime"`
}

// LegacySnapshot builds a timing-only entry from a legacy journal row without process metadata.
func LegacySnapshot(gameID, sessionID, startedAt string, seconds int64) SessionSnapshot {
	return SessionSnapshot{GameID: gameID, SessionID: sessionID, StartedAt: startedAt, SnapshotSeconds: seconds, SnapshotClock: SnapshotClockVersion, TrackPlayTime: true, legacyEvidenceOnly: true}
}

// JournalStore abstracts persisted crash-recovery snapshots. ReadAll may return valid rows alongside a corruption error.
type JournalStore interface {
	ReadAll() (map[string]SessionSnapshot, error)
	Upsert(snap SessionSnapshot) error
	Remove(sessionID string) error
	PruneExcept(keep map[string]struct{}) error
}

// FileJournalStore stores monotonic session snapshots in play-session-journal.json
// using atomic write-verify-rename and preserves corrupt bytes instead of treating them as empty.
type FileJournalStore struct {
	mu   sync.Mutex
	path string
}

// NewFileJournalStore creates a crash-safe JSON snapshot store at path.
func NewFileJournalStore(path string) *FileJournalStore {
	return &FileJournalStore{path: path}
}

// Path returns the journal file path.
func (s *FileJournalStore) Path() string {
	return s.path
}

// ReadAll reads and validates the journal. A missing file returns an empty map;
// unreadable or corrupt JSON returns ErrJournalUnreadable with PreservedBytes intact.
func (s *FileJournalStore) ReadAll() (map[string]SessionSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readLocked()
}

func (s *FileJournalStore) readLocked() (map[string]SessionSnapshot, error) {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]SessionSnapshot{}, nil
		}
		return nil, domain.WrapError(domain.ErrJournalUnreadable, "read", "游玩日志不可读取，已停止修改并保留原文件", s.path, err)
	}
	var parsed map[string]SessionSnapshot
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed == nil {
		de := domain.WrapError(domain.ErrJournalUnreadable, "corrupt", "游玩日志损坏，已停止修改并保留原文件", s.path, err)
		de.PreservedBytes = raw
		return nil, de
	}
	return parsed, nil
}

func (s *FileJournalStore) writeLocked(data map[string]SessionSnapshot) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return domain.WrapError(domain.ErrIO, "journal-mkdir", "无法创建游玩日志目录", s.path, err)
	}
	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return domain.WrapError(domain.ErrIO, "journal-marshal", "序列化游玩日志失败", s.path, err)
	}
	tmp := fmt.Sprintf("%s.%d.tmp", s.path, os.Getpid())
	if err := os.WriteFile(tmp, encoded, 0o644); err != nil {
		return domain.WrapError(domain.ErrIO, "journal-write", "写入临时游玩日志失败", tmp, err)
	}
	readBack, err := os.ReadFile(tmp)
	if err != nil || string(readBack) != string(encoded) {
		_ = os.Remove(tmp)
		return domain.NewError(domain.ErrIO, "游玩日志写入校验失败，已保留原日志")
	}
	var check map[string]SessionSnapshot
	if err := json.Unmarshal(readBack, &check); err != nil {
		_ = os.Remove(tmp)
		return domain.WrapError(domain.ErrIO, "journal-verify", "游玩日志回读解析失败，已保留原日志", tmp, err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return domain.WrapError(domain.ErrIO, "journal-rename", "替换游玩日志失败，已保留原日志", s.path, err)
	}
	return nil
}

// Upsert inserts or updates a session snapshot atomically.
func (s *FileJournalStore) Upsert(snap SessionSnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	journal, err := s.readLocked()
	if err != nil {
		return err
	}
	journal[snap.SessionID] = snap
	return s.writeLocked(journal)
}

// Remove deletes a completed or rolled-back session snapshot atomically.
func (s *FileJournalStore) Remove(sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	journal, err := s.readLocked()
	if err != nil {
		return err
	}
	if _, exists := journal[sessionID]; !exists {
		return nil
	}
	delete(journal, sessionID)
	return s.writeLocked(journal)
}

// PruneExcept removes stale snapshots whose session IDs are absent from keep.
func (s *FileJournalStore) PruneExcept(keep map[string]struct{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	journal, err := s.readLocked()
	if err != nil {
		return err
	}
	changed := false
	for sid := range journal {
		if _, ok := keep[sid]; !ok {
			delete(journal, sid)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.writeLocked(journal)
}
