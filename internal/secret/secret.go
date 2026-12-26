// Package secret seals what flo must be able to read again: the passwords of SNMP and of other systems, and the
// address and key of a webhook. flo-api has only the public key, so the web server can store a secret and never read
// one. flo-worker has the private key. The standard library does the work (HPKE, RFC 9180).
package secret

import (
	"bytes"
	"crypto/ecdh"
	"crypto/hpke"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
)

// The scheme. A change of it needs a new first byte in what Seal gives.
var kem, kdf, aead = hpke.DHKEM(ecdh.X25519()), hpke.HKDFSHA256(), hpke.AES256GCM()

const scheme = 1

// ErrKey says that the value was sealed with another key, for another use, or changed.
var ErrKey = errors.New("a stored secret does not open with this key: type it again, or put the old key file back")

// NewKey makes a pair of keys as text for two files. flo setup writes them: worker.secret_key_file for flo-worker
// alone, and worker.public_key_file for flo-api too.
func NewKey() (private, public []byte, err error) {
	k, err := kem.GenerateKey()
	if err != nil {
		return nil, nil, err
	}
	raw, err := k.Bytes()
	if err != nil {
		return nil, nil, err
	}
	return line(raw), line(k.PublicKey().Bytes()), nil
}

func line(raw []byte) []byte { return append(base64.StdEncoding.AppendEncode(nil, raw), '\n') }

// maxKey is far more than the text of a key.
const maxKey = 4096

func readKey(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("the key file cannot be read: %w", err)
	}
	defer f.Close()
	text, err := io.ReadAll(io.LimitReader(f, maxKey))
	if err != nil {
		return nil, fmt.Errorf("the key file %s cannot be read: %w", path, err)
	}
	raw, err := base64.StdEncoding.AppendDecode(nil, bytes.TrimSpace(text))
	if err != nil {
		return nil, fmt.Errorf("%s is not a key file of flo", path) // never the text
	}
	return raw, nil
}

// Sealer has the public key.
type Sealer struct{ key hpke.PublicKey }

// NewSealer reads the file of the public key.
func NewSealer(path string) (*Sealer, error) {
	raw, err := readKey(path)
	if err != nil {
		return nil, err
	}
	key, err := kem.NewPublicKey(raw)
	if err != nil {
		return nil, fmt.Errorf("%s is not a public key of flo: %w", path, err)
	}
	return &Sealer{key}, nil
}

// Seal gives what may be stored. use names what the secret is for, such as "snmp": it opens for the same use only.
func (s *Sealer) Seal(use string, plain []byte) ([]byte, error) {
	sealed, err := hpke.Seal(s.key, kdf, aead, []byte("flo/"+use), plain)
	if err != nil {
		return nil, err
	}
	return append([]byte{scheme}, sealed...), nil
}

// Opener has the private key.
type Opener struct{ key hpke.PrivateKey }

// NewOpener reads the file of the private key.
func NewOpener(path string) (*Opener, error) {
	raw, err := readKey(path)
	if err != nil {
		return nil, err
	}
	key, err := kem.NewPrivateKey(raw)
	if err != nil {
		return nil, fmt.Errorf("%s is not a private key of flo", path)
	}
	return &Opener{key}, nil
}

// Open gives the secret back. Any mistake is ErrKey.
func (o *Opener) Open(use string, sealed []byte) ([]byte, error) {
	if len(sealed) == 0 || sealed[0] != scheme {
		return nil, ErrKey
	}
	plain, err := hpke.Open(o.key, kdf, aead, []byte("flo/"+use), sealed[1:])
	if err != nil {
		return nil, ErrKey
	}
	return plain, nil
}
