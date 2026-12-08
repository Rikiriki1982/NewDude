// Package secret cifra le credenziali dei dispositivi con AES-256-GCM.
// La chiave arriva dalla variabile SECRET_KEY e non sta mai nel database.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
)

const prefix = "enc:"

type Box struct{ aead cipher.AEAD }

// New crea un Box dalla chiave. Con chiave vuota restituisce nil:
// le credenziali restano in chiaro (solo per sviluppo).
func New(key string) (*Box, error) {
	if key == "" {
		return nil, nil
	}
	k := sha256.Sum256([]byte(key))
	blk, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	return &Box{aead: g}, nil
}

func (b *Box) Seal(plain string) (string, error) {
	if b == nil || plain == "" {
		return plain, nil
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := b.aead.Seal(nonce, nonce, []byte(plain), nil)
	return prefix + base64.StdEncoding.EncodeToString(out), nil
}

func (b *Box) Open(s string) (string, error) {
	if !strings.HasPrefix(s, prefix) {
		return s, nil // valore in chiaro
	}
	if b == nil {
		return "", errors.New("credenziale cifrata ma SECRET_KEY non impostata")
	}
	raw, err := base64.StdEncoding.DecodeString(s[len(prefix):])
	if err != nil {
		return "", err
	}
	n := b.aead.NonceSize()
	if len(raw) < n {
		return "", errors.New("credenziale cifrata non valida")
	}
	p, err := b.aead.Open(nil, raw[:n], raw[n:], nil)
	return string(p), err
}
