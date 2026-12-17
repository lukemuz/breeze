// Package keystore provides the local encryption keys used by Breeze.
package keystore

import (
	"bytes"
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
	native := runtime.GOOS == "windows" || runtime.GOOS == "darwin"
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	problem := errors.New("unlock the desktop keyring or configure BREEZE_CONNECTION_KEY_FILE")
	// Preserve the attributes of existing Linux Secret Service entries.
	attrs := []string{"application", "breeze", "vault", id}
	if !native {
		problem = errors.New("unlock the desktop keyring and install secret-tool or configure BREEZE_CONNECTION_KEY_FILE")
	}
	if create {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		encoded := base64.StdEncoding.EncodeToString(key)
		if native {
			if keyring.Set("Breeze", id, encoded) != nil {
				return nil, problem
			}
		} else {
			cmd := exec.CommandContext(ctx, "secret-tool", append([]string{"store", "--label=Breeze"}, attrs...)...)
			cmd.Stdin = bytes.NewBufferString(encoded)
			if cmd.Run() != nil {
				return nil, problem
			}
		}
		return key, nil
	}
	var encoded string
	var err error
	if native {
		encoded, err = keyring.Get("Breeze", id)
	} else {
		var output []byte
		output, err = exec.CommandContext(ctx, "secret-tool", append([]string{"lookup"}, attrs...)...).Output()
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
