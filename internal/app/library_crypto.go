package app

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"

	"github.com/baba983/vscroxy/locales"
	"golang.org/x/crypto/argon2"
)

// Envelope v1: authenticated header, 16-byte salt, then GCM's random nonce,
// encrypted versioned library JSON and tag. Never take KDF costs from a file.
const backupHeader = backupFormat + "\x00\x01"
const backupSaltBytes = 16
const transferBytes = 128 << 20

var errBackupPassword = errors.New("backup password required")

func backupCipher(password string, salt []byte) (cipher.AEAD, error) {
	key := argon2.IDKey([]byte(password), salt, 3, 64*1024, 4, 32)
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func sealBackup(data []byte, password string) ([]byte, error) {
	if password == "" {
		return nil, errBackupPassword
	}
	salt := make([]byte, backupSaltBytes)
	rand.Read(salt)
	aead, err := backupCipher(password, salt)
	if err != nil {
		return nil, err
	}
	header := append([]byte(backupHeader), salt...)
	return aead.Seal(bytes.Clone(header), nil, data, header), nil
}

func openBackup(data []byte, password string) ([]byte, error) {
	const offset = len(backupHeader) + backupSaltBytes
	if len(data) <= offset || !bytes.HasPrefix(data, []byte(backupHeader)) {
		return nil, errors.New(locales.InvalidLibraryBackup())
	}
	if password == "" {
		return nil, errBackupPassword
	}
	aead, err := backupCipher(password, data[len(backupHeader):offset])
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, nil, data[offset:], data[:offset])
	if err != nil {
		return nil, errors.New(locales.BackupLocked())
	}
	return plain, nil
}
