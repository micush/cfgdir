package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
)

// sealMagic starts every sealed file, so a file of another kind is told apart from one that is damaged.
var sealMagic = []byte("CFGDIR1\n")

// Sealer encrypts what is stored.  The configurations are kept unfiltered, so anyone who can read the synced folder or a copy of the disk
// must not be able to read them: the key is derived from the cluster secret, which every node has and no
// file of the folder holds.
//
// Two kinds of key exist.  Without a passphrase it is derived from the cluster secret.  With one (keys.go) it is derived from the
// passphrase, which the operator controls and which is in no file.  A Sealer seals with its first key and opens with any of them, so
// files sealed under the previous key stay readable while they are sealed again.
type Sealer struct{ keys [][32]byte }

// IsSealed says whether b is a sealed file (it starts with the magic).  A configuration never does.
func IsSealed(b []byte) bool { return bytes.HasPrefix(b, sealMagic) }

// NewSealer derives the key from the cluster secret.  An empty secret is refused: it would make the key a constant.
func NewSealer(secret []byte) (*Sealer, error) {
	if len(secret) == 0 {
		return nil, errors.New("no cluster secret yet: the node has not been set up")
	}
	return NewSealerKeys(clusterKey(secret)), nil
}

func clusterKey(secret []byte) [32]byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("cfgdir-store-v1"))
	var k [32]byte
	copy(k[:], m.Sum(nil))
	return k
}

// NewSealerKeys seals with the first key and opens with any.
func NewSealerKeys(keys ...[32]byte) *Sealer { return &Sealer{keys: keys} }

func gcmOf(k [32]byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

// Seal returns magic, nonce and ciphertext.  The name of the file is the additional data, so a file copied over another is refused.
func (s *Sealer) Seal(plain []byte, aad string) ([]byte, error) {
	g, err := gcmOf(s.keys[0])
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append(append([]byte{}, sealMagic...), nonce...)
	return g.Seal(out, nonce, plain, []byte(aad)), nil
}

// Open is the reverse of Seal.
func (s *Sealer) Open(b []byte, aad string) ([]byte, error) {
	n := len(sealMagic)
	for _, k := range s.keys {
		g, err := gcmOf(k)
		if err != nil {
			return nil, err
		}
		if len(b) < n+g.NonceSize()+g.Overhead() || string(b[:n]) != string(sealMagic) {
			return nil, errors.New("not a sealed file")
		}
		nonce := b[n : n+g.NonceSize()]
		if p, err := g.Open(nil, nonce, b[n+g.NonceSize():], []byte(aad)); err == nil {
			return p, nil
		}
	}
	return nil, errors.New("cannot be opened: the passphrase or cluster secret is not the one it was sealed with, or the file is damaged")
}
