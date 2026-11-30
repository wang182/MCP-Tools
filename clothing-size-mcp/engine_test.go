package main

import (
	"testing"
)

func TestParseSizeChartPipe(t *testing.T) {
	raw := `尺码/码 | 胸围(cm) | 肩宽(cm) | 衣长(cm) | 袖长(cm)
M | 104 | 45 | 68 | 59
L | 108 | 46.5 | 70 | 60.5
XL | 112 | 48 | 72 | 62`
	p, err := ParseSizeChart(raw)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if len(p.Rows) != 3 {
		t.Fatalf("want 3 rows, got %d", len(p.Rows))
	}
	if p.Rows[0].Size != "M" || p.Rows[0].Chest != 104 || p.Rows[0].Shoulder != 45 || p.Rows[0].Length != 68 {
		t.Errorf("row0 mismatch: %+v", p.Rows[0])
	}
	if p.Rows[2].Size != "XL" || p.Rows[2].Chest != 112 {
		t.Errorf("row2 mismatch: %+v", p.Rows[2])
	}
}

func TestParseSizeChartMultiSpace(t *testing.T) {
	raw := "尺码  腰围  臀围  大腿围  直裆  裤长\n30    80    102   58     26    103\n32    84    106   60     26.5  104"
	p, err := ParseSizeChart(raw)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if len(p.Rows) != 2 {
		t.Fatalf("want 2 rows, got %d", len(p.Rows))
	}
	if p.Rows[0].Waist != 80 || p.Rows[0].Thigh != 58 || p.Rows[0].Rise != 26 {
		t.Errorf("row0 mismatch: %+v", p.Rows[0])
	}
}

func TestEngineHoodieLoose(t *testing.T) {
	p := &BodyProfile{Gender: "male", Height: 172, Weight: 70, Fit: "loose"}
	p.Estimate()
	rows := []SizeRow{
		{Size: "L", Chest: 106, Shoulder: 44, Length: 66},
		{Size: "XL", Chest: 112, Shoulder: 47, Length: 70},
		{Size: "XXL", Chest: 118, Shoulder: 50, Length: 74},
	}
	rec := RunEngine("hoodie", p, rows, "loose", "non-stretch")
	if !rec.Suitable {
		t.Fatalf("should be suitable, msg: %s", rec.Message)
	}
	if rec.Pick == nil {
		t.Fatal("pick is nil")
	}
	t.Logf("pick=%s verdict=%s reason=%s", rec.Pick.Size, rec.Pick.Verdict, rec.PickReason)
	for _, c := range rec.Candidates {
		t.Logf("cand %s penalty=%.1f note=%s issues=%v", c.Size, c.Penalty, c.LengthNote, c.Issues)
	}
}

func TestEnginePantsCrotchWarn(t *testing.T) {
	p := &BodyProfile{Gender: "male", Height: 172, Weight: 70, Thigh: 62, Waist: 82, Fit: "regular"}
	p.Estimate()
	rows := []SizeRow{
		{Size: "31", Waist: 83, Thigh: 60, Rise: 24, Length: 104},
		{Size: "32", Waist: 85, Thigh: 62, Rise: 26, Length: 105},
		{Size: "33", Waist: 88, Thigh: 65, Rise: 27, Length: 106},
	}
	rec := RunEngine("pants", p, rows, "regular", "non-stretch")
	if rec.Candidates[0].Size == "31" {
		t.Errorf("31 should be rejected for crotch/thigh, all candidates: %+v", rec.Candidates)
	}
	if len(rec.Rejected) == 0 {
		t.Log("no rejected (thigh 60 vs 62 ease=-2 should fail)")
	}
	for _, r := range rec.Rejected {
		t.Logf("rejected %s: %v", r.Size, r.Reasons)
	}
	if rec.Pick == nil {
		t.Fatalf("pick nil, msg=%s", rec.Message)
	}
	t.Logf("pick=%s reason=%s length_note=%s", rec.Pick.Size, rec.PickReason, rec.Pick.LengthNote)
}

func TestEngineNotSuitable(t *testing.T) {
	p := &BodyProfile{Gender: "male", Height: 185, Weight: 85, Fit: "regular"}
	p.Estimate()
	rows := []SizeRow{{Size: "M", Chest: 96, Length: 66}} // 对185的人来说太小
	rec := RunEngine("tshirt", p, rows, "regular", "non-stretch")
	if rec.Suitable {
		t.Errorf("should NOT be suitable: %+v", rec.Candidates)
	}
	if rec.Message == "" {
		t.Error("message should explain why")
	}
}

func TestEstimate(t *testing.T) {
	p := &BodyProfile{Gender: "male", Height: 172, Weight: 70}
	notes := p.Estimate()
	t.Logf("male 172/70: chest=%.1f waist=%.1f shoulder=%.1f hip=%.1f thigh=%.1f leg=%.1f",
		p.Chest, p.Waist, p.Shoulder, p.Hip, p.Thigh, p.LegLength)
	if len(notes) == 0 {
		t.Error("should have estimation notes")
	}
	pf := &BodyProfile{Gender: "female", Height: 160, Weight: 50}
	pf.Estimate()
	t.Logf("female 160/50: chest=%.1f waist=%.1f hip=%.1f", pf.Chest, pf.Waist, pf.Hip)
}
