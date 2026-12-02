package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// validateConnectTargetID enforces a strict numeric RustDesk peer ID (6 to 12
// ASCII digits) so untrusted strings can never inject CLI flags (e.g. "--...").
func validateConnectTargetID(raw string) (string, error) {
	clean := strings.ReplaceAll(strings.TrimSpace(raw), " ", "")
	if len(clean) < 6 || len(clean) > 12 {
		return "", fmt.Errorf("identifiant distant invalide")
	}
	for i := 0; i < len(clean); i++ {
		if clean[i] < '0' || clean[i] > '9' {
			return "", fmt.Errorf("identifiant distant invalide")
		}
	}
	return clean, nil
}

// writeConnectPasswordFile writes a one-shot 0600 handoff file for the remote
// session password so the secret is never exposed in process argv/cmdline.
// The engine deletes the file immediately after reading; a safety timer also
// removes it after 30 seconds if the engine exits early.
func writeConnectPasswordFile(password string) (string, error) {
	f, err := os.CreateTemp("", "relaisdesk-connect-*.pwd")
	if err != nil {
		return "", err
	}
	path := f.Name()
	if err := os.Chmod(path, 0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if _, err := f.WriteString(password); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	time.AfterFunc(30*time.Second, func() { _ = os.Remove(path) })
	return path, nil
}
