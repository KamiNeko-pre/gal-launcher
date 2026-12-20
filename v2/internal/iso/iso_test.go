package iso

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

type fakeFileInfo struct{}

func (fakeFileInfo) Name() string       { return "disc.iso" }
func (fakeFileInfo) Size() int64        { return 2048 }
func (fakeFileInfo) Mode() fs.FileMode  { return 0o644 }
func (fakeFileInfo) ModTime() time.Time { return time.Now() }
func (fakeFileInfo) IsDir() bool        { return false }
func (fakeFileInfo) Sys() any           { return nil }

type fakeVirtDisk struct {
	mu           sync.Mutex
	mountCalls   int
	dismountCall int
	preAttached  bool
	dismountErrs []error
}

func (f *fakeVirtDisk) MountISO(imagePath string) (win32.VirtualDiskAttachment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mountCalls++
	root := `G:\`
	return win32.VirtualDiskAttachment{
		ImagePath:      imagePath,
		AttachedBefore: f.preAttached,
		MountedByUs:    !f.preAttached,
		Volumes:        []domain.ISOVolume{{Index: 0, Label: "GAME", FileSystem: "UDF", RootPath: &root}},
		Entries:        []domain.ISOEntry{{VolumeIndex: 0, Name: "start.exe", RelativePath: "bin/start.exe"}},
	}, nil
}

func (f *fakeVirtDisk) DismountISO(string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dismountCall++
	if len(f.dismountErrs) > 0 {
		err := f.dismountErrs[0]
		f.dismountErrs = f.dismountErrs[1:]
		return err
	}
	return nil
}

type fakeSessionChecker struct {
	active map[string]bool
}

func (f *fakeSessionChecker) HasActiveSessionForLease(id string) bool { return f.active[id] }
func (f *fakeSessionChecker) ActiveISOLeaseIDs() []string {
	var out []string
	for id, ok := range f.active {
		if ok {
			out = append(out, id)
		}
	}
	return out
}

type fakeTimer struct {
	fn        func()
	cancelled bool
}

func (t *fakeTimer) Stop() bool {
	t.cancelled = true
	return true
}

func TestMountOwnershipAndSharedLeases(t *testing.T) {
	statOK := func(string) (fs.FileInfo, error) { return fakeFileInfo{}, nil }

	// 1. Pre-mounted ISO is never claimed or dismounted.
	pre := &fakeVirtDisk{preAttached: true}
	mgrPre := NewMountManager(pre, statOK)
	mPre, err := mgrPre.Mount(`D:\Games\disc.iso`, domain.ISOPurposeInstaller)
	if err != nil {
		t.Fatalf("Mount failed: %v", err)
	}
	if mPre.MountedByUs || mPre.ShouldRecordPlayTime {
		t.Fatalf("expected pre-attached installer ISO not owned & not timed, got %+v", mPre)
	}
	if ok, rErr := mgrPre.Release(mPre.LeaseID); !ok || rErr != nil || pre.dismountCall != 0 {
		t.Fatalf("expected zero dismount calls for pre-attached ISO, got ok=%v err=%v calls=%d", ok, rErr, pre.dismountCall)
	}

	// 2. Shared leases keep ISO mounted until last lease releases.
	owned := &fakeVirtDisk{}
	mgr := NewMountManager(owned, statOK)
	l1, err := mgr.Mount(`D:\Games\disc.iso`, domain.ISOPurposeGame)
	if err != nil || !l1.ShouldRecordPlayTime {
		t.Fatalf("first mount failed: %+v err=%v", l1, err)
	}
	l2, err := mgr.Mount(`d:\games\DISC.ISO`, domain.ISOPurposeDataDisc)
	if err != nil || owned.mountCalls != 1 {
		t.Fatalf("expected shared mount without second attach, calls=%d err=%v", owned.mountCalls, err)
	}
	_, _ = mgr.Release(l1.LeaseID)
	if owned.dismountCall != 0 {
		t.Fatalf("expected no dismount while second lease active, calls=%d", owned.dismountCall)
	}
	_, _ = mgr.Release(l2.LeaseID)
	if owned.dismountCall != 1 {
		t.Fatalf("expected dismount once last lease released, calls=%d", owned.dismountCall)
	}

	// 3. Error distinctions: permission error must NOT become ErrNotFound.
	permMgr := NewMountManager(owned, func(string) (fs.FileInfo, error) { return nil, fs.ErrPermission })
	if _, err := permMgr.Mount(`D:\Games\disc.iso`, domain.ISOPurposeGame); err == nil {
		t.Fatal("expected permission error")
	} else if code, _ := domain.ErrorCodeOf(err); code != domain.ErrIO {
		t.Fatalf("expected ErrIO for permission failure, got %s (%v)", code, err)
	}
}

func TestResolveISOVolumeSafety(t *testing.T) {
	fRoot, gRoot := `F:\`, `G:\`
	idx1 := 1
	vols := []domain.ISOVolume{
		{Index: 0, Label: "Data", FileSystem: "UDF", RootPath: &fRoot},
		{Index: 1, Label: "Game", FileSystem: "UDF", RootPath: &gRoot},
	}
	matched := ResolveISOVolume(VolumeQuery{
		Volumes:        vols,
		RelativePath:   `bin\start.exe`,
		VolumeIndex:    &idx1,
		VolumeLabel:    "Game",
		FileExistsFunc: func(p string) bool { return strings.EqualFold(p, `G:\bin\start.exe`) },
	})
	if matched == nil || *matched.RootPath != `G:\` {
		t.Fatalf("expected G:\\ matched by label + path, got %+v", matched)
	}

	// Ambiguous anonymous volumes must return nil rather than guessing.
	anon := []domain.ISOVolume{
		{Index: 0, Label: "", FileSystem: "UDF", RootPath: &fRoot},
		{Index: 1, Label: "", FileSystem: "UDF", RootPath: &gRoot},
	}
	if got := ResolveISOVolume(VolumeQuery{
		Volumes:        anon,
		RelativePath:   "start.exe",
		VolumeIndex:    &idx1,
		FileExistsFunc: func(string) bool { return true },
	}); got != nil {
		t.Fatalf("expected nil on ambiguous anonymous volumes, got %+v", got)
	}

	// Unique volume identity without confirmed entry must refuse launch.
	if got := ResolveISOVolume(VolumeQuery{
		Volumes:        []domain.ISOVolume{{Index: 0, Label: "Game", FileSystem: "UDF", RootPath: &fRoot}},
		RelativePath:   `old\start.exe`,
		VolumeLabel:    "Game",
		VolumeFS:       "UDF",
		FileExistsFunc: func(string) bool { return false },
	}); got != nil {
		t.Fatalf("expected nil when saved entry missing on unique volume, got %+v", got)
	}
}

func TestLifecycleGuardsRetryAndBeforeQuit(t *testing.T) {
	backend := &fakeVirtDisk{
		dismountErrs: []error{errors.New("volume is busy"), nil},
	}
	mounts := NewMountManager(backend, func(string) (fs.FileInfo, error) { return fakeFileInfo{}, nil })
	sessions := &fakeSessionChecker{active: make(map[string]bool)}
	var scheduledTimers []*fakeTimer
	var pendingEvents []string

	lm := NewLifecycleManager(LifecycleConfig{
		Mounts:     mounts,
		Sessions:   sessions,
		RetryDelay: 15 * time.Second,
		AfterFunc: func(_ time.Duration, fn func()) TimerHandle {
			ft := &fakeTimer{fn: fn}
			scheduledTimers = append(scheduledTimers, ft)
			return ft
		},
		ShutdownWait: time.Millisecond,
		ShutdownTry:  3,
		OnPendingUI:  func(id, _ string) { pendingEvents = append(pendingEvents, id) },
	})

	mountRes, err := lm.Mounts().Mount(`D:\Games\disc.iso`, domain.ISOPurposeGame)
	if err != nil {
		t.Fatal(err)
	}
	leaseID := mountRes.LeaseID

	// 1. Before launch dispatch: pending confirmation protects ISO.
	if !lm.BeginLaunchAttempt(leaseID) {
		t.Fatal("BeginLaunchAttempt should succeed before quit")
	}
	if block := lm.Release(leaseID); !block.Blocked || block.Reason != "launch-unconfirmed" {
		t.Fatalf("expected launch-unconfirmed block, got %+v", block)
	}

	// 2. Promote to active session: still protected as game-running.
	sessions.active[leaseID] = true
	lm.PromoteToSession(leaseID)
	if block := lm.Release(leaseID); !block.Blocked || block.Reason != "game-running" {
		t.Fatalf("expected game-running block, got %+v", block)
	}

	// 3. End game session -> first release fails ("volume is busy") -> retry scheduled -> retry succeeds!
	sessions.active[leaseID] = false
	rel := lm.Release(leaseID)
	if rel.Released || !rel.RetryScheduled || len(scheduledTimers) != 1 || len(pendingEvents) != 1 {
		t.Fatalf("expected retry scheduled & UI notified on busy volume, got %+v timers=%d", rel, len(scheduledTimers))
	}
	scheduledTimers[0].fn()
	if backend.dismountCall != 2 || len(lm.Mounts().LeaseIDs()) != 0 {
		t.Fatalf("expected retry dismount to succeed and clear lease, dismounts=%d leases=%v", backend.dismountCall, lm.Mounts().LeaseIDs())
	}

	// 4. BeforeQuit while another game is running / unconfirmed MUST NOT unmount protected ISOs,
	// while releasing unblocked ISOs cleanly.
	runningMount, err := lm.Mounts().Mount(`D:\Games\running.iso`, domain.ISOPurposeGame)
	if err != nil {
		t.Fatal(err)
	}
	sessions.active[runningMount.LeaseID] = true
	unconfirmedMount, err := lm.Mounts().Mount(`D:\Games\unconfirmed.iso`, domain.ISOPurposeGame)
	if err != nil {
		t.Fatal(err)
	}
	lm.BeginLaunchAttempt(unconfirmedMount.LeaseID)
	idleMount, err := lm.Mounts().Mount(`D:\Games\idle.iso`, domain.ISOPurposeDataDisc)
	if err != nil {
		t.Fatal(err)
	}

	dismountsBeforeQuit := backend.dismountCall
	quitOutcomes := lm.BeforeQuit(context.Background())
	if !quitOutcomes[runningMount.LeaseID].Blocked || quitOutcomes[runningMount.LeaseID].Reason != "game-running" {
		t.Fatalf("BeforeQuit must preserve running game ISO: %+v", quitOutcomes[runningMount.LeaseID])
	}
	if !quitOutcomes[unconfirmedMount.LeaseID].Blocked || quitOutcomes[unconfirmedMount.LeaseID].Reason != "launch-unconfirmed" {
		t.Fatalf("BeforeQuit must preserve unconfirmed launch ISO: %+v", quitOutcomes[unconfirmedMount.LeaseID])
	}
	if !quitOutcomes[idleMount.LeaseID].Released {
		t.Fatalf("BeforeQuit should release idle ISO: %+v", quitOutcomes[idleMount.LeaseID])
	}
	if backend.dismountCall != dismountsBeforeQuit+1 {
		t.Fatalf("expected exactly 1 dismount during BeforeQuit (idle only), got %d", backend.dismountCall-dismountsBeforeQuit)
	}

	// 5. BeginLaunchAttempt rejected once quit cleanup started; RetainUncertain still protects
	// leases whose frozen session ended without proof of process exit.
	if lm.BeginLaunchAttempt("another") {
		t.Fatal("expected BeginLaunchAttempt refused after BeforeQuit started")
	}
	lm.RetainUncertain(idleMount.LeaseID)
	if block := lm.Release(idleMount.LeaseID); !block.Blocked || block.Reason != "launch-unconfirmed" {
		t.Fatalf("RetainUncertain must keep lease blocked even after quitStarted, got %+v", block)
	}
}

func TestISOLifecycleLiveWindowsVirtDiskSmoke(t *testing.T) {
	isoPath := filepath.Join(t.TempDir(), "lifecycle-smoke.iso")
	if err := writeTestISO(isoPath, "GALISO", "START.EXE", []byte("stub")); err != nil {
		t.Fatal(err)
	}
	lm := NewLifecycleManager(LifecycleConfig{
		Mounts:       NewMountManager(win32.WindowsVirtDisk{}, nil),
		ShutdownWait: 100 * time.Millisecond,
	})
	t.Cleanup(func() {
		_ = win32.WindowsVirtDisk{}.DismountISO(isoPath)
	})

	mounted, err := lm.Mounts().Mount(isoPath, domain.ISOPurposeGame)
	if err != nil {
		t.Fatalf("live Mount failed: %v", err)
	}
	vol := ResolveISOVolume(VolumeQuery{
		Volumes:      mounted.Volumes,
		RelativePath: "START.EXE",
		VolumeLabel:  "GALISO",
		Entries:      mounted.Entries,
	})
	if vol == nil || vol.RootPath == nil {
		t.Fatalf("failed to resolve live mounted ISO volume: %+v", mounted)
	}
	lm.BeginLaunchAttempt(mounted.LeaseID)
	if res := lm.Release(mounted.LeaseID); !res.Blocked {
		t.Fatalf("expected live lease blocked while launch unconfirmed, got %+v", res)
	}
	lm.ClearUncertain(mounted.LeaseID)
	outcomes := lm.BeforeQuit(context.Background())
	if !outcomes[mounted.LeaseID].Released {
		t.Fatalf("expected BeforeQuit to release unblocked live ISO, got %+v", outcomes)
	}
}

func writeTestISO(outPath, volLabel, fileName string, content []byte) error {
	const sectorSize = 2048
	const totalSectors = 24
	buf := make([]byte, totalSectors*sectorSize)
	put16 := func(d []byte, v uint16) { d[0], d[1], d[2], d[3] = byte(v), byte(v>>8), byte(v>>8), byte(v) }
	put32 := func(d []byte, v uint32) {
		d[0], d[1], d[2], d[3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
		d[4], d[5], d[6], d[7] = byte(v>>24), byte(v>>16), byte(v>>8), byte(v)
	}
	pvd := buf[16*sectorSize : 17*sectorSize]
	pvd[0] = 1
	copy(pvd[1:6], "CD001")
	pvd[6] = 1
	for i := 8; i < 72; i++ {
		pvd[i] = ' '
	}
	copy(pvd[40:72], volLabel)
	put32(pvd[80:88], totalSectors)
	put16(pvd[120:124], 1)
	put16(pvd[124:128], 1)
	put16(pvd[128:132], sectorSize)
	root := pvd[156 : 156+34]
	root[0] = 34
	put32(root[2:10], 18)
	put32(root[10:18], sectorSize)
	root[25] = 2
	put16(root[28:32], 1)
	root[32] = 1
	vdst := buf[17*sectorSize : 18*sectorSize]
	vdst[0] = 0xff
	copy(vdst[1:6], "CD001")
	vdst[6] = 1
	dir := buf[18*sectorSize : 19*sectorSize]
	off := 0
	putEntry := func(lba, size uint32, flags byte, id []byte) {
		recLen := 33 + len(id)
		if recLen%2 == 1 {
			recLen++
		}
		r := dir[off : off+recLen]
		r[0] = byte(recLen)
		put32(r[2:10], lba)
		put32(r[10:18], size)
		r[25] = flags
		put16(r[28:32], 1)
		r[32] = byte(len(id))
		copy(r[33:], id)
		off += recLen
	}
	putEntry(18, sectorSize, 2, []byte{0})
	putEntry(18, sectorSize, 2, []byte{1})
	putEntry(19, uint32(len(content)), 0, []byte(strings.ToUpper(fileName)+";1"))
	copy(buf[19*sectorSize:], content)
	return os.WriteFile(outPath, buf, 0o644)
}
