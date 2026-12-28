package service

import (
	"net/url"
	"testing"
)

func TestChangeCursorRoundTrip(t *testing.T) {
	parse := func(cursor string) (ChangeCursor, bool) {
		got, prob := ParseChangeCursor(url.Values{"cursor": {cursor}})
		return got, prob != nil
	}

	want := ChangeCursor{Txid: 7340021, Seq: 918}
	got, bad := parse(*want.Encode())
	if bad || got != want {
		t.Fatalf("round trip = %+v (bad %v), want %+v", got, bad, want)
	}
	for _, cursor := range []string{"cur_", "918", "cur_" + "OTE4", "cur_LTEuMg"} {
		if _, bad := parse(cursor); !bad {
			t.Errorf("cursor %q parsed as %+v, want INVALID_CURSOR", cursor, got)
		}
	}
}
