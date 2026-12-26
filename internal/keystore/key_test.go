package keystore

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestPrivateKeyFileAndAuthenticatedCipher(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	t.Setenv("BREEZE_CONNECTION_KEY_FILE", path)
	for _, tc := range []struct {
		size int
		perm os.FileMode
	}{{31, 0600}, {32, 0644}, {33, 0600}, {32, 0600}} {
		if err := os.WriteFile(path, make([]byte, tc.size), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, tc.perm); err != nil {
			t.Fatal(err)
		}
		key, err := Key(t.Context(), "test", true)
		if (err == nil) != (tc.size == 32 && tc.perm == 0600) {
			t.Fatal(tc, err)
		}
		if err != nil {
			continue
		}
		aead, err := Cipher(key)
		if err != nil {
			t.Fatal(err)
		}
		msg := []byte("secret")
		sealed := aead.Seal(nil, nil, msg, []byte("test"))
		if bytes.Equal(sealed, aead.Seal(nil, nil, msg, []byte("test"))) {
			t.Fatal("nonce reused")
		}
		if _, err := aead.Open(nil, nil, sealed, []byte("another")); err == nil {
			t.Fatal("accepted wrong binding")
		}
	}
}

func TestDesktopKeyringWithoutUtilities(t *testing.T) {
	t.Setenv("BREEZE_CONNECTION_KEY_FILE", "")
	t.Setenv("PATH", t.TempDir())
	keyring.MockInit()
	key, err := Key(t.Context(), "new", true)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := Key(t.Context(), "new", false)
	if err != nil || len(loaded) != 32 || !bytes.Equal(key, loaded) {
		t.Fatal("keyring roundtrip failed", err)
	}
}
