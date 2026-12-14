// Package favicon computes the favicon hashes indexed by the Censys Platform
// and builds CenQL queries that match hosts and web properties serving a favicon.
package favicon

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"math/bits"
)

// Hashes holds every favicon hash the Censys Platform indexes for exact matching
// under the http.favicons fields of host services and web properties.
type Hashes struct {
	// MD5 is the lowercase hex MD5 digest of the raw favicon bytes (hash_md5).
	MD5 string `json:"md5"`
	// SHA256 is the lowercase hex SHA-256 digest of the raw favicon bytes (hash_sha256).
	SHA256 string `json:"sha256"`
	// Shodan is the Shodan-compatible MurmurHash3 of the favicon (hash_shodan).
	Shodan int32 `json:"shodan"`
}

// Compute returns all supported hashes for the raw favicon bytes.
func Compute(data []byte) Hashes {
	md5Sum := md5.Sum(data)
	shaSum := sha256.Sum256(data)
	return Hashes{
		MD5:    hex.EncodeToString(md5Sum[:]),
		SHA256: hex.EncodeToString(shaSum[:]),
		Shodan: ShodanHash(data),
	}
}

// ShodanHash returns the Shodan-style favicon hash: the signed 32-bit
// MurmurHash3 (x86_32, seed 0) of the MIME-style base64 encoding of data.
// This matches Python's mmh3.hash(codecs.encode(data, "base64")).
func ShodanHash(data []byte) int32 {
	return int32(murmur3Sum32(ShodanBase64(data), 0))
}

// shodanLineLength is the line length used by Python's base64.encodebytes.
const shodanLineLength = 76

// ShodanBase64 encodes data the way Python's base64.encodebytes does: standard
// base64 with a newline after every 76 output characters, and a trailing
// newline after the final (possibly shorter) line. Empty input yields empty output.
func ShodanBase64(data []byte) []byte {
	if len(data) == 0 {
		return []byte{}
	}
	enc := base64.StdEncoding.EncodeToString(data)
	out := make([]byte, 0, len(enc)+len(enc)/shodanLineLength+1)
	for len(enc) > shodanLineLength {
		out = append(out, enc[:shodanLineLength]...)
		out = append(out, '\n')
		enc = enc[shodanLineLength:]
	}
	out = append(out, enc...)
	return append(out, '\n')
}

// murmur3Sum32 implements MurmurHash3 x86_32.
func murmur3Sum32(data []byte, seed uint32) uint32 {
	const (
		c1 uint32 = 0xcc9e2d51
		c2 uint32 = 0x1b873593
	)
	h := seed
	nblocks := len(data) / 4
	for i := 0; i < nblocks; i++ {
		k := binary.LittleEndian.Uint32(data[i*4:])
		k *= c1
		k = bits.RotateLeft32(k, 15)
		k *= c2
		h ^= k
		h = bits.RotateLeft32(h, 13)
		h = h*5 + 0xe6546b64
	}

	tail := data[nblocks*4:]
	var k uint32
	switch len(tail) {
	case 3:
		k ^= uint32(tail[2]) << 16
		fallthrough
	case 2:
		k ^= uint32(tail[1]) << 8
		fallthrough
	case 1:
		k ^= uint32(tail[0])
		k *= c1
		k = bits.RotateLeft32(k, 15)
		k *= c2
		h ^= k
	}

	h ^= uint32(len(data))
	h ^= h >> 16
	h *= 0x85ebca6b
	h ^= h >> 13
	h *= 0xc2b2ae35
	h ^= h >> 16
	return h
}
