package domain

// CloudSyncSettings represents the user-visible cloud save sync configuration.
// Plaintext passwords are never exposed; HasPassword indicates whether a credential is stored.
type CloudSyncSettings struct {
	Enabled             bool   `json:"enabled"`
	Provider            string `json:"provider"` // "" | "local" | "webdav"
	LocalFolderPath     string `json:"localFolderPath,omitempty"`
	WebDAVURL           string `json:"webdavUrl,omitempty"`
	WebDAVUsername      string `json:"webdavUsername,omitempty"`
	HasPassword         bool   `json:"hasPassword"`
	AutoBackupOnExit    bool   `json:"autoBackupOnExit"`
	MaxBackupsPerGame   int    `json:"maxBackupsPerGame"`
	AutoSyncAfterBackup bool   `json:"autoSyncAfterBackup,omitempty"`
	UpdatedAt           string `json:"updatedAt,omitempty"`
}

// SaveCloudSyncSettingsRequest carries settings updates including an optional new password.
type SaveCloudSyncSettingsRequest struct {
	Enabled             bool   `json:"enabled"`
	Provider            string `json:"provider"`
	LocalFolderPath     string `json:"localFolderPath,omitempty"`
	WebDAVURL           string `json:"webdavUrl,omitempty"`
	WebDAVUsername      string `json:"webdavUsername,omitempty"`
	WebDAVPassword      string `json:"webdavPassword,omitempty"`
	ClearPassword       bool   `json:"clearPassword,omitempty"`
	AutoBackupOnExit    bool   `json:"autoBackupOnExit"`
	MaxBackupsPerGame   int    `json:"maxBackupsPerGame"`
	AutoSyncAfterBackup bool   `json:"autoSyncAfterBackup,omitempty"`
}

// CloudSyncTestResult reports the outcome of testing a cloud sync backend.
type CloudSyncTestResult struct {
	OK              bool   `json:"ok"`
	Provider        string `json:"provider"`
	Message         string `json:"message"`
	RemoteFileCount int    `json:"remoteFileCount,omitempty"`
}

// CloudSyncResult reports the outcome of synchronizing a game's save backups.
type CloudSyncResult struct {
	OK         bool         `json:"ok"`
	Direction  string       `json:"direction"` // "push" | "pull" | "both"
	Uploaded   int          `json:"uploaded"`
	Downloaded int          `json:"downloaded"`
	Skipped    int          `json:"skipped"`
	Message    string       `json:"message,omitempty"`
	Backups    []SaveBackup `json:"backups,omitempty"`
}
