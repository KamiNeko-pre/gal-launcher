//go:build windows

package win32

import (
	"errors"
	"fmt"
	"syscall"
	"time"
	"unsafe"

	"gal-launcher-v2/internal/domain"
	"golang.org/x/sys/windows"
)

// ProcessLiveness indicates the observed state of a queried PID.
type ProcessLiveness string

const (
	ProcessAlive   ProcessLiveness = "alive"
	ProcessDead    ProcessLiveness = "dead"
	ProcessUnknown ProcessLiveness = "unknown"
)

// ProcessObservation captures the liveness and identity of a single queried PID.
type ProcessObservation struct {
	PID      uint32                 `json:"pid"`
	State    ProcessLiveness        `json:"state"`
	Identity domain.ProcessIdentity `json:"identity,omitempty"`
	Reason   string                 `json:"reason,omitempty"`
}

const (
	stillActiveExitCode       = 259 // STATUS_PENDING / STILL_ACTIVE
	securityMandatoryHighRID  = 0x3000
	tokenIntegrityLevelClass  = 25
	processQueryLimitedAccess = windows.PROCESS_QUERY_LIMITED_INFORMATION
)

// FileTimeToTicks converts a Windows FILETIME into 100ns UTC ticks since 1601-01-01.
func FileTimeToTicks(ft windows.Filetime) int64 {
	return (int64(ft.HighDateTime) << 32) | int64(ft.LowDateTime)
}

// TicksToTime converts Windows FILETIME 100ns ticks into a UTC time.Time.
func TicksToTime(ticks int64) time.Time {
	if ticks <= 0 {
		return time.Time{}
	}
	ft := windows.Filetime{
		LowDateTime:  uint32(ticks & 0xffffffff),
		HighDateTime: uint32(uint64(ticks) >> 32),
	}
	return time.Unix(0, ft.Nanoseconds()).UTC()
}

// ProcessSnapshot enumerates running Windows processes with (PID, ParentPID, CreationTime, ImagePath).
// Protected system processes whose handles deny access keep CreationTime == 0 so callers
// can distinguish inaccessible processes without aborting the entire snapshot.
func ProcessSnapshot() ([]domain.ProcessIdentity, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, fmt.Errorf("CreateToolhelp32Snapshot failed: %w", err)
	}
	defer func() { _ = windows.CloseHandle(snap) }()

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			return nil, nil
		}
		return nil, fmt.Errorf("Process32First failed: %w", err)
	}

	var result []domain.ProcessIdentity
	for {
		pid := entry.ProcessID
		if pid > 0 {
			identity := domain.ProcessIdentity{
				PID:       pid,
				ParentPID: entry.ParentProcessID,
			}
			fillProcessIdentity(&identity)
			result = append(result, identity)
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				break
			}
			return nil, fmt.Errorf("Process32Next failed: %w", err)
		}
	}
	return result, nil
}

func fillProcessIdentity(identity *domain.ProcessIdentity) {
	handle, err := windows.OpenProcess(processQueryLimitedAccess, false, identity.PID)
	if err != nil {
		return
	}
	defer func() { _ = windows.CloseHandle(handle) }()

	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &creation, &exit, &kernel, &user); err == nil {
		identity.CreationTime = FileTimeToTicks(creation)
	}

	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(handle, 0, &buf[0], &size); err == nil && size > 0 {
		identity.ImagePath = windows.UTF16ToString(buf[:size])
	}
}

// ReadProcessIdentity inspects a specific PID and distinguishes alive, dead, and unknown states.
// When expectedCreationTime > 0 and the running process has a different creation timestamp,
// it reports ProcessDead with reason "pid-reused".
func ReadProcessIdentity(pid uint32, expectedCreationTime int64) ProcessObservation {
	if pid == 0 {
		return ProcessObservation{PID: pid, State: ProcessDead, Reason: "invalid-pid"}
	}
	handle, err := windows.OpenProcess(processQueryLimitedAccess, false, pid)
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return ProcessObservation{PID: pid, State: ProcessDead, Reason: "not-found"}
		}
		return ProcessObservation{
			PID:    pid,
			State:  ProcessUnknown,
			Reason: fmt.Sprintf("open-process-failed: %v", err),
		}
	}
	defer func() { _ = windows.CloseHandle(handle) }()

	var exitCode uint32
	if err := windows.GetExitCodeProcess(handle, &exitCode); err != nil {
		return ProcessObservation{
			PID:    pid,
			State:  ProcessUnknown,
			Reason: fmt.Sprintf("exit-code-failed: %v", err),
		}
	}
	if exitCode != stillActiveExitCode {
		return ProcessObservation{PID: pid, State: ProcessDead, Reason: "exited"}
	}

	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &creation, &exit, &kernel, &user); err != nil {
		return ProcessObservation{
			PID:    pid,
			State:  ProcessUnknown,
			Reason: fmt.Sprintf("process-times-failed: %v", err),
		}
	}
	created := FileTimeToTicks(creation)
	if expectedCreationTime > 0 && created != expectedCreationTime {
		return ProcessObservation{PID: pid, State: ProcessDead, Reason: "pid-reused"}
	}

	identity := domain.ProcessIdentity{
		PID:          pid,
		CreationTime: created,
	}
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(handle, 0, &buf[0], &size); err == nil && size > 0 {
		identity.ImagePath = windows.UTF16ToString(buf[:size])
	}
	return ProcessObservation{
		PID:      pid,
		State:    ProcessAlive,
		Identity: identity,
	}
}

// ProcessIntegrityLevel returns the Windows integrity RID for pid (e.g., 0x2000 Medium, 0x3000 High).
func ProcessIntegrityLevel(pid uint32) (uint32, error) {
	if pid == 0 {
		pid = uint32(windows.GetCurrentProcessId())
	}
	handle, err := windows.OpenProcess(processQueryLimitedAccess, false, pid)
	if err != nil {
		return 0, fmt.Errorf("OpenProcess(%d): %w", pid, err)
	}
	defer func() { _ = windows.CloseHandle(handle) }()

	var token windows.Token
	if err := windows.OpenProcessToken(handle, windows.TOKEN_QUERY, &token); err != nil {
		return 0, fmt.Errorf("OpenProcessToken(%d): %w", pid, err)
	}
	defer func() { _ = token.Close() }()

	var needed uint32
	_ = windows.GetTokenInformation(token, tokenIntegrityLevelClass, nil, 0, &needed)
	if needed == 0 {
		return 0, errors.New("GetTokenInformation returned empty length for integrity level")
	}
	buf := make([]byte, needed)
	if err := windows.GetTokenInformation(token, tokenIntegrityLevelClass, &buf[0], needed, &needed); err != nil {
		return 0, fmt.Errorf("GetTokenInformation(%d): %w", pid, err)
	}

	type tokenMandatoryLabel struct {
		Label windows.SIDAndAttributes
	}
	tml := (*tokenMandatoryLabel)(unsafe.Pointer(&buf[0]))
	if tml.Label.Sid == nil {
		return 0, errors.New("integrity SID is nil")
	}
	count := tml.Label.Sid.SubAuthorityCount()
	if count == 0 {
		return 0, errors.New("integrity SID has zero sub-authorities")
	}
	return tml.Label.Sid.SubAuthority(uint32(count - 1)), nil
}

// IsHighIntegrity reports whether an integrity level RID is elevated (High or System).
func IsHighIntegrity(rid uint32) bool {
	return rid >= securityMandatoryHighRID
}

// IsErrAccessDenied reports whether err represents a Windows access-denied condition.
func IsErrAccessDenied(err error) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && errno == windows.ERROR_ACCESS_DENIED
}
