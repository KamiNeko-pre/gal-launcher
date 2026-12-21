package session

import (
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

// ObservationState classifies a continuous process-tree evaluation.
type ObservationState string

const (
	ObservationKnown   ObservationState = "known"
	ObservationUnknown ObservationState = "unknown"
)

// ProcessSelection holds the result of evaluating a process snapshot against known session identities.
type ProcessSelection struct {
	State      ObservationState         `json:"state"`
	Reason     string                   `json:"reason,omitempty"`
	Identities []domain.ProcessIdentity `json:"identities,omitempty"`
	LivePIDs   []uint32                 `json:"livePids,omitempty"`
}

// SnapshotProvider reads the system process table.
type SnapshotProvider func() ([]domain.ProcessIdentity, error)

// Win32SnapshotProvider uses pure Go Win32 Toolhelp32 + GetProcessTimes.
func Win32SnapshotProvider() ([]domain.ProcessIdentity, error) {
	return win32.ProcessSnapshot()
}

// SelectSessionProcesses extends known (PID, CreationTime) chains using one consistent snapshot.
// Historical exited parents stay in known to catch delayed children spawned after shell exit,
// while excluding older pre-existing processes and refusing to follow reused parent PIDs.
// Unreadable snapshots or unreadable creation times on tracked PIDs return ObservationUnknown.
func SelectSessionProcesses(knownIdentities []domain.ProcessIdentity, table []domain.ProcessIdentity, tableErr error) ProcessSelection {
	if tableErr != nil {
		return ProcessSelection{State: ObservationUnknown, Reason: "process-table-unavailable"}
	}
	if table == nil {
		return ProcessSelection{State: ObservationUnknown, Reason: "process-table-unavailable"}
	}

	known := make(map[uint32]domain.ProcessIdentity, len(knownIdentities))
	for _, id := range knownIdentities {
		if id.PID > 0 && id.CreationTime > 0 {
			known[id.PID] = id
		}
	}
	if len(known) == 0 {
		return ProcessSelection{State: ObservationUnknown, Reason: "session-identity-unavailable"}
	}

	liveByPID := make(map[uint32]domain.ProcessIdentity, len(table))
	for _, row := range table {
		if row.PID > 0 {
			liveByPID[row.PID] = row
		}
	}

	// If any currently known PID is running in the snapshot without readable CreationTime
	// (e.g., access denied), we cannot distinguish our process from a reused PID -> freeze.
	for pid := range known {
		if cur, ok := liveByPID[pid]; ok && cur.CreationTime <= 0 {
			return ProcessSelection{State: ObservationUnknown, Reason: "identity-unreadable"}
		}
	}

	changed := true
	for changed {
		changed = false
		for _, child := range table {
			if child.PID == 0 {
				continue
			}
			if _, exists := known[child.PID]; exists {
				continue
			}
			parent, hasParent := known[child.ParentPID]
			if !hasParent || parent.ExactOnly {
				continue
			}
			// If a process with parent.PID is currently alive with a different CreationTime,
			// the OS reused that PID; never attribute the replacement's children to this session.
			if curParent, alive := liveByPID[parent.PID]; alive && curParent.CreationTime != parent.CreationTime {
				continue
			}
			// A child of our (non-reused) process whose identity cannot be read (e.g. a protected
			// process denying OpenProcess) may be the game itself: freeze instead of reporting exit.
			if child.CreationTime <= 0 {
				return ProcessSelection{State: ObservationUnknown, Reason: "identity-unreadable"}
			}
			// Child cannot predate its parent (protects against pre-existing processes & PID reuse).
			if child.CreationTime < parent.CreationTime {
				continue
			}
			known[child.PID] = child
			changed = true
		}
	}

	outIdentities := make([]domain.ProcessIdentity, 0, len(known))
	var livePIDs []uint32
	for _, id := range known {
		outIdentities = append(outIdentities, id)
		if live, ok := liveByPID[id.PID]; ok && live.CreationTime == id.CreationTime {
			livePIDs = append(livePIDs, id.PID)
		}
	}
	return ProcessSelection{
		State:      ObservationKnown,
		Identities: outIdentities,
		LivePIDs:   livePIDs,
	}
}
