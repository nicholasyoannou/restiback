package engine

import (
	"errors"
	"strings"

	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/restic"
)

var errFolderMissing = errors.New("the folder was not found")

func containsAny(s string, parts ...string) bool {
	s = strings.ToLower(s)
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func looksLikeConnection(s string) bool {
	return containsAny(s, "connection", "broken pipe", "timeout", "timed out", "no such host", "network", "unexpected eof",
		"ssh command exited", "unreachable", "reset by peer", "kex_exchange", "could not resolve", "i/o error", "connectex")
}

// Explain turns an error into something a person can act on. The original stays in Run.Detail.
func Explain(err error) string {
	switch restic.Code(err) {
	case restic.CodeWrongPassword:
		return "The backup password is wrong."
	case restic.CodeNoRepository:
		return "There is no backup at this address yet."
	case restic.CodeLocked:
		return "Another program is working on this backup. Try again in a few minutes."
	}
	s := err.Error()
	switch {
	case errors.Is(err, errFolderMissing):
		return "The folder was not found. It may have been moved, renamed or deleted, or its drive is not connected."
	case errors.Is(err, platform.ErrInUse):
		return "Another program is using this folder. Close it, then try again. The permanent copy is saved and nothing was removed."
	case containsAny(s, "permission denied (publickey", "unable to authenticate"):
		return "The storage did not accept the login."
	case containsAny(s, "host key verification failed", "key mismatch"):
		return "The storage server's identity has changed, so Restiback did not connect. If you did not expect this, check with your provider."
	case containsAny(s, "no space left", "not enough space", "disk quota", "quota exceeded", "failure (4)"):
		return "There is not enough space left."
	case looksLikeConnection(s):
		return "The connection to the storage was lost. Check your internet connection."
	}
	return strings.ToUpper(s[:min(1, len(s))]) + s[min(1, len(s)):]
}

func explainFile(s string) string {
	switch {
	case containsAny(s, "being used by another process", "locked a portion"):
		return "In use by another program"
	case containsAny(s, "access is denied", "permission denied"):
		return "No permission to read it"
	case containsAny(s, "cannot find the file", "cannot find the path", "no such file"):
		return "Disappeared while it was being saved"
	case containsAny(s, "unsupported file type"):
		return "A special link and not a real file, so there is nothing to save"
	}
	return s
}
