package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// signer is the name in the file of the trusted keys, and what they sign for.
const signer = "flo-release"

const (
	listFile      = "SHA256SUMS"
	signatureFile = "SHA256SUMS.sig"
)

// Files are the three files of a release: the package, the list with its checksum, and the signature of the list.
type Files struct{ Package, List, Signature string }

// verify checks first who signed the list, and then that the package is the one on it. Nothing is installed without both.
func (u *Updater) verify(ctx context.Context, f Files) error {
	list, err := readSmall(f.List)
	if err != nil {
		return err
	}
	if _, err := os.Stat(u.Signers); err != nil {
		return fmt.Errorf("the keys that may sign a release are missing: install the package of flo again: %w", err)
	}
	_, err = u.Run(ctx, Command{Args: []string{"ssh-keygen", "-Y", "verify", "-f", u.Signers, "-I", signer, "-n", signer, "-s", f.Signature}, In: bytes.NewReader(list), Limit: time.Minute})
	if err != nil {
		return fmt.Errorf("the signature is not one of flo: %w", err)
	}
	name := filepath.Base(f.Package)
	want, err := onList(string(list), name)
	if err != nil {
		return err
	}
	have, err := checksum(f.Package)
	if err != nil {
		return err
	}
	if have != want {
		return fmt.Errorf("%s is damaged or was changed: its checksum is not the signed one", name)
	}
	return nil
}

// onList finds the checksum of a file in the form of sha256sum. A name that stands twice could hide a second package.
func onList(list, name string) (string, error) {
	found := ""
	for line := range strings.Lines(list) {
		sum, file, ok := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
		if !ok || strings.TrimPrefix(strings.TrimPrefix(file, " "), "*") != name {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("%s stands twice in %s", name, listFile)
		}
		found = strings.ToLower(sum)
	}
	if found == "" {
		return "", fmt.Errorf("%s is not in %s", name, listFile)
	}
	return found, nil
}

func checksum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func readSmall(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxList+1))
	if err == nil && len(data) > maxList {
		err = fmt.Errorf("%s is larger than %d MB: it is no list of checksums", path, maxList>>20)
	}
	return data, err
}
