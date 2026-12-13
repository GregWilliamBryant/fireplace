package communication

import (
	"strings"
	"testing"
)

func TestProtocolCarriesOnlyTheActiveMode(t *testing.T) {
	heading := map[Mode]string{
		Interactive: "Communication Mode: Interactive",
		Reporting:   "Communication Mode: Reporting",
		Unattended:  "Communication Mode: Unattended",
	}
	for mode, own := range heading {
		prompt := Protocol(mode, false)
		if !strings.Contains(prompt, "# Communication Standards") || !strings.Contains(prompt, "Output Discipline") {
			t.Errorf("%s: common standards missing", mode)
		}
		for other, h := range heading {
			if has := strings.Contains(prompt, h); has != (other == mode) {
				t.Errorf("%s: contains %q = %v, want %v", mode, h, has, other == mode)
			}
		}
		if !strings.Contains(prompt, own) {
			t.Errorf("%s: own section missing", mode)
		}
	}
}

func TestUnattendedDefinesTheStatusLines(t *testing.T) {
	prompt := Protocol(Unattended, false)
	for _, want := range []string{"PASS | <outcome> | <verification>", "FAIL | <reason> | <required action>", "BLOCKED | <reason> | <required input>"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(Protocol(Interactive, false), "PASS |") {
		t.Error("interactive prompt should not carry status lines")
	}
}

func TestStructuredNoteOnlyWhenASchemaIsActive(t *testing.T) {
	if strings.Contains(Protocol(Unattended, false), "JSON schema") {
		t.Error("no schema, no structured note")
	}
	if !strings.Contains(Protocol(Unattended, true), "JSON schema") {
		t.Error("schema active, structured note expected")
	}
}

func TestParse(t *testing.T) {
	if m, err := Parse(" Unattended "); err != nil || m != Unattended {
		t.Fatalf("got %q, %v", m, err)
	}
	if _, err := Parse("chatty"); err == nil {
		t.Fatal("want error for unknown mode")
	}
}
