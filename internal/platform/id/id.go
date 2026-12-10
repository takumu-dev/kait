// Package id makes and reads the prefixed IDs that the API shows, such as
// con_01je7jwyhvfh6rwqv0e619795n. The database stores the UUID inside.
package id

import (
	"errors"
	"strings"
	"uuid"
)

// Kind is the type of thing an ID names. Its value is the ID's prefix.
type Kind string

// The kinds of ID.
const (
	Tenant   Kind = "ten"
	APIKey   Kind = "key"
	Consumer Kind = "con"
	Endpoint Kind = "ep"
	Message  Kind = "msg"
	Delivery Kind = "dlv"
	Attempt  Kind = "att"
)

// ErrNotID is the error for a string that is not an ID of the expected kind.
var ErrNotID = errors.New("not an ID of this kind")

// alphabet is Crockford's base32 in lower case: no i, l, o or u.
const alphabet = "0123456789abcdefghjkmnpqrstvwxyz"

// textLen is the number of base32 characters for 128 bits.
const textLen = 26

// Format returns the ID of kind k for u. The text after the prefix sorts in the
// same order as the UUID's bytes, so UUIDv7 IDs sort by creation time.
func Format(k Kind, u uuid.UUID) string {
	var text [textLen]byte
	// Read the 128 bits 5 at a time from the low end.
	hi, lo := be64(u[:8]), be64(u[8:])
	for i := textLen - 1; i >= 0; i-- {
		text[i] = alphabet[lo&31]
		lo = lo>>5 | hi<<59
		hi >>= 5
	}
	return string(k) + "_" + string(text[:])
}

// Parse returns the UUID inside s, which must be an ID of kind k.
func Parse(k Kind, s string) (uuid.UUID, error) {
	text, ok := strings.CutPrefix(s, string(k)+"_")
	// 26 characters hold 130 bits, so the first one may only carry 3.
	if !ok || len(text) != textLen || text[0] > '7' {
		return uuid.Nil(), ErrNotID
	}
	var hi, lo uint64
	for i := range textLen {
		d := strings.IndexByte(alphabet, text[i])
		if d < 0 {
			return uuid.Nil(), ErrNotID
		}
		v := uint64(d)
		hi = hi<<5 | lo>>59
		lo = lo<<5 | v
	}
	var u uuid.UUID
	putBE64(u[:8], hi)
	putBE64(u[8:], lo)
	return u, nil
}

func putBE64(b []byte, v uint64) {
	for i := 7; i >= 0; i-- {
		b[i] = byte(v)
		v >>= 8
	}
}

func be64(b []byte) uint64 {
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v
}
