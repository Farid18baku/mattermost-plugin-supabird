package supabird

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
)

func gcm(secret string) (cipher.AEAD, error) {
	if secret == "" {
		return nil, errors.New("no encryption key")
	}
	sum := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Encrypt seals data with AES-GCM; the key is derived from the plugin's generated EncryptionKey setting.
func Encrypt(secret string, plain []byte) ([]byte, error) {
	g, err := gcm(secret)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return g.Seal(nonce, nonce, plain, nil), nil
}

// Decrypt opens data made by Encrypt.
func Decrypt(secret string, data []byte) ([]byte, error) {
	g, err := gcm(secret)
	if err != nil {
		return nil, err
	}
	if len(data) < g.NonceSize() {
		return nil, errors.New("short ciphertext")
	}
	return g.Open(nil, data[:g.NonceSize()], data[g.NonceSize():], nil)
}
