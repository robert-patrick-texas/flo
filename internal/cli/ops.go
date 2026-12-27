package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/setup"
)

// host is this server, for the commands that run it. They say what they do as they go.
func (a *App) host() *setup.Host {
	return setup.This(func(s string) { fmt.Fprintln(a.Err, "  "+s) })
}

// here refuses a command that would work on this server and not on the one of --server.
func (a *App) here(what string) error {
	if a.server != "" {
		return usage("%s works only on the server of flo itself: sign in there, and leave out --server and FLO_SERVER", what)
	}
	return nil
}

// root is here, for a command that needs root.
func (a *App) root(what string) error {
	if err := a.here(what); err != nil {
		return err
	}
	if err := setup.Root(); err != nil {
		return ExitError{ExitRefused, err}
	}
	return nil
}

// line reads what a person types, up to the end of the line. Nothing more is taken from the input. Ctrl-C ends it: the read
// itself does not notice that, so it stays behind.
func (a *App) line(ctx context.Context) (string, error) {
	type answer struct {
		text string
		err  error
	}
	typed := make(chan answer, 1)
	go func() {
		text, err := readLine(a.In)
		typed <- answer{text, err}
	}()
	select {
	case <-ctx.Done():
		return "", errors.New("stopped")
	case t := <-typed:
		return t.text, t.err
	}
}

func readLine(in io.Reader) (string, error) {
	var b strings.Builder
	one := make([]byte, 1)
	for b.Len() < 1024 {
		n, err := in.Read(one)
		if n == 1 && one[0] == '\n' {
			return strings.TrimSuffix(b.String(), "\r"), nil
		}
		b.Write(one[:n])
		if errors.Is(err, io.EOF) && b.Len() > 0 {
			return b.String(), nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", errors.New("the line is too long")
}

// confirm asks a question. No answer is no, and so is Ctrl-C.
func (a *App) confirm(ctx context.Context, question string) bool {
	fmt.Fprint(a.Err, question+" [y/N] ")
	answer, err := a.line(ctx)
	if err != nil {
		fmt.Fprintln(a.Err)
		return false
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

// newPassword asks at a terminal, which does not show it. From a pipe it takes one line.
func (a *App) newPassword(ctx context.Context, who string, least int) (string, error) {
	in, isFile := a.In.(*os.File)
	info, err := os.Stdin.Stat()
	if !isFile || err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return a.line(ctx)
	}
	hide := func(how string) error {
		c := exec.Command("stty", how)
		c.Stdin = in
		return c.Run()
	}
	if err := hide("-echo"); err != nil {
		return "", fmt.Errorf("the terminal would show the password: give it in a file with --password-file: %w", err)
	}
	defer func() { _ = hide("echo") }()
	return a.typedPassword(ctx, who, least)
}

// typedPassword asks until a password is strong enough and comes twice.
func (a *App) typedPassword(ctx context.Context, who string, least int) (string, error) {
	ask := func(question string) (string, error) {
		fmt.Fprint(a.Err, question)
		defer fmt.Fprintln(a.Err) // the terminal does not show the end of the line either
		return a.line(ctx)
	}
	for {
		first, err := ask(fmt.Sprintf("Password for %s, %d characters or more: ", who, least))
		if err != nil {
			return "", err
		}
		if err := auth.NewPassword(first, who, least); err != nil {
			fmt.Fprintf(a.Err, "%v\n", err)
			continue
		}
		again, err := ask("The same again: ")
		if err != nil || first == again {
			return first, err
		}
		fmt.Fprintln(a.Err, "The two passwords differ.")
	}
}

// passwordFrom reads the first line of a file.
func passwordFrom(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, 4096)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
