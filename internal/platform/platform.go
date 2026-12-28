// Package platform holds everything that differs between operating systems.
package platform

import (
	"errors"

	"github.com/zalando/go-keyring"
)

const keyringService = "Restiback"

// Names of the saved secrets.
const (
	SecretPassword = "backup password"
	SecretS3Key    = "s3 secret key"
)

// Secret reads a saved secret. It returns "" when there is none.
func Secret(name string) (string, error) {
	s, err := keyring.Get(keyringService, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return s, err
}

// SetSecret saves a secret in the system's own password store.
func SetSecret(name, value string) error { return keyring.Set(keyringService, name, value) }

// ErrInUse means another program has files open in a folder.
var ErrInUse = errors.New("another program is using this folder")
