package secret

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func pair(t *testing.T) (*Sealer, *Opener, string) {
	t.Helper()
	private, public, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, text := range map[string][]byte{"worker.key": private, "worker.pub": public} {
		if err := os.WriteFile(filepath.Join(dir, name), text, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := NewSealer(filepath.Join(dir, "worker.pub"))
	if err != nil {
		t.Fatal(err)
	}
	o, err := NewOpener(filepath.Join(dir, "worker.key"))
	if err != nil {
		t.Fatal(err)
	}
	return s, o, dir
}

func TestASecretComesBack(t *testing.T) {
	s, o, _ := pair(t)
	plain := []byte("a made-up community")
	one, err := s.Seal("snmp", plain)
	if err != nil {
		t.Fatal(err)
	}
	two, _ := s.Seal("snmp", plain) // the first call went well
	if bytes.Contains(one, plain) || bytes.Equal(one, two) {
		t.Error("a sealed secret shows what it holds, or that two are the same")
	}
	if got, err := o.Open("snmp", one); err != nil || !bytes.Equal(got, plain) {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestWhatDoesNotOpen(t *testing.T) {
	s, o, _ := pair(t)
	_, other, _ := pair(t)
	sealed, err := s.Seal("snmp", []byte("made-up"))
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Clone(sealed)
	changed[len(changed)-1] ^= 1
	for name, try := range map[string]func() ([]byte, error){
		"another key":    func() ([]byte, error) { return other.Open("snmp", sealed) },
		"another use":    func() ([]byte, error) { return o.Open("webhook", sealed) },
		"a changed byte": func() ([]byte, error) { return o.Open("snmp", changed) },
		"cut short":      func() ([]byte, error) { return o.Open("snmp", sealed[:5]) },
		"nothing":        func() ([]byte, error) { return o.Open("snmp", nil) },
	} {
		if got, err := try(); !errors.Is(err, ErrKey) || got != nil {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestTheWrongFile(t *testing.T) {
	_, _, dir := pair(t)
	if err := os.WriteFile(filepath.Join(dir, "text"), []byte("made-up words"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"text", "none"} {
		if _, err := NewOpener(filepath.Join(dir, name)); err == nil || bytes.Contains([]byte(err.Error()), []byte("made-up")) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
