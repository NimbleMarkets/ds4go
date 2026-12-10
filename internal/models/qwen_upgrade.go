//go:build !windows

package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// Checking the prefix can read over 100 GiB before the first network request.
type upgradeReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r upgradeReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(b)
}

func (m *Manager) appendVision(ctx context.Context, path, url, token, finalSHA string, u qwenUpgrade, force bool) error {
	f, err := os.OpenFile(path, os.O_RDWR|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	// Coordinate with upstream's downloader, which locks the GGUF itself.
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		return fmt.Errorf("make a private copy of linked model %s before upgrading", path)
	}
	start := st.Size()
	if start < u.prefixSize || start > u.finalSize {
		return fmt.Errorf("unexpected model size %d", start)
	}
	digest := sha256.New()
	prefix := upgradeReader{ctx, f}
	if _, err := io.CopyN(digest, prefix, u.prefixSize); err != nil {
		return err
	}
	if got := hex.EncodeToString(digest.Sum(nil)); got != u.prefixSHA {
		return hashMismatchError{Path: path, Got: got, Want: u.prefixSHA}
	}
	if _, err := io.CopyN(digest, prefix, start-u.prefixSize); err != nil {
		return err
	}
	if start == u.finalSize {
		if got := hex.EncodeToString(digest.Sum(nil)); got != finalSHA {
			return hashMismatchError{Path: path, Got: got, Want: finalSHA}
		}
		return nil
	}
	remaining := u.finalSize - start
	if !force {
		if err := m.checkDiskSpace(filepath.Dir(path), filepath.Base(path), 2*remaining, 0); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, u.finalSize-1))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := m.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	wantRange := fmt.Sprintf("bytes %d-%d/%d", start, u.finalSize-1, u.finalSize)
	if resp.StatusCode != http.StatusPartialContent || resp.Header.Get("Content-Range") != wantRange {
		return fmt.Errorf("vision download requires %s, got %s %q", wantRange, resp.Status, resp.Header.Get("Content-Range"))
	}
	tail, err := os.CreateTemp(filepath.Dir(path), ".qwen-vision-*")
	if err != nil {
		return err
	}
	defer os.Remove(tail.Name())
	defer tail.Close()
	n, err := io.Copy(io.MultiWriter(tail, digest), io.LimitReader(resp.Body, remaining+1))
	if err != nil {
		return err
	}
	if n != remaining {
		return fmt.Errorf("vision download returned %d bytes, want %d", n, remaining)
	}
	if got := hex.EncodeToString(digest.Sum(nil)); got != finalSHA {
		return hashMismatchError{Path: path, Got: got, Want: finalSHA}
	}
	if _, err := tail.Seek(0, io.SeekStart); err != nil {
		return err
	}
	// Set and Remove take the same state lock. Recheck the pathname after the
	// network transfer so a newly activated (hard-linked) file stays intact.
	state, err := m.lockState()
	if err != nil {
		return err
	}
	defer state.Close()
	current, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(st, current) || current.Size() != start || current.ModTime() != st.ModTime() || current.Sys().(*syscall.Stat_t).Nlink != 1 {
		return fmt.Errorf("model changed or was linked during upgrade: %s", path)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err = io.CopyN(f, upgradeReader{ctx, tail}, remaining); err == nil {
		err = f.Sync()
	}
	if err != nil {
		return errors.Join(err, f.Truncate(start), f.Sync())
	}
	return nil
}
