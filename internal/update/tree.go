package update

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"syscall"
)

// mirror makes the folder to like the folder from: the same files, folders and links, with their owners and modes. What
// from does not have goes. only names the entries to look at, and nil means all of them. Some of the folders belong to a
// service, so root goes through os.Root: a link that such an account puts there leads nowhere else.
func mirror(from, to string, only []string) error {
	src, err := os.OpenRoot(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenRoot(to)
	if err != nil {
		return err
	}
	defer dst.Close()
	return mirrorRoot(src, dst, only)
}

func mirrorRoot(src, dst *os.Root, only []string) error {
	names := map[string]bool{}
	for _, name := range only {
		names[name] = true
	}
	if only == nil {
		for _, root := range []*os.Root{src, dst} {
			entries, err := fs.ReadDir(root.FS(), ".")
			if err != nil {
				return err
			}
			for _, e := range entries {
				names[e.Name()] = true
			}
		}
	}
	for name := range names {
		info, err := src.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			err = dst.RemoveAll(name)
		} else if err == nil {
			err = copyEntry(src, dst, name, info)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func copyEntry(src, dst *os.Root, name string, info fs.FileInfo) error {
	there, err := dst.Lstat(name)
	if err == nil && there.Mode().Type() != info.Mode().Type() {
		if err := dst.RemoveAll(name); err != nil {
			return err
		}
	}
	switch info.Mode().Type() {
	case fs.ModeDir:
		if err := dst.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		from, err := src.OpenRoot(name)
		if err != nil {
			return err
		}
		defer from.Close()
		to, err := dst.OpenRoot(name)
		if err != nil {
			return err
		}
		defer to.Close()
		return errors.Join(mirrorRoot(from, to, nil), own(dst, name, info))
	case fs.ModeSymlink:
		target, err := src.Readlink(name)
		if err != nil {
			return err
		}
		return errors.Join(dst.RemoveAll(name), dst.Symlink(target, name))
	case 0:
		return copyFile(src, dst, name, info)
	}
	return nil // a socket or a pipe: the service that needs one makes it
}

// copyFile puts the file in its place in one step, so that a service never reads half of it.
func copyFile(src, dst *os.Root, name string, info fs.FileInfo) error {
	in, err := src.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	beside := "." + name + ".copy"
	if err := dst.RemoveAll(beside); err != nil {
		return err
	}
	out, err := dst.OpenFile(beside, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Sync(), out.Close()); err == nil {
		err = own(dst, beside, info)
	}
	if err == nil {
		err = dst.Rename(beside, name)
	}
	if err != nil {
		return errors.Join(err, dst.RemoveAll(beside))
	}
	return nil
}

func own(dst *os.Root, name string, info fs.FileInfo) error {
	was := info.Sys().(*syscall.Stat_t)
	// The owner first: a change of the owner takes the setgid bit away.
	return errors.Join(dst.Lchown(name, int(was.Uid), int(was.Gid)), dst.Chmod(name, info.Mode()))
}
