package snmptest

import (
	"crypto/aes"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/binary"
	"hash"
)

// User is who may ask with v3. Empty protocols mean that the user needs none.
type User struct {
	Name, Auth, Priv         string // Auth is SHA, SHA-256 or SHA-512, Priv is AES or AES-256
	AuthSecret, PrivSecret   string
	authKey, privKey         []byte
	digest                   func() hash.Hash
	digestLength, privLength int
}

var digests = map[string]struct {
	make   func() hash.Hash
	length int
}{"SHA": {sha1.New, 12}, "SHA-256": {sha256.New, 24}, "SHA-512": {sha512.New, 48}} // RFC 3414 and RFC 7860

// localize makes the keys of the user for one engine (RFC 3414, A.2).
func (u *User) localize(engine []byte) {
	if u.Auth == "" {
		return
	}
	d := digests[u.Auth]
	u.digest, u.digestLength = d.make, d.length
	u.authKey = u.key([]byte(u.AuthSecret), engine)
	if u.Priv == "" {
		return
	}
	u.privLength = map[string]int{"AES": 16, "AES-256": 32}[u.Priv]
	u.privKey = u.key([]byte(u.PrivSecret), engine)
	for len(u.privKey) < u.privLength { // the way of Cisco: the key so far is the next secret
		u.privKey = append(u.privKey, u.key(u.privKey, engine)...)
	}
	u.privKey = u.privKey[:u.privLength]
}

func (u *User) key(secret, engine []byte) []byte {
	h := u.digest()
	const total = 1 << 20
	long := make([]byte, 0, total+len(secret))
	for len(long) < total {
		long = append(long, secret...)
	}
	h.Write(long[:total])
	k := h.Sum(nil)
	h.Reset()
	h.Write(k)
	h.Write(engine)
	h.Write(k)
	return h.Sum(nil)
}

func (u *User) sign(whole []byte) []byte {
	m := hmac.New(u.digest, u.authKey)
	m.Write(whole)
	return m.Sum(nil)[:u.digestLength]
}

func (u *User) signed(whole, digest []byte) bool {
	return subtle.ConstantTimeCompare(u.sign(whole), digest) == 1
}

// crypt is AES in the mode CFB (RFC 3826). The standard library warns of that mode, and SNMP has no other.
func (u *User) crypt(text, salt []byte, boots, seconds int, encrypt bool) []byte {
	block, err := aes.NewCipher(u.privKey)
	if err != nil {
		panic(err) // the length is one of the two above
	}
	before := binary.BigEndian.AppendUint32(nil, uint32(boots))
	before = append(binary.BigEndian.AppendUint32(before, uint32(seconds)), salt...)
	out := make([]byte, len(text))
	for at := 0; at < len(text); at += aes.BlockSize {
		end := min(at+aes.BlockSize, len(text))
		mask := make([]byte, aes.BlockSize)
		block.Encrypt(mask, before)
		subtle.XORBytes(out[at:end], text[at:end], mask)
		if before = out[at:end]; !encrypt {
			before = text[at:end]
		}
	}
	return out
}
