package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yesdevnull/tf-log-inspector/internal/model"
)

func eventCapture(t *testing.T, input string) *model.Log {
	t.Helper()
	path := filepath.Join(t.TempDir(), "events.log")
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	l, err := model.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestEventRecordsKeepExactAddressAndPhysicalOrder(t *testing.T) {
	l := eventCapture(t, "heading\naws_instance.a: Creating...\naws_instance.ab: Creating...\naws_instance.a: Still creating... [10s elapsed]\naws_instance.a: Creation complete after 12s\n")
	records := eventRecords(l, "aws_instance.a")
	if len(records) != 3 {
		t.Fatalf("records = %+v", records)
	}
	for i, line := range []uint64{2, 4, 5} {
		if records[i].sourceLine != line {
			t.Fatalf("record %d = %+v", i, records[i])
		}
	}
	for i, kind := range []string{"start", "progress", "complete"} {
		if !strings.Contains(records[i].text, kind) || !strings.Contains(records[i].text, "clock unavailable") {
			t.Fatalf("record %d = %+v", i, records[i])
		}
	}
	if len(eventRecords(l, "")) != 4 {
		t.Fatal("whole-capture history lost events")
	}
}

func TestEventRecordNamesDeposedObject(t *testing.T) {
	record := eventRecord(model.ResourceEvent{Kind: model.EventStart, Address: "aws_instance.a", DeposedKey: "old\x1b[2J"}, 0)
	if !strings.Contains(record.text, `deposed object: old\x1b[2J`) || strings.Contains(record.text, "\x1b") {
		t.Fatalf("deposed identity missing or unsafe: %s", record.text)
	}
}

func TestOutcomeRecordsSeparateEvidenceAndMissingSummaryFields(t *testing.T) {
	l := eventCapture(t, `{"@level":"info","type":"resource_drift","change":{"resource":{"addr":"aws_instance.a"},"action":"update"}}
{"@level":"info","type":"planned_change","change":{"resource":{"addr":"aws_instance.a"},"action":"delete"}}
{"@level":"info","type":"change_summary","changes":{"add":0,"operation":"plan"}}
{"@level":"warn","type":"diagnostic","diagnostic":{"summary":"unsafe\u001b[2J","detail":"detail","severity":"warning"}}
`)
	records := outcomeRecords(l)
	if records[0].text != "SUMMARIES" {
		t.Errorf("reported counts must lead outcome evidence, got %q", records[0].text)
	}
	var texts []string
	for _, r := range records {
		texts = append(texts, r.text)
	}
	text := strings.Join(texts, "\n")
	for _, want := range []string{"DRIFT", "PLANNED CHANGES", "SUMMARIES", "DIAGNOSTICS", "add: 0", "change: unavailable", "remove: unavailable", "import: unavailable", "action invocation: unavailable", `unsafe\x1b[2J`, "detail"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	if strings.Contains(text, "\x1b") {
		t.Fatal("unescaped log control")
	}
	empty := outcomeRecords(&model.Log{})
	if len(empty) == 0 || !strings.Contains(empty[1].text, "unavailable") {
		t.Fatalf("missing evidence: %+v", empty)
	}
}

func TestIncompleteRecordsExposeProgressAndAmbiguityWithoutDurationClaims(t *testing.T) {
	l := eventCapture(t, "aws_instance.a: Creating...\naws_instance.a: Still creating... [10s elapsed]\naws_instance.b: Creating...\naws_instance.b: Creating...\n")
	records := incompleteRecords(l)
	var texts []string
	var lines []uint64
	for _, r := range records {
		texts = append(texts, r.text)
		if r.sourceLine > 0 {
			lines = append(lines, r.sourceLine)
		}
	}
	text := strings.Join(texts, "\n")
	for _, want := range []string{"no unambiguous ending observed", "last progress", "ambiguous", "start"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	if len(lines) != 4 || lines[1] != 2 {
		t.Fatalf("source actions = %v", lines)
	}
	if strings.Contains(text, "hung") || strings.Contains(text, "duration:") {
		t.Fatalf("invented claim: %s", text)
	}
}

// eventPanel opens the named investigation panel over a real capture.
func eventPanel(t *testing.T, mode, input string) *Model {
	t.Helper()
	m := New(eventCapture(t, input), "events.log")
	m.openEventPanel(mode)
	return &m
}

// panelText joins the records the open event panel renders, one per line.
func panelText(m *Model) string {
	var texts []string
	for _, record := range m.eventPanelRecords() {
		texts = append(texts, record.text)
	}
	return strings.Join(texts, "\n")
}

func TestEventHistoryPanelKeepsExactAddressAndPhysicalOrder(t *testing.T) {
	l := eventCapture(t, "heading\naws_instance.a: Creating...\naws_instance.ab: Creating...\naws_instance.a: Still creating... [10s elapsed]\naws_instance.a: Creation complete after 12s\n")
	if records := searchableEventRecords(l.Events, model.EventFilter{}, nil); len(records) != 4 {
		t.Fatalf("whole-capture history lost events: %+v", records)
	}
	records := searchableEventRecords(l.Events, model.EventFilter{Address: "aws_instance.a"}, nil)
	if len(records) != 3 {
		t.Fatalf("records = %+v", records)
	}
	for i, line := range []uint64{2, 4, 5} {
		if records[i].sourceLine != line {
			t.Fatalf("record %d = %+v", i, records[i])
		}
	}
	for i, kind := range []string{"start", "progress", "complete"} {
		if !strings.HasPrefix(records[i].text, kind) {
			t.Fatalf("record %d = %+v", i, records[i])
		}
	}
	if !strings.Contains(records[0].text, "clock unavailable") {
		t.Fatalf("untimestamped start gained a clock: %+v", records[0])
	}
}

func TestOutcomePanelSeparatesEvidenceAndMissingSummaryFields(t *testing.T) {
	m := eventPanel(t, "p", `{"@level":"info","type":"resource_drift","change":{"resource":{"addr":"aws_instance.a"},"action":"update"}}
{"@level":"info","type":"planned_change","change":{"resource":{"addr":"aws_instance.a"},"action":"delete"}}
{"@level":"info","type":"change_summary","changes":{"add":0,"operation":"plan"}}
{"@level":"warn","type":"diagnostic","diagnostic":{"summary":"unsafe\u001b[2J","detail":"detail","severity":"warning"}}
`)
	text := panelText(m)
	summaries, drift := strings.Index(text, "SUMMARIES"), strings.Index(text, "DRIFT")
	if summaries < 0 || drift < summaries {
		t.Errorf("reported counts must lead outcome evidence: %s", text)
	}
	for _, want := range []string{"DRIFT", "PLANNED CHANGES", "SUMMARIES", "DIAGNOSTICS", "add: 0", "change: unavailable", "remove: unavailable", "import: unavailable", "action invocation: unavailable", `unsafe\x1b[2J`, "detail"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	if strings.Contains(text, "\x1b") {
		t.Fatal("unescaped log control")
	}
	if strings.Contains(text, "no evidence observed") {
		t.Fatalf("observed evidence reported as missing: %s", text)
	}
}

func TestOutcomePanelNamesEverySectionWithoutEvidenceUntilFiltered(t *testing.T) {
	m := eventPanel(t, "p", `{"@level":"info","type":"planned_change","change":{"resource":{"addr":"aws_instance.a"},"action":"delete"}}
`)
	text := panelText(m)
	for _, want := range []string{"SUMMARIES\nunavailable: no evidence observed\nDRIFT\nunavailable: no evidence observed\nPLANNED CHANGES\nplanned_change", "DIAGNOSTICS\nunavailable: no evidence observed"} {
		if !strings.Contains(text, want) {
			t.Errorf("unfiltered outcomes missing %q in %s", want, text)
		}
	}
	if strings.Contains(text, "No matching event evidence") {
		t.Errorf("unfiltered outcomes reported as a failed match: %s", text)
	}

	m.events.kind = model.EventPlannedChange
	text = panelText(m)
	if !strings.Contains(text, "PLANNED CHANGES") || strings.Contains(text, "DRIFT") || strings.Contains(text, "no evidence observed") {
		t.Errorf("kind filter kept sections it excludes: %s", text)
	}

	m.events.kind, m.events.query = "", "absent"
	text = panelText(m)
	if !strings.Contains(text, "No matching event evidence.") || strings.Contains(text, "SUMMARIES") || strings.Contains(text, "no evidence observed") {
		t.Errorf("query without matches: %s", text)
	}

	empty := New(&model.Log{}, "empty.log")
	empty.openEventPanel("p")
	if text := panelText(&empty); strings.Count(text, "unavailable: no evidence observed") != 4 {
		t.Errorf("capture without outcomes: %s", text)
	}
}

func TestIncompletePanelExposesProgressAndAmbiguityWithoutDurationClaims(t *testing.T) {
	m := eventPanel(t, "u", "aws_instance.a: Creating...\naws_instance.a: Still creating... [10s elapsed]\naws_instance.b: Creating...\naws_instance.b: Creating...\n")
	var lines []uint64
	for _, record := range m.eventPanelRecords() {
		if record.sourceLine > 0 {
			lines = append(lines, record.sourceLine)
		}
	}
	text := panelText(m)
	for _, want := range []string{"no unambiguous ending observed", "\nlast progress: progress · aws_instance.a", "ambiguous: repeated starts", "start · aws_instance.a"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	if strings.Count(text, "last progress: unavailable") != 2 {
		t.Errorf("ambiguous starts must each report unavailable progress: %s", text)
	}
	if len(lines) != 4 || lines[1] != 2 {
		t.Fatalf("source actions = %v", lines)
	}
	if strings.Contains(text, "hung") || strings.Contains(text, "duration:") {
		t.Fatalf("invented claim: %s", text)
	}
}

func TestIncompletePanelFilterShowsOnlyMatchingOperationEvidence(t *testing.T) {
	m := eventPanel(t, "u", "aws_instance.a: Creating...\naws_instance.a: Still creating... [10s elapsed]\naws_instance.b: Creating...\n")

	m.events.kind = model.EventStart
	text := panelText(m)
	if !strings.Contains(text, "start · aws_instance.a") || strings.Contains(text, "last progress: progress") {
		t.Errorf("start filter: %s", text)
	}
	if strings.Count(text, "last progress: unavailable") != 1 || !strings.Contains(text, "aws_instance.b: Creating...\nlast progress: unavailable") {
		t.Errorf("only the start without progress may report it unavailable: %s", text)
	}

	m.events.kind = model.EventProgress
	text = panelText(m)
	if !strings.Contains(text, "last progress: progress · aws_instance.a") || strings.Contains(text, "start ·") || strings.Contains(text, "last progress: unavailable") {
		t.Errorf("progress filter: %s", text)
	}

	m.events.kind, m.events.query = "", "absent"
	text = panelText(m)
	if !strings.Contains(text, "No matching event evidence.") || strings.Contains(text, "no unambiguous ending") || strings.Contains(text, "No incomplete operations observed") {
		t.Errorf("filter excluding every operation: %s", text)
	}
}

func TestIncompletePanelReportsCaptureWithoutIncompleteOperations(t *testing.T) {
	m := eventPanel(t, "u", "aws_instance.a: Creating...\naws_instance.a: Creation complete after 1s\n")
	want := "Starts with no unambiguous ending observed in this capture.\nNo incomplete operations observed; capture completeness is unknown."
	if text := panelText(m); !strings.Contains(text, want) || strings.Contains(text, "No matching event evidence") {
		t.Errorf("unfiltered: %s", text)
	}
	m.events.query = "absent"
	if text := panelText(m); !strings.Contains(text, want) || strings.Contains(text, "No matching event evidence") {
		t.Errorf("filtered: %s", text)
	}
}
