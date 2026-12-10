//go:build windows

package models

import (
	"context"
	"errors"
)

func (m *Manager) appendVision(context.Context, string, string, string, string, qwenUpgrade, bool) error {
	return errors.New("upgrading an existing vision file is unsupported on Windows")
}
