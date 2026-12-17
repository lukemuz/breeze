package connectors

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"

	"github.com/lukemuz/breeze/internal/keystore"
)

type keySource func(ctx context.Context, id string, create bool) ([]byte, error)

func (m *Manager) vault(ctx context.Context, db *database, create bool) (cipher.AEAD, error) {
	fresh := db.Vault == ""
	if fresh {
		if !create {
			return nil, errors.New("missing connection key")
		}
		db.Vault = rand.Text()
	}
	key, err := m.key(ctx, db.Vault, fresh)
	if err != nil {
		return nil, err
	}
	return keystore.Cipher(key)
}

func (m *Manager) seal(ctx context.Context, db *database, id string, record *account, c credential) error {
	aead, err := m.vault(ctx, db, true)
	if err != nil {
		return err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	record.Secret = aead.Seal(nil, nil, b, []byte(id+"/"+record.Generation))
	return nil
}

func (m *Manager) open(ctx context.Context, db *database, id string, record account) (credential, error) {
	aead, err := m.vault(ctx, db, false)
	if err != nil {
		return credential{}, err
	}
	b, err := aead.Open(nil, nil, record.Secret, []byte(id+"/"+record.Generation))
	var c credential
	if err != nil || json.Unmarshal(b, &c) != nil || c.Access == "" {
		return credential{}, errors.New("could not unlock connection credentials")
	}
	return c, nil
}
