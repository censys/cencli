package secretinput

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadFromStdin(t *testing.T) {
	for name, tc := range map[string]struct {
		in      string
		want    string
		wantErr string
	}{
		"one line":                  {in: "tok\n", want: "tok"},
		"no line ending":            {in: "tok", want: "tok"},
		"windows line ending":       {in: "tok\r\n", want: "tok"},
		"inner spaces are kept":     {in: "a b\n", want: "a b"},
		"empty":                     {in: "", wantErr: "no token was found"},
		"only a line ending":        {in: "\n", wantErr: "no token was found"},
		"two lines":                 {in: "a\nb\n", wantErr: "exactly one line"},
		"a trailing blank line too": {in: "a\n\n", wantErr: "exactly one line"},
	} {
		t.Run(name, func(t *testing.T) {
			var prompt bytes.Buffer
			got, err := Read(strings.NewReader(tc.in), &prompt, "Token")
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			assert.Empty(t, prompt.String(), "piped input must not print a prompt")
		})
	}
}
