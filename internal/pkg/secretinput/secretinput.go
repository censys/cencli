// Package secretinput reads a secret from a hidden terminal prompt or from
// stdin.
package secretinput

import (
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// maxSecretBytes bounds how much of stdin is read for one secret.
const maxSecretBytes = 64 << 10

// IsTerminal reports whether in is an interactive terminal.
func IsTerminal(in io.Reader) bool {
	f, ok := in.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// Read returns one secret. When in is a terminal it prompts on out with hidden
// input. Otherwise it reads one line from in, removes the line ending, and
// rejects empty or multi-line input. It never prompts after reading piped input.
func Read(in io.Reader, out io.Writer, label string) (string, error) {
	if IsTerminal(in) {
		_, _ = fmt.Fprintf(out, "%s: ", label)
		b, err := term.ReadPassword(int(in.(*os.File).Fd()))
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
