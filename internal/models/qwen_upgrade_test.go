//go:build !windows

package models

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestQwenVisionUpgrade(t *testing.T) {
	const prefix, full = "weights", "weightsencoder"
	for _, tc := range []struct {
		name, existing           string
		badTail, linked, success bool
	}{
		{"original", prefix, false, false, true},
		{"interrupted append", full[:10], false, false, true},
		{"wrong prefix", "WEIGHTS", false, false, false},
		{"corrupt partial encoder", prefix + "?", false, false, false},
		{"wrong download", prefix, true, false, false},
		{"active hard link", prefix, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := testManager(t.TempDir())
			if err := os.MkdirAll(m.ModelsDir, 0755); err != nil {
				t.Fatal(err)
			}
			entry, _ := Lookup("qwen4-35b-q4k")
			setCuratedHash(t, entry.Alias, sha256Hex(full))
			prev := qwenVisionUpgrades[entry.Alias]
			qwenVisionUpgrades[entry.Alias] = qwenUpgrade{int64(len(prefix)), int64(len(full)), sha256Hex(prefix)}
			t.Cleanup(func() { qwenVisionUpgrades[entry.Alias] = prev })
			path := filepath.Join(m.ModelsDir, entry.FileName)
			if err := os.WriteFile(path, []byte(tc.existing), 0644); err != nil {
				t.Fatal(err)
			}
			if tc.linked {
				if err := os.Link(path, filepath.Join(m.ModelsDir, DefaultModelSymlink)); err != nil {
					t.Fatal(err)
				}
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				start := len(tc.existing)
				if tc.linked || tc.existing == "WEIGHTS" {
					t.Error("unverified or linked prefix triggered a download")
				}
				if got, want := r.Header.Get("Range"), fmt.Sprintf("bytes=%d-%d", start, len(full)-1); got != want {
					t.Errorf("Range=%q, want %q", got, want)
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(full)-1, len(full)))
				w.WriteHeader(http.StatusPartialContent)
				if tc.badTail {
					io.WriteString(w, "ENCODER")
				} else {
					io.WriteString(w, full[start:])
				}
			}))
			defer srv.Close()
			withRepo(t, srv.URL)
			_, err := m.Download(t.Context(), entry.Alias, "", true)
			if (err == nil) != tc.success {
				t.Fatalf("download error = %v", err)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want := tc.existing
			if tc.success {
				want = full
			}
			if string(got) != want {
				t.Errorf("model=%q, want %q", got, want)
			}
		})
	}
}
