// Package platform holds everything that differs between operating systems.
package platform

import (
	"errors"
	"os"

	"github.com/zalando/go-keyring"
)

// keyringService keeps the secrets of a separate settings folder (RESTIBACK_HOME) apart from the normal ones.
func keyringService() string {
	if home := os.Getenv("RESTIBACK_HOME"); home != "" {
		return "Restiback " + home
	}
	return "Restiback"
}

// Names of the saved secrets.
const (
	SecretPassword = "backup password"
	SecretS3Key    = "s3 secret key"
)

// Secret reads a saved secret. It returns "" when there is none.
func Secret(name string) (string, error) {
	s, err := keyring.Get(keyringService(), name)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return s, err
}

// SetSecret saves a secret in the system's own password store.
func SetSecret(name, value string) error { return keyring.Set(keyringService(), name, value) }

// ForgetSecrets removes every saved secret from this PC.
func ForgetSecrets() error {
	for _, name := range []string{SecretPassword, SecretS3Key} {
		if err := keyring.Delete(keyringService(), name); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			return err
		}
	}
	return nil
}

// ErrInUse means another program has files open in a folder.
var ErrInUse = errors.New("another program is using this folder")
