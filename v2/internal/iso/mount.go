package iso

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

// StatFunc abstracts os.Stat for deterministic testing of filesystem errors vs missing files.
type StatFunc func(path string) (fs.FileInfo, error)

// ValidISOPurpose checks whether purpose is one of the recognized ISO classification values.
func ValidISOPurpose(purpose domain.ISOPurpose) bool {
	switch purpose {
	case domain.ISOPurposeGame, domain.ISOPurposeInstaller, domain.ISOPurposeDataDisc, domain.ISOPurposeUnknown, domain.ISOPurposeEmulator:
		return true
	default:
		return false
	}
}

// ShouldRecordPlayTime reports whether launching from this ISO purpose should bill playtime.
func ShouldRecordPlayTime(purpose domain.ISOPurpose) bool {
	return purpose == domain.ISOPurposeGame
}

// An attachment token identifies this insertion, not just the reusable drive letter or image path.
type attachmentVerifier interface {
	AttachmentIdentity(imagePath string) (string, error)
	DismountCurrentISO(imagePath, token string) error
}

type mountRecord struct {
	attachmentToken  string
	needsListing     bool
	key              string
	imagePath        string
	mountedByUs      bool
	volumes          []domain.ISOVolume
	entries          []domain.ISOEntry
	listingTruncated bool
	warnings         []string
	leaseIDs         map[string]struct{}
}

type leaseRecord struct {
	key     string
	purpose domain.ISOPurpose
}

// MountManager manages lease-based ISO mounts and safe shared ownership across requests.
type MountManager struct {
	backend win32.VirtDiskBackend
	stat    StatFunc

	mu     sync.Mutex
	locks  map[string]*sync.Mutex
	images map[string]*mountRecord
	leases map[string]leaseRecord
}

// NewMountManager creates a lease-aware ISO MountManager.
func NewMountManager(backend win32.VirtDiskBackend, stat StatFunc) *MountManager {
	if backend == nil {
		backend = win32.WindowsVirtDisk{}
	}
	if stat == nil {
		stat = os.Stat
	}
	return &MountManager{
		backend: backend,
		stat:    stat,
		locks:   make(map[string]*sync.Mutex),
		images:  make(map[string]*mountRecord),
		leases:  make(map[string]leaseRecord),
	}
}

func (m *MountManager) imageLock(key string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	lk, ok := m.locks[key]
	if !ok {
		lk = &sync.Mutex{}
		m.locks[key] = lk
	}
	return lk
}

func imageKey(p string) string {
	return strings.ToLower(strings.TrimRight(filepath.Clean(p), `\/`))
}

func normalizeImagePath(raw string, stat StatFunc) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !filepath.IsAbs(trimmed) {
		return "", domain.NewError(domain.ErrPathInvalid, "ISO 路径必须是绝对路径")
	}
	if !strings.EqualFold(filepath.Ext(trimmed), ".iso") {
		return "", domain.NewError(domain.ErrUnsupportedFormat, "只支持 ISO 镜像文件")
	}
	st, err := stat(trimmed)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, os.ErrNotExist) {
			return "", domain.WrapError(domain.ErrNotFound, "missing-iso", "找不到 ISO 镜像文件", trimmed, err)
		}
		// Preserve permission or hardware I/O errors instead of reporting as missing/invalid.
		return "", domain.WrapError(domain.ErrIO, "iso-stat", "读取 ISO 镜像文件失败", trimmed, err)
	}
	if st.IsDir() {
		return "", domain.NewError(domain.ErrUnsupportedFormat, "ISO 路径不是文件")
	}
	return filepath.Clean(trimmed), nil
}

// Mount attaches imagePath (if not already mounted) and issues a tracked lease.
// Pre-mounted ISOs remain marked MountedByUs=false and are never dismounted on release.
func (m *MountManager) Mount(imagePath string, purpose domain.ISOPurpose) (domain.ISOMountResult, error) {
	if purpose == "" {
		purpose = domain.ISOPurposeUnknown
	}
	if !ValidISOPurpose(purpose) {
		return domain.ISOMountResult{}, domain.NewError(domain.ErrValidation, "未知的 ISO 用途")
	}
	normalized, err := normalizeImagePath(imagePath, m.stat)
	if err != nil {
		return domain.ISOMountResult{}, err
	}

	key := imageKey(normalized)
	lk := m.imageLock(key)
	lk.Lock()
	defer lk.Unlock()

	m.mu.Lock()
	rec := m.images[key]
	m.mu.Unlock()

	if rec == nil || rec.needsListing {
		previous := rec
		att, err := m.backend.MountISO(normalized)
		if err != nil {
			return domain.ISOMountResult{}, domain.WrapError(domain.ErrIO, "iso_operation_failed", fmt.Sprintf("Windows 未能挂载 ISO 镜像：%v", err), normalized, err)
		}
		rec = &mountRecord{
			key:              key,
			imagePath:        normalized,
			mountedByUs:      !att.AttachedBefore && att.MountedByUs,
			volumes:          att.Volumes,
			entries:          att.Entries,
			listingTruncated: att.ListingTruncated,
			warnings:         att.Warnings,
			leaseIDs:         make(map[string]struct{}),
		}
		if verifier, ok := m.backend.(attachmentVerifier); ok {
			rec.attachmentToken, _ = verifier.AttachmentIdentity(normalized)
		}
		if previous != nil {
			rec.leaseIDs = previous.leaseIDs
			rec.mountedByUs = rec.mountedByUs || (previous.mountedByUs && previous.attachmentToken != "" && previous.attachmentToken == rec.attachmentToken)
		}
		m.mu.Lock()
		m.images[key] = rec
		m.mu.Unlock()
	}

	leaseID := newLeaseUUID()
	m.mu.Lock()
	rec.leaseIDs[leaseID] = struct{}{}
	m.leases[leaseID] = leaseRecord{key: key, purpose: purpose}
	m.mu.Unlock()

	return domain.ISOMountResult{
		LeaseID:              leaseID,
		ImagePath:            rec.imagePath,
		MountedByUs:          rec.mountedByUs,
		Volumes:              append([]domain.ISOVolume(nil), rec.volumes...),
		Entries:              append([]domain.ISOEntry(nil), rec.entries...),
		ListingTruncated:     rec.listingTruncated,
		Warnings:             append([]string(nil), rec.warnings...),
		Purpose:              purpose,
		ShouldRecordPlayTime: ShouldRecordPlayTime(purpose),
	}, nil
}

// LeaseProof returns ownership evidence only for mounts made by this application.
func (m *MountManager) LeaseProof(id string) (string, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	lease, ok := m.leases[id]
	if !ok {
		return "", ""
	}
	rec := m.images[lease.key]
	if rec == nil || !rec.mountedByUs || rec.attachmentToken == "" {
		return "", ""
	}
	return rec.imagePath, rec.attachmentToken
}

// RestoreLease never attaches a disk. A user remount at the same path is not our insertion.
func (m *MountManager) RestoreLease(id, path, token string) {
	v, ok := m.backend.(attachmentVerifier)
	if !ok || id == "" || token == "" || !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".iso") {
		return
	}
	key := imageKey(path)
	lk := m.imageLock(key)
	lk.Lock()
	defer lk.Unlock()
	current, err := v.AttachmentIdentity(path)
	if err != nil || current != token {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.leases[id]; ok {
		return
	}
	rec := m.images[key]
	if rec == nil {
		rec = &mountRecord{key: key, imagePath: path, mountedByUs: true, attachmentToken: token, needsListing: true, leaseIDs: make(map[string]struct{})}
		m.images[key] = rec
	} else if rec.attachmentToken != token {
		return
	} else {
		rec.mountedByUs = true
	}
	rec.leaseIDs[id] = struct{}{}
	m.leases[id] = leaseRecord{key: key}
}

// Release releases leaseID and dismounts the ISO only if it was mounted by us and no other leases remain.
// If dismount fails (e.g., volume busy), the lease is retained for retry.
func (m *MountManager) Release(leaseID string) (bool, error) {
	id := strings.TrimSpace(leaseID)
	if id == "" {
		return false, nil
	}

	m.mu.Lock()
	lease, ok := m.leases[id]
	m.mu.Unlock()
	if !ok {
		return false, nil
	}

	lk := m.imageLock(lease.key)
	lk.Lock()
	defer lk.Unlock()

	m.mu.Lock()
	lease, ok = m.leases[id]
	rec := m.images[lease.key]
	if !ok || rec == nil {
		m.mu.Unlock()
		return false, nil
	}
	shouldDismount := rec.mountedByUs && len(rec.leaseIDs) == 1
	imgPath := rec.imagePath
	m.mu.Unlock()

	if shouldDismount {
		var err error
		if verifier, ok := m.backend.(attachmentVerifier); ok && rec.attachmentToken != "" {
			err = verifier.DismountCurrentISO(imgPath, rec.attachmentToken)
		} else {
			err = m.backend.DismountISO(imgPath)
		}
		if err != nil {
			// Retain lease so retry scheduler or shutdown guard can try again safely.
			return false, err
		}
	}

	m.mu.Lock()
	delete(rec.leaseIDs, id)
	delete(m.leases, id)
	if len(rec.leaseIDs) == 0 {
		delete(m.images, lease.key)
	}
	m.mu.Unlock()
	return true, nil
}

// LeaseIDs returns a snapshot of all currently held ISO lease IDs.
func (m *MountManager) LeaseIDs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.leases))
	for id := range m.leases {
		ids = append(ids, id)
	}
	return ids
}

func newLeaseUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex.EncodeToString(b[0:4]),
		hex.EncodeToString(b[4:6]),
		hex.EncodeToString(b[6:8]),
		hex.EncodeToString(b[8:10]),
		hex.EncodeToString(b[10:16]),
	)
}
