package workflow

import "testing"

func TestParseEvidence(t *testing.T) {
	md := "# Evidence: ESM-1\n\n## E1 · answered · Orders stuck in PENDING\nRun: ...\n\n" +
		"## E2 · open · Last 50 payment webhook errors\n```sql\nselect 1;\n```\n\n" +
		"## E3 - OPEN\nno title\n## Notes\n## E1 · dropped · superseded\n## E4 · DONE · logs\n"
	rs := ParseEvidence(md)
	if len(rs) != 4 {
		t.Fatalf("%+v", rs)
	}
	if rs[0].Status != EvidenceDropped || rs[1].Title != "Last 50 payment webhook errors" || rs[2].ID != "E3" || !rs[2].Open() || rs[3].Status != EvidenceAnswered {
		t.Errorf("%+v", rs)
	}
	if open := OpenEvidence(rs); len(open) != 2 || open[0].ID != "E2" {
		t.Errorf("open %+v", open)
	}
	if len(ParseEvidence("")) != 0 {
		t.Error("empty")
	}
}
