// Package keystore provides the local encryption keys used by Breeze.
package keystore

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/zalando/go-keyring"
)

// A desktop installation keeps the data key in its OS keyring. Headless
// installations can supply a protected key file outside the data directory.
// The daemon never falls back to plaintext or uses the API bearer as a key.
func Key(parent context.Context, id string, create bool) ([]byte, error) {
	if file := os.Getenv("BREEZE_CONNECTION_KEY_FILE"); file != "" {
		info, err := os.Lstat(file)
		if err != nil || !filepath.IsAbs(file) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != 32 {
			return nil, errors.New("BREEZE_CONNECTION_KEY_FILE must point to a private 32-byte file")
		}
		return os.ReadFile(file)
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	problem := errors.New("unlock the desktop keyring or configure BREEZE_CONNECTION_KEY_FILE")
	if create {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if keyring.Set("Breeze", id, base64.StdEncoding.EncodeToString(key)) != nil {
			return nil, problem
		}
		return key, nil
	}
	encoded, err := keyring.Get("Breeze", id)
	if err != nil && runtime.GOOS == "linux" {
		// Existing Linux vaults used different Secret Service attributes.
		// Only these old entries need the extra utility.
		ctx, cancel := context.WithTimeout(parent, 20*time.Second)
		defer cancel()
		var output []byte
		output, err = exec.CommandContext(ctx, "secret-tool", "lookup", "application", "breeze", "vault", id).Output()
		encoded = strings.TrimSpace(string(output))
	}
	if err != nil {
		return nil, problem
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil, problem
	}
	return key, nil
}

func Cipher(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
