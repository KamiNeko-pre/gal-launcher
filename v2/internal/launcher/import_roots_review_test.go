package launcher

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestReviewMultipleRootsKeepActualPaths(t *testing.T) {
	base := t.TempDir()
	roots := []string{filepath.Join(base, "A; B"), filepath.Join(base, "C")}
	for _, r := range roots {
		if err := os.Mkdir(r, 0755); err != nil {
			t.Fatal(err)
		}
	}
	res, err := ScanMultipleRoots(context.Background(), roots, ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res)
	var v struct{ RootPaths []string }
	json.Unmarshal(b, &v)
	if !reflect.DeepEqual(v.RootPaths, roots) {
		t.Fatalf("rescan lost root boundaries: %+v", v)
	}
}
