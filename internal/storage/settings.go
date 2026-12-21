package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

const (
	settingKeyMachinePrefs    = "machine_preferences"
	settingKeyStorageSettings = "storage_settings"
	settingKeyLibraryRevision = "library_revision"
	settingKeyBookshelfOrder  = "bookshelf_order"
	settingKeyQueueCancelled  = "metadata_queue_cancelled"
)

func getSettingTx(tx *sql.Tx, key string) (string, bool, error) {
	var raw string
	err := tx.QueryRow(`SELECT value_json FROM app_settings WHERE key = ?`, key).Scan(&raw)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, domain.WrapError(domain.ErrIO, "read-setting", "读取设置失败", "", err)
	}
	return raw, true, nil
}

func setSettingTx(tx *sql.Tx, key string, val any) error {
	raw, err := json.Marshal(val)
	if err != nil {
		return domain.WrapError(domain.ErrValidation, "marshal-setting", "序列化设置失败", "", err)
	}
	if _, err := tx.Exec(`
		INSERT INTO app_settings (key, value_json) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json
	`, key, string(raw)); err != nil {
		return domain.WrapError(domain.ErrIO, "save-setting", "保存设置失败", "", err)
	}
	return nil
}

func readMachinePreferencesWithLockTx(tx *sql.Tx, requireCredentials bool) (domain.MachinePreferences, json.RawMessage, error) {
	prefs := domain.MachinePreferences{MetadataProviders: domain.DefaultProviderSettings()}
	raw, ok, err := getSettingTx(tx, settingKeyMachinePrefs)
	if err != nil || !ok {
		return prefs, nil, err
	}
	if err := json.Unmarshal([]byte(raw), &prefs); err != nil {
		return prefs, nil, domain.WrapError(domain.ErrPrefsUnreadable, "unmarshal-prefs", "本机偏好解析失败", "", err)
	}
	lockedEnvelope, err := unlockProviderDocument(tx, []byte(raw), &prefs, requireCredentials)
	if err != nil {
		return domain.MachinePreferences{}, nil, err
	}
	prefs.MetadataProviders = domain.NormalizeProviderSettings(prefs.MetadataProviders)
	return prefs, lockedEnvelope, nil
}

func readMachinePreferencesTx(tx *sql.Tx) (domain.MachinePreferences, error) {
	prefs, _, err := readMachinePreferencesWithLockTx(tx, true)
	return prefs, err
}

// GetMachinePreferences loads machine-local preferences with normalized provider defaults.
// When the DPAPI provider-credential envelope belongs to another Windows account, non-secret
// preferences (theme, language, integration paths, keyless provider flags) still load cleanly.
func (r *Repository) GetMachinePreferences(ctx context.Context) (prefs domain.MachinePreferences, err error) {
	err = r.withTx(ctx, func(tx *sql.Tx) error {
		var readErr error
		prefs, _, readErr = readMachinePreferencesWithLockTx(tx, false)
		return readErr
	})
	return prefs, err
}

// GetMachinePreferencesStrict loads machine-local preferences and requires unlocking any
// DPAPI-protected provider credentials (returning kind="provider-unlock" when unreadable).
func (r *Repository) GetMachinePreferencesStrict(ctx context.Context) (prefs domain.MachinePreferences, err error) {
	err = r.withTx(ctx, func(tx *sql.Tx) error {
		var readErr error
		prefs, readErr = readMachinePreferencesTx(tx)
		return readErr
	})
	return prefs, err
}

// UpdateMachinePreferences applies a non-provider partial change in one transaction,
// preserving any unreadable DPAPI provider-credential envelope untouched.
func (r *Repository) UpdateMachinePreferences(ctx context.Context, change func(*domain.MachinePreferences)) (prefs domain.MachinePreferences, err error) {
	err = r.withTx(ctx, func(tx *sql.Tx) error {
		var lockedEnvelope json.RawMessage
		var readErr error
		prefs, lockedEnvelope, readErr = readMachinePreferencesWithLockTx(tx, false)
		if readErr != nil {
			return readErr
		}
		change(&prefs)
		prefs.MetadataProviders = domain.NormalizeProviderSettings(prefs.MetadataProviders)
		return writeMachinePreferencesWithEnvelopeTx(tx, prefs, lockedEnvelope)
	})
	return prefs, err
}

// UpdateProviderPreferences applies provider-setting changes in one transaction and refuses
// to overwrite an unreadable DPAPI credential envelope.
func (r *Repository) UpdateProviderPreferences(ctx context.Context, change func(*domain.MachinePreferences)) (prefs domain.MachinePreferences, err error) {
	err = r.withTx(ctx, func(tx *sql.Tx) error {
		var readErr error
		prefs, readErr = readMachinePreferencesTx(tx)
		if readErr != nil {
			return readErr
		}
		change(&prefs)
		prefs.MetadataProviders = domain.NormalizeProviderSettings(prefs.MetadataProviders)
		return writeMachinePreferencesTx(tx, prefs)
	})
	return prefs, err
}

// SaveMachinePreferences atomically persists machine-local preferences.
func (r *Repository) SaveMachinePreferences(ctx context.Context, prefs domain.MachinePreferences) (domain.MachinePreferences, error) {
	prefs.MetadataProviders = domain.NormalizeProviderSettings(prefs.MetadataProviders)
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		return writeMachinePreferencesTx(tx, prefs)
	})
	return prefs, err
}

// GetStorageSettings loads cache root and cache size limit settings.
func (r *Repository) GetStorageSettings(ctx context.Context) (domain.StorageSettings, error) {
	settings := domain.StorageSettings{
		CacheLimitBytes: domain.DefaultCacheLimitBytes,
	}
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		raw, ok, err := getSettingTx(tx, settingKeyStorageSettings)
		if err != nil || !ok {
			return err
		}
		if err := json.Unmarshal([]byte(raw), &settings); err != nil {
			return domain.WrapError(domain.ErrPrefsUnreadable, "unmarshal-storage", "存储设置损坏", "", err)
		}
		if settings.CacheLimitBytes < 0 {
			settings.CacheLimitBytes = domain.DefaultCacheLimitBytes
		}
		return nil
	})
	return settings, err
}

// SaveStorageSettings persists storage settings atomically.
func (r *Repository) SaveStorageSettings(ctx context.Context, settings domain.StorageSettings) (domain.StorageSettings, error) {
	if settings.CacheLimitBytes < 0 {
		return settings, domain.NewError(domain.ErrValidation, "缓存上限不能为负数")
	}
	settings.CacheRoot = strings.TrimSpace(settings.CacheRoot)
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		return setSettingTx(tx, settingKeyStorageSettings, settings)
	})
	return settings, err
}

// GetLibraryRevision returns the current monotonic library revision.
func (r *Repository) GetLibraryRevision(ctx context.Context) (int, error) {
	var rev int
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		raw, ok, err := getSettingTx(tx, settingKeyLibraryRevision)
		if err != nil || !ok {
			return err
		}
		return json.Unmarshal([]byte(raw), &rev)
	})
	return rev, err
}

// EnqueueMetadataTasks inserts new metadata tasks while skipping tasks whose ID
// or gameId already has an active (pending or processing) task in the queue.
func (r *Repository) EnqueueMetadataTasks(ctx context.Context, tasks []domain.MetadataQueueTask) (domain.MetadataQueueSummary, error) {
	var summary domain.MetadataQueueSummary
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		var maxOrder int
		if err := tx.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) FROM metadata_queue_tasks`).Scan(&maxOrder); err != nil {
			return domain.WrapError(domain.ErrIO, "queue-max-order", "查询元数据队列顺序失败", "", err)
		}

		existingTasks, err := listMetadataTasksTx(tx)
		if err != nil {
			return err
		}
		knownID := make(map[string]domain.MetadataQueueStatus, len(existingTasks))
		activeGame := make(map[string]bool, len(existingTasks))
		for _, et := range existingTasks {
			knownID[et.ID] = et.Status
			if et.Status == domain.QueueStatusPending || et.Status == domain.QueueStatusProcessing {
				activeGame[et.GameID] = true
			}
		}

		now := nowISO(time.Now())
		for _, t := range tasks {
			if strings.TrimSpace(t.GameID) == "" {
				continue
			}
			if strings.TrimSpace(t.ID) == "" {
				t.ID = newUUID()
			}
			if st, exists := knownID[t.ID]; exists && (st == domain.QueueStatusPending || st == domain.QueueStatusProcessing) {
				continue
			}
			if activeGame[t.GameID] {
				continue
			}
			if t.Status == "" {
				t.Status = domain.QueueStatusPending
			}
			if t.CreatedAt == "" {
				t.CreatedAt = now
			}
			if t.UpdatedAt == "" {
				t.UpdatedAt = now
			}
			maxOrder++
			if err := upsertMetadataTaskTx(tx, t, maxOrder); err != nil {
				return err
			}
			knownID[t.ID] = t.Status
			if t.Status == domain.QueueStatusPending || t.Status == domain.QueueStatusProcessing {
				activeGame[t.GameID] = true
			}
		}
		all, err := listMetadataTasksTx(tx)
		if err != nil {
			return err
		}
		summary = domain.SummarizeMetadataTasks(all)
		return nil
	})
	return summary, err
}

// UpdateMetadataTask updates a persisted metadata queue task's status/result/error.
func (r *Repository) UpdateMetadataTask(ctx context.Context, task domain.MetadataQueueTask) error {
	return r.withTx(ctx, func(tx *sql.Tx) error {
		var order int
		err := tx.QueryRow(`SELECT sort_order FROM metadata_queue_tasks WHERE id = ?`, task.ID).Scan(&order)
		if err == sql.ErrNoRows {
			return domain.NewError(domain.ErrNotFound, "找不到元数据队列任务: "+task.ID)
		}
		if err != nil {
			return domain.WrapError(domain.ErrIO, "find-task", "查询元数据任务失败", "", err)
		}
		if task.UpdatedAt == "" {
			task.UpdatedAt = nowISO(time.Now())
		}
		return upsertMetadataTaskTx(tx, task, order)
	})
}

// ListMetadataTasks returns all persisted metadata queue tasks in queue order.
func (r *Repository) ListMetadataTasks(ctx context.Context) ([]domain.MetadataQueueTask, domain.MetadataQueueSummary, error) {
	var tasks []domain.MetadataQueueTask
	var summary domain.MetadataQueueSummary
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		tasks, err = listMetadataTasksTx(tx)
		if err != nil {
			return err
		}
		summary = domain.SummarizeMetadataTasks(tasks)
		return nil
	})
	return tasks, summary, err
}

// CancelPendingMetadataTasks marks pending/processing tasks as failed/cancelled.
func (r *Repository) CancelPendingMetadataTasks(ctx context.Context) (domain.MetadataQueueSummary, error) {
	var summary domain.MetadataQueueSummary
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		errJSON, err := json.Marshal(domain.MetadataQueueError{Code: "cancelled", Message: "已取消"})
		if err != nil {
			return domain.WrapError(domain.ErrValidation, "marshal-cancel", "序列化取消状态失败", "", err)
		}
		if _, err := tx.Exec(`
			UPDATE metadata_queue_tasks
			SET status = ?, error_json = ?, updated_at = ?
			WHERE status IN (?, ?)
		`, string(domain.QueueStatusFailed), string(errJSON), nowISO(time.Now()),
			string(domain.QueueStatusPending), string(domain.QueueStatusProcessing)); err != nil {
			return domain.WrapError(domain.ErrIO, "cancel-tasks", "取消元数据队列失败", "", err)
		}
		tasks, err := listMetadataTasksTx(tx)
		if err != nil {
			return err
		}
		summary = domain.SummarizeMetadataTasks(tasks)
		summary.Cancelled = true
		return nil
	})
	return summary, err
}

// RetryFailedMetadataTasks resets failed tasks back to pending and returns their task IDs.
func (r *Repository) RetryFailedMetadataTasks(ctx context.Context) ([]string, error) {
	var retried []string
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT id FROM metadata_queue_tasks WHERE status = ? ORDER BY sort_order ASC`, string(domain.QueueStatusFailed))
		if err != nil {
			return domain.WrapError(domain.ErrIO, "query-failed-tasks", "查询失败元数据任务失败", "", err)
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				return domain.WrapError(domain.ErrIO, "scan-failed-task", "读取失败元数据任务失败", "", err)
			}
			retried = append(retried, id)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return domain.WrapError(domain.ErrIO, "iter-failed-tasks", "读取失败元数据任务失败", "", err)
		}
		_ = rows.Close()
		if _, err := tx.Exec(`
			UPDATE metadata_queue_tasks
			SET status = ?, error_json = NULL, updated_at = ?
			WHERE status = ?
		`, string(domain.QueueStatusPending), nowISO(time.Now()), string(domain.QueueStatusFailed)); err != nil {
			return domain.WrapError(domain.ErrIO, "retry-tasks", "重试失败元数据任务失败", "", err)
		}
		return nil
	})
	return retried, err
}

// RecoverProcessingMetadataTasks resets interrupted "processing" tasks to "pending" on startup.
func (r *Repository) RecoverProcessingMetadataTasks(ctx context.Context, now time.Time) (int, error) {
	var count int
	ts := nowISO(now)
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`
			UPDATE metadata_queue_tasks
			SET status = ?, recovered_at = ?, updated_at = ?
			WHERE status = ?
		`, string(domain.QueueStatusPending), ts, ts, string(domain.QueueStatusProcessing))
		if err != nil {
			return domain.WrapError(domain.ErrIO, "recover-tasks", "恢复中断元数据任务失败", "", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return domain.WrapError(domain.ErrIO, "recover-tasks-rows", "读取恢复任务计数失败", "", err)
		}
		count = int(affected)
		return nil
	})
	return count, err
}

func upsertMetadataTaskTx(tx *sql.Tx, t domain.MetadataQueueTask, order int) error {
	var resJSON, errJSON sql.NullString
	if t.Result != nil {
		b, err := json.Marshal(t.Result)
		if err != nil {
			return err
		}
		resJSON = sql.NullString{String: string(b), Valid: true}
	}
	if t.Error != nil {
		b, err := json.Marshal(t.Error)
		if err != nil {
			return err
		}
		errJSON = sql.NullString{String: string(b), Valid: true}
	}
	_, err := tx.Exec(`
		INSERT INTO metadata_queue_tasks (id, game_id, status, result_json, error_json, created_at, updated_at, recovered_at, sort_order)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			game_id = excluded.game_id,
			status = excluded.status,
			result_json = excluded.result_json,
			error_json = excluded.error_json,
			updated_at = excluded.updated_at,
			recovered_at = excluded.recovered_at
	`, t.ID, t.GameID, string(t.Status), resJSON, errJSON, t.CreatedAt, t.UpdatedAt, t.RecoveredAt, order)
	if err != nil {
		return domain.WrapError(domain.ErrIO, "upsert-task", "保存元数据任务失败", "", err)
	}
	return nil
}

func listMetadataTasksTx(tx *sql.Tx) ([]domain.MetadataQueueTask, error) {
	rows, err := tx.Query(`
		SELECT id, game_id, status, result_json, error_json, created_at, updated_at, recovered_at
		FROM metadata_queue_tasks ORDER BY sort_order ASC
	`)
	if err != nil {
		return nil, domain.WrapError(domain.ErrIO, "list-tasks", "读取元数据队列失败", "", err)
	}
	defer rows.Close()
	out := make([]domain.MetadataQueueTask, 0)
	for rows.Next() {
		var t domain.MetadataQueueTask
		var status string
		var resJSON, errJSON sql.NullString
		if err := rows.Scan(&t.ID, &t.GameID, &status, &resJSON, &errJSON, &t.CreatedAt, &t.UpdatedAt, &t.RecoveredAt); err != nil {
			return nil, domain.WrapError(domain.ErrIO, "scan-task", "读取元数据任务失败", "", err)
		}
		t.Status = domain.MetadataQueueStatus(status)
		if resJSON.Valid && resJSON.String != "" {
			var res domain.BulkMetadataEnrichmentResult
			if err := json.Unmarshal([]byte(resJSON.String), &res); err != nil {
				return nil, err
			}
			t.Result = &res
		}
		if errJSON.Valid && errJSON.String != "" {
			var qe domain.MetadataQueueError
			if err := json.Unmarshal([]byte(errJSON.String), &qe); err != nil {
				return nil, err
			}
			t.Error = &qe
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
