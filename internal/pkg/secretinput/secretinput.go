// Package secretinput reads a secret from a hidden terminal prompt or from
// stdin.
package secretinput

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// maxSecretBytes bounds how much of stdin is read for one secret.
const maxSecretBytes = 64 << 10

// Read returns one secret, or ctx.Err() if ctx is cancelled first. When in is
// a terminal it prompts on out with hidden input. Otherwise it reads one line
// from in, removes the line ending, and rejects empty or multi-line input. It
// never prompts after reading piped input.
func Read(ctx context.Context, in io.Reader, out io.Writer, label string) (string, error) {
	read := func() (string, error) { return readPiped(in, label) }
	onCancel := func() {}
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fd := int(f.Fd())
		state, err := term.GetState(fd)
		if err != nil {
			return "", fmt.Errorf("failed to read the %s: %w", strings.ToLower(label), err)
		}
		_, _ = fmt.Fprintf(out, "%s: ", label)
		read = func() (string, error) { return readHidden(fd, out, label) }
		onCancel = func() {
			_ = term.Restore(fd, state)
			_, _ = fmt.Fprintln(out)
		}
	}

	// Neither read can be interrupted, so on cancellation Read returns while the
	// read is still pending. The process exits soon after.
	type result struct {
		secret string
		err    error
	}
	done := make(chan result, 1)
	go func() {
		secret, err := read()
		done <- result{secret, err}
	}()
	select {
	case r := <-done:
		return r.secret, r.err
	case <-ctx.Done():
		onCancel()
		return "", ctx.Err()
	}
}

func readHidden(fd int, out io.Writer, label string) (string, error) {
	b, err := term.ReadPassword(fd)
	_, _ = fmt.Fprintln(out)
	if err != nil {
		return "", fmt.Errorf("failed to read the %s: %w", strings.ToLower(label), err)
	}
	secret := strings.TrimSpace(string(b))
	if secret == "" {
		return "", fmt.Errorf("no %s was entered", strings.ToLower(label))
	}
	return secret, nil
}

func readPiped(in io.Reader, label string) (string, error) {
	b, err := io.ReadAll(io.LimitReader(in, maxSecretBytes+1))
	if err != nil {
		return "", fmt.Errorf("failed to read the %s from stdin: %w", strings.ToLower(label), err)
	}
	if len(b) > maxSecretBytes {
		return "", fmt.Errorf("the %s on stdin is too long", strings.ToLower(label))
	}
	secret := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	if strings.ContainsAny(secret, "\r\n") {
		return "", fmt.Errorf("stdin must hold exactly one line with the %s", strings.ToLower(label))
	}
	if strings.TrimSpace(secret) == "" {
		return "", fmt.Errorf("no %s was found on stdin", strings.ToLower(label))
	}
	return secret, nil
}
