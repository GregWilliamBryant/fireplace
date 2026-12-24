package loop

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func sample() Report {
	return Report{
		SchemaVersion: SchemaVersion, Outcome: NeedsDirection, Task: "T2",
		Markers: []Marker{{Task: "T1", Marker: "[X]"}, {Task: "T2", Marker: "[ ]"}},
		Summary: "did a thing", Reason: "which database?",
		Verdict: VerdictSplit, Title: "Queue", Missing: "tests",
		Parts: []Part{{Title: "One", Through: "abc"}, {Title: "Two", Through: "def"}},
	}
}

func TestSchemaAndSampleReportAgree(t *testing.T) {
	raw, err := json.Marshal(sample())
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(raw)
	if err != nil || !reflect.DeepEqual(got, sample()) {
		t.Fatalf("decoded %+v, %v", got, err)
	}
	var schema struct {
		Properties map[string]struct {
			Enum []any `json:"enum"`
		} `json:"properties"`
		Required             []string `json:"required"`
		AdditionalProperties *bool    `json:"additionalProperties"`
	}
	if err := json.Unmarshal(Schema(), &schema); err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != len(schema.Properties) {
		t.Errorf("the sample sets %d fields, the schema has %d", len(fields), len(schema.Properties))
	}
	for name := range fields {
		if _, ok := schema.Properties[name]; !ok {
			t.Errorf("schema lacks %s", name)
		}
	}
	if want := []string{"schema_version", "outcome", "markers", "summary"}; !slices.Equal(schema.Required, want) {
		t.Errorf("required %v, want %v", schema.Required, want)
	}
	if schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		t.Error("unknown fields must be rejected")
	}
	// The tags are text, so check they still match the constants.
	if got := schema.Properties["schema_version"].Enum; !slices.Equal(got, []any{float64(SchemaVersion)}) {
		t.Errorf("schema_version enum %v", got)
	}
	want := []any{string(Progress), string(Complete), string(NeedsDirection)}
	if got := schema.Properties["outcome"].Enum; !slices.Equal(got, want) {
		t.Errorf("outcome enum %v", got)
	}
}

func TestDecodeRejectsWhatDoesNotValidate(t *testing.T) {
	const good = `{"schema_version":1,"outcome":"progress","markers":[],"summary":"ok"}`
	if _, err := Decode(json.RawMessage(good)); err != nil {
		t.Fatal(err)
	}
	tests := map[string]string{
		``:     "no structured output",
		`null`: "no structured output",
		`{`:    "not JSON",
		`[]`:   "report must be of type object",
		`{"outcome":"progress","markers":[],"summary":"ok"}`:                                                        "report.schema_version is missing",
		`{"schema_version":1,"markers":[],"summary":"ok"}`:                                                          "report.outcome is missing",
		`{"schema_version":1,"outcome":"unknown","markers":[],"summary":"ok"}`:                                      "report.outcome is unknown",
		`{"schema_version":1,"outcome":"progress","markers":null,"summary":"ok"}`:                                   "report.markers must be",
		`{"schema_version":1,"outcome":"progress","markers":[{"task":"T1","marker":"done"}],"summary":"ok"}`:        "report.markers[0].marker",
		`{"schema_version":1,"outcome":"progress","markers":[{"task":"T1"}],"summary":"ok"}`:                        "report.markers[0].marker is missing",
		`{"schema_version":1,"outcome":"progress","markers":[],"summary":7}`:                                        "report.summary must be",
		`{"schema_version":1,"outcome":"progress","markers":[],"summary":" "}`:                                      "summary is empty",
		`{"schema_version":1,"outcome":"progress","markers":[],"summary":"a\nb"}`:                                   "more than one line",
		`{"schema_version":1,"outcome":"needs-direction","markers":[],"summary":"ok"}`:                              "report.reason is required",
		`{"schema_version":1,"outcome":"progress","markers":[],"summary":"ok","extra":1}`:                           "report.extra is not a field",
		`{"schema_version":1.5,"outcome":"progress","markers":[],"summary":"ok"}`:                                   "schema version 1.5",
		`{"schema_version":"1","outcome":"progress","markers":[],"summary":"ok"}`:                                   "report.schema_version must be",
		`{"schema_version":2,"outcome":"something new","markers":[],"summary":"ok","field":"from a later version"}`: "schema version 2; this fp supports version 1",
	}
	for raw, want := range tests {
		if _, err := Decode(json.RawMessage(raw)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", raw, err, want)
		}
	}
	var version VersionError
	if _, err := Decode(json.RawMessage(`{"schema_version":2}`)); !errors.As(err, &version) {
		t.Errorf("not a version error: %v", err)
	}
}

func TestDecodeChecksTheReviewVerdict(t *testing.T) {
	const head = `{"schema_version":1,"outcome":"progress","markers":[],"summary":"ok",`
	for body, want := range map[string]string{
		`"verdict":"ok","title":"T"}`: "",
		`"verdict":"ok"}`:             "report.title is required with the verdict ok",
		`"verdict":"split","parts":[{"title":"a","through":"x"}]}`:                            "at least two units",
		`"verdict":"split","parts":[{"title":"a","through":"x"},{"title":"","through":"y"}]}`: "report.parts[1] needs a title and a commit",
		`"verdict":"maybe"}`:                        "must be one of",
		`"verdict":"incomplete","missing":"tests"}`: "",
	} {
		_, err := Decode(json.RawMessage(head + body))
		switch {
		case want == "" && err != nil:
			t.Errorf("%s: %v", body, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%s: error %v, want %q", body, err, want)
		}
	}
}
