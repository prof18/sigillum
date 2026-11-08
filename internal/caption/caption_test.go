package caption

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFull(t *testing.T) {
	got := Format(Input{
		Summary: "Settings screen: new theme picker", Project: "myapp", Branch: "main",
		SHA: "abc1234def5678", Dirty: true, BuiltAt: "2026-10-26T10:14:00Z",
		Agent: "claude", SessionID: "0123456789abcdef", ProofID: "20261026T101500Z-a1b2c3",
	})
	want := "Settings screen: new theme picker\n" +
		"myapp · main · abc1234+dirty\n" +
		"built 2026-10-26T10:14:00Z · claude 01234567\n" +
		"sigillum 20261026T101500Z-a1b2c3"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestDefaults(t *testing.T) {
	got := Format(Input{Summary: "s", Project: "p", Branch: "b", SHA: "abc1234", ProofID: "id"})
	want := "s\np · b · abc1234\nbuilt unknown · manual\nsigillum id"
	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestLongMetadataStillFits(t *testing.T) {
	long := strings.Repeat("b", 2000)
	got := Format(Input{Summary: "s", Project: "p", Branch: long, SHA: "abc1234", BuiltAt: long, Agent: long, ProofID: "id"})
	if n := utf8.RuneCountInString(got); n > MaxLen {
		t.Fatalf("length = %d", n)
	}
	if !strings.HasSuffix(got, "sigillum id") {
		t.Fatal("proof id line lost")
	}
}

func TestTruncatesSummary(t *testing.T) {
	got := Format(Input{Summary: strings.Repeat("é", 2000), Project: "p", Branch: "b", SHA: "abc1234", ProofID: "id"})
	if n := utf8.RuneCountInString(got); n > MaxLen {
		t.Fatalf("length = %d", n)
	}
	first := strings.SplitN(got, "\n", 2)[0]
	if !strings.HasSuffix(first, "…") {
		t.Fatalf("summary line does not end with …: %q", first[len(first)-10:])
	}
}

func TestPlatforms(t *testing.T) {
	got := Format(Input{Summary: "s", Project: "p", Branch: "b", SHA: "abc1234", Agent: "claude", ProofID: "id",
		Platforms: []string{"android", "ios"}})
	want := "s\np · b · abc1234\nbuilt unknown · claude · android, ios\nsigillum id"
	if got != want {
		t.Fatalf("got %q", got)
	}
}
