package favicon

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Reference values below were produced with Python's mmh3 package using the
// method Shodan documents for favicon hashes:
//
//	mmh3.hash(codecs.encode(data, "base64"))

func TestMurmur3Sum32_ReferenceVectors(t *testing.T) {
	// Standard MurmurHash3 x86_32 vectors (seed 0), as signed ints from mmh3.hash.
	cases := []struct {
		in   string
		want int32
	}{
		{"", 0},
		{"hello", 613153351},
		{"The quick brown fox jumps over the lazy dog", 776992547},
		{strings.Repeat("a", 57), -81630219},
		{strings.Repeat("a", 114), 911397418},
	}
	for _, tc := range cases {
		got := int32(murmur3Sum32([]byte(tc.in), 0))
		assert.Equal(t, tc.want, got, "input len %d", len(tc.in))
	}
}

func TestShodanBase64_MatchesPythonEncodebytes(t *testing.T) {
	t.Run("empty input has no trailing newline", func(t *testing.T) {
		assert.Empty(t, ShodanBase64(nil))
	})
	t.Run("short input gets a trailing newline", func(t *testing.T) {
		assert.Equal(t, "aGVsbG8=\n", string(ShodanBase64([]byte("hello"))))
	})
	t.Run("exactly one full line gets exactly one newline", func(t *testing.T) {
		// 57 bytes -> 76 base64 characters.
		out := ShodanBase64(bytes.Repeat([]byte("a"), 57))
		require.Len(t, out, 77)
		assert.Equal(t, byte('\n'), out[76])
		assert.Equal(t, 1, bytes.Count(out, []byte("\n")))
	})
	t.Run("wraps every 76 characters with a partial final line", func(t *testing.T) {
		data := make([]byte, 60)
		for i := range data {
			data[i] = byte(i)
		}
		want := "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8gISIjJCUmJygpKissLS4vMDEyMzQ1Njc4\nOTo7\n"
		assert.Equal(t, want, string(ShodanBase64(data)))
	})
}

func TestShodanHash_ReferenceVectors(t *testing.T) {
	seq := func(n, repeat int) []byte {
		out := make([]byte, 0, n*repeat)
		for r := 0; r < repeat; r++ {
			for i := 0; i < n; i++ {
				out = append(out, byte(i))
			}
		}
		return out
	}
	cases := []struct {
		name string
		data []byte
		want int32
	}{
		{"empty", nil, 0},
		{"hello", []byte("hello"), 1155597304},
		{"fox", []byte("The quick brown fox jumps over the lazy dog"), -1050144635},
		{"57 bytes, one full line", bytes.Repeat([]byte("a"), 57), 1654473660},
		{"114 bytes, two full lines", bytes.Repeat([]byte("a"), 114), -638630928},
		{"256 binary bytes", seq(256, 1), -757223386},
		{"600 binary bytes", seq(200, 3), 2127158172},
		{"png-like header", append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("x"), 100)...), -929259705},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, ShodanHash(tc.data))
		})
	}
}

// The Spring Boot default favicon (from the spring-boot 1.5.22.RELEASE jar on
// Maven Central) is the well-known Shodan query http.favicon.hash:116323821.
func TestCompute_KnownShodanFavicon(t *testing.T) {
	data, err := os.ReadFile("testdata/spring-boot.ico")
	require.NoError(t, err)

	got := Compute(data)
	assert.Equal(t, Hashes{
		MD5:    "0488faca4c19046b94d07c3ee83cf9d6",
		SHA256: "a3fe67e3549fdbc5819762b43c7efd93b1caea734f87a33c909a4e4b2ba4e32b",
		Shodan: 116323821,
	}, got)
}

func TestBuildQuery(t *testing.T) {
	h := Hashes{MD5: "abc", SHA256: "def", Shodan: -42}
	assert.Equal(t,
		`host.services.endpoints.http.favicons.hash_sha256 = "def" or web.endpoints.http.favicons.hash_sha256 = "def"`,
		BuildQuery(h, HashSHA256))
	assert.Equal(t,
		`host.services.endpoints.http.favicons.hash_md5 = "abc" or web.endpoints.http.favicons.hash_md5 = "abc"`,
		BuildQuery(h, HashMD5))
	assert.Equal(t,
		`host.services.endpoints.http.favicons.hash_shodan = -42 or web.endpoints.http.favicons.hash_shodan = -42`,
		BuildQuery(h, HashShodan))
}

func TestParseHashType(t *testing.T) {
	for _, in := range []string{"sha256", "SHA256", " md5 ", "shodan"} {
		_, err := ParseHashType(in)
		assert.NoError(t, err, in)
	}
	_, err := ParseHashType("phash")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "sha256, md5, shodan")
}
