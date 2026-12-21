package iso

import (
	"gal-launcher-v2/internal/domain"
	"io/fs"
	"testing"
)

type reviewDisk struct {
	fakeVirtDisk
	token string
}

func (d *reviewDisk) AttachmentIdentity(string) (string, error) { return d.token, nil }
func (d *reviewDisk) DismountCurrentISO(path, token string) error {
	if d.token == token {
		return d.DismountISO(path)
	}
	return nil
}
func TestReviewRestoreISOMountByIncarnation(t *testing.T) {
	for _, tc := range []struct {
		name         string
		pre, changed bool
		want         int
	}{{"same", false, false, 1}, {"replaced", false, true, 0}, {"external", true, false, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			d := &reviewDisk{token: "pnp-arrival-A"}
			d.preAttached = tc.pre
			stat := func(string) (fs.FileInfo, error) { return fakeFileInfo{}, nil }
			a := NewMountManager(d, stat)
			res, err := a.Mount(`D:\games\x.iso`, domain.ISOPurposeGame)
			if err != nil {
				t.Fatal(err)
			}
			type leaseRecovery interface {
				LeaseProof(string) (string, string)
				RestoreLease(string, string, string)
			}
			aapi, ok := any(a).(leaseRecovery)
			if !ok {
				t.Fatal("no retained ISO lease proof")
			}
			path, token := aapi.LeaseProof(res.LeaseID)
			b := NewMountManager(d, stat)
			bapi := any(b).(leaseRecovery)
			bapi.RestoreLease(res.LeaseID, path, token)
			if tc.changed {
				d.token = "new-user-mount"
			}
			_, err = b.Release(res.LeaseID)
			if err != nil || d.dismountCall != tc.want {
				t.Fatalf("dismounted=%d wanted=%d err=%v", d.dismountCall, tc.want, err)
			}
		})
	}
}
