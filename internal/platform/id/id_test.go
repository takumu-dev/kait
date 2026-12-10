package id_test

import (
	"testing"

	"uuid"

	"github.com/takumu-dev/kait/internal/platform/id"
)

// sample is 0x01938f2e7a3b7c4d8e5f60718293a4b5; its expected text was computed
// with Python's integer arithmetic, 5 bits per character from the low end.
var sample = uuid.MustParse("01938f2e-7a3b-7c4d-8e5f-60718293a4b5")

func TestFormatWritesThePrefixAndLowercaseCrockfordBase32(t *testing.T) {
	if got, want := id.Format(id.Consumer, sample), "con_01je7jwyhvfh6rwqv0e619795n"; got != want {
		t.Fatalf("Format() = %q, want %q", got, want)
	}
}

func TestParseReadsTheUUIDBack(t *testing.T) {
	got, err := id.Parse(id.Consumer, "con_01je7jwyhvfh6rwqv0e619795n")
	if err != nil || got != sample {
		t.Fatalf("Parse() = %v, %v; want %v, nil", got, err, sample)
	}
}

func TestParseRefusesWhatIsNotAnIDOfTheKind(t *testing.T) {
	for _, s := range []string{
		"ep_01je7jwyhvfh6rwqv0e619795n",   // another kind
		"con_81je7jwyhvfh6rwqv0e619795n",  // more than 128 bits
		"con_01je7jwyhvfh6rwqv0e61979un",  // u is not in the alphabet
		"con_01JE7JWYHVFH6RWQV0E619795N",  // upper case
		"con_01je7jwyhvfh6rwqv0e619795nn", // too long
		"con_01je7jwyhvfh6rwqv0e619795",   // too short
	} {
		if _, err := id.Parse(id.Consumer, s); err == nil {
			t.Errorf("Parse(%q) error = nil, want an error", s)
		}
	}
}

func TestFormatSortsLikeTheUUID(t *testing.T) {
	next := uuid.MustParse("01938f2e-7a3b-7c4d-8e5f-60718293a4b6")
	a, b := id.Format(id.Message, sample), id.Format(id.Message, next)
	if a >= b || b != "msg_01je7jwyhvfh6rwqv0e619795p" {
		t.Fatalf("Format(sample) = %q, Format(sample+1) = %q; want them in order, the second msg_01je7jwyhvfh6rwqv0e619795p", a, b)
	}
}
