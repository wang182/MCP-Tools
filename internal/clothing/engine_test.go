package clothing

import (
	"strings"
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
	rejected31 := false
	for _, r := range rec.Rejected {
		if r.Size == "31" {
			rejected31 = true
		}
	}
	if !rejected31 {
		t.Fatalf("31 should be rejected for thigh ease, rejected=%v candidates=%v", rec.Rejected, rec.Candidates)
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

func TestProfileFromArgs(t *testing.T) {
	p, err := ProfileFromArgs(map[string]any{
		"gender": "male", "height_cm": 172.0, "weight_kg": 70.0, "thigh_cm": 60.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	p.Estimate()
	if p.Thigh != 60 || p.Estimated["thigh_cm"] {
		t.Fatalf("thigh should be measured: %+v", p)
	}
	if !p.Estimated["chest_cm"] || p.Chest <= 0 {
		t.Fatalf("omitted chest should be estimated: %+v", p)
	}
	if _, err := ProfileFromArgs(map[string]any{"height_cm": 172.0, "weight_kg": 70.0}); err == nil {
		t.Fatal("gender is required on every call")
	}
}

func TestWeightHintUnits(t *testing.T) {
	p := &BodyProfile{Gender: "male", Height: 172, Weight: 65, Chest: 96, Shoulder: 45}
	rows := []SizeRow{{Size: "L", Chest: 112, Shoulder: 46, Length: 72, WeightHint: "70kg"}}
	rec := RunEngine("tshirt", p, rows, "regular", "non-stretch")
	for _, w := range rec.Warnings {
		if strings.Contains(w, "建议体重") {
			t.Fatalf("70kg should not be treated as jin: %s", w)
		}
	}

	p.Weight = 80
	rows[0].WeightHint = "140斤"
	rec = RunEngine("tshirt", p, rows, "regular", "non-stretch")
	if !hasWarning(rec.Warnings, "建议体重") {
		t.Fatalf("140斤 should warn, warnings=%v", rec.Warnings)
	}
	if rec.NarrationHint == "" || !strings.Contains(rec.NarrationHint, "建议体重") || !strings.Contains(rec.NarrationHint, "权衡") {
		t.Fatalf("narration should keep both hints: %s", rec.NarrationHint)
	}
}

func TestHalfChestAndHengdang(t *testing.T) {
	flat, err := ParseSizeChart("尺码 | 胸宽 | 衣长\nM | 52 | 68\nL | 54 | 70")
	if err != nil {
		t.Fatal(err)
	}
	if flat.Rows[0].Chest != 104 || flat.Rows[1].Chest != 108 {
		t.Fatalf("胸宽 should be doubled: %+v", flat.Rows)
	}
	if !hasWarning(flat.Warnings, "半围") && !hasWarning(flat.Warnings, "×2") && !hasWarning(flat.Warnings, "x2") {
		t.Fatalf("expected half-chest warning: %v", flat.Warnings)
	}

	guess, err := ParseSizeChart("尺码 | 胸围 | 衣长\nM | 52 | 68\nL | 54 | 70")
	if err != nil {
		t.Fatal(err)
	}
	if guess.Rows[0].Chest != 104 {
		t.Fatalf("flat 胸围 column should be doubled, got %+v", guess.Rows[0])
	}

	full, err := ParseSizeChart("尺码 | 胸围 | 衣长\nM | 104 | 68\nL | 108 | 70")
	if err != nil {
		t.Fatal(err)
	}
	if full.Rows[0].Chest != 104 {
		t.Fatalf("full chest should stay: %+v", full.Rows[0])
	}

	crotch, err := ParseSizeChart("尺码 | 腰围 | 横裆\n30 | 80 | 32")
	if err != nil {
		t.Fatal(err)
	}
	if crotch.Rows[0].Thigh != 0 {
		t.Fatalf("横裆 must not fill thigh: %+v", crotch.Rows[0])
	}
	if !hasWarning(crotch.Warnings, "横裆") {
		t.Fatalf("expected 横裆 warning: %v", crotch.Warnings)
	}
}

func TestWaistToAnkleLegVsInseam(t *testing.T) {
	p := &BodyProfile{Gender: "male", Height: 172, Weight: 70, Waist: 82, Thigh: 58, LegLength: 105}
	rows := []SizeRow{{Size: "32", Waist: 86, Thigh: 64, Inseam: 78}}
	rec := RunEngine("pants", p, rows, "regular", "non-stretch")
	if !rec.Suitable {
		t.Fatalf("full-length inseam should fit a waist-to-ankle leg length, msg=%s rejected=%v", rec.Message, rec.Rejected)
	}
	for _, r := range rec.Rejected {
		for _, reason := range r.Reasons {
			if strings.Contains(reason, "内长") {
				t.Fatalf("inseam should not hard-fail: %s", reason)
			}
		}
	}
}

func TestLooseWaistPenalty(t *testing.T) {
	p := &BodyProfile{Gender: "male", Height: 172, Weight: 70, Waist: 82, Thigh: 58, Hip: 96}
	rows := []SizeRow{{Size: "33", Waist: 88, Thigh: 66, Hip: 100}}
	rec := RunEngine("pants", p, rows, "regular", "non-stretch")
	if rec.Pick == nil {
		t.Fatal(rec.Message)
	}
	pen := -1.0
	for _, c := range rec.Pick.Details {
		if c.Name == "waist" {
			pen = c.Penalty
		}
	}
	if pen < 1 {
		t.Fatalf("waist ease 6cm should penalize above ideal 4cm, penalty=%v details=%+v", pen, rec.Pick.Details)
	}
}

func TestBodyUsedIncludesLegLength(t *testing.T) {
	p := &BodyProfile{Gender: "male", Height: 172, Weight: 70, LegLength: 80}
	m := p.BodyUsed()
	if m["leg_length_cm"] != 80.0 {
		t.Fatalf("body_used leg_length=%v", m["leg_length_cm"])
	}
}

func TestNoComparableMeasurement(t *testing.T) {
	if chartComparable("tshirt", []SizeRow{{Size: "M", WeightHint: "70kg"}}) {
		t.Fatal("weight hint alone is not a garment measurement")
	}
	if !chartComparable("pants", []SizeRow{{Size: "32", Waist: 84}}) {
		t.Fatal("waist should count")
	}
	p := &BodyProfile{Gender: "male", Height: 172, Weight: 70, Chest: 96}
	rec := RunEngine("tshirt", p, []SizeRow{{Size: "M", Sleeve: 60, WeightHint: "70kg"}}, "regular", "non-stretch")
	if rec.Suitable || rec.Pick != nil {
		t.Fatalf("should not pick a size without comparable dimensions: %+v", rec)
	}
}

func TestTieKeepsChartOrder(t *testing.T) {
	p := &BodyProfile{Gender: "male", Height: 172, Weight: 70, Chest: 96, Shoulder: 45}
	rows := []SizeRow{
		{Size: "M", Chest: 110, Shoulder: 46, Length: 72},
		{Size: "L", Chest: 110, Shoulder: 46, Length: 72},
	}
	rec := RunEngine("tshirt", p, rows, "regular", "non-stretch")
	if rec.Pick == nil || rec.Pick.Size != "M" {
		t.Fatalf("equal penalty should keep chart order, pick=%v", rec.Pick)
	}
	if len(rec.Candidates) != 2 || rec.Candidates[1].Size != "L" {
		t.Fatalf("candidates=%v", rec.Candidates)
	}
}

func TestChartJSONStringNumbers(t *testing.T) {
	rows, err := parseChartJSON(`{"sizes":[{"size":"M","chest":"104","length":"68"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Chest != 104 || rows[0].Length != 68 || rows[0].Size != "M" {
		t.Fatalf("rows=%+v", rows)
	}
}

func hasWarning(warnings []string, sub string) bool {
	for _, w := range warnings {
		if strings.Contains(w, sub) {
			return true
		}
	}
	return false
}
