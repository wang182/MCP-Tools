package clothing

import (
	"fmt"
	"sort"
	"strings"
)

// ================= 放量匹配引擎 =================
//
// 核心思想：尺码表给的是成衣尺寸，合身 = 成衣尺寸 - 身体尺寸 = 放量(margin/ease)，
// 每个维度对照品类经验区间打分。区间是冷启动经验表，可随用户反馈迭代。

type interval struct{ lo, hi float64 }

type check struct {
	Name     string  `json:"name"`
	Label    string  `json:"label"`
	Ease     float64 `json:"ease"` // 成衣-身体 差值
	Ideal    interval
	Accept   interval
	Penalty  float64 `json:"penalty"`
	HardFail bool    `json:"hard_fail,omitempty"`
	Reason   string  `json:"reason,omitempty"`
	Note     string  `json:"note,omitempty"`
}

type Candidate struct {
	Size       string   `json:"size"`
	Verdict    string   `json:"verdict"`
	Penalty    float64  `json:"penalty"`
	Details    []check  `json:"details"`
	LengthNote string   `json:"length_note,omitempty"`
	Issues     []string `json:"issues,omitempty"`
	Positives  []string `json:"positives,omitempty"`
}

type Rejected struct {
	Size    string   `json:"size"`
	Reasons []string `json:"reasons"`
}

type Recommendation struct {
	Suitable      bool           `json:"suitable"`
	Category      string         `json:"category"`
	Gender        string         `json:"gender"`
	Fit           string         `json:"fit_preference"`
	Fabric        string         `json:"fabric"`
	BodyUsed      map[string]any `json:"body_used"`
	Pick          *Candidate     `json:"pick,omitempty"`
	PickReason    string         `json:"pick_reason,omitempty"`
	Candidates    []Candidate    `json:"candidates"`
	Rejected      []Rejected     `json:"rejected,omitempty"`
	Message       string         `json:"message,omitempty"`
	Warnings      []string       `json:"warnings,omitempty"`
	Completeness  map[string]any `json:"completeness,omitempty"`
	NarrationHint string         `json:"narration_hint"`
}

// ---------- 经验区间表（冷启动，后续可随反馈迭代） ----------

// 胸围放量区间: male 基准, [ideal, accept]
var chestTable = map[string]map[string][2][2]float64{
	"tshirt": {
		"slim":    {{8, 12}, {5, 16}},
		"regular": {{12, 18}, {8, 24}},
		"loose":   {{18, 26}, {12, 32}},
	},
	"shirt": {
		"slim":    {{6, 10}, {4, 14}},
		"regular": {{10, 15}, {6, 18}},
		"loose":   {{15, 22}, {10, 28}},
	},
	"hoodie": {
		"slim":    {{14, 20}, {10, 24}},
		"regular": {{18, 26}, {12, 32}},
		"loose":   {{26, 34}, {18, 40}},
	},
	"sweater": {
		"slim":    {{12, 18}, {8, 22}},
		"regular": {{16, 24}, {10, 30}},
		"loose":   {{24, 32}, {16, 38}},
	},
	"jacket": {
		"slim":    {{12, 18}, {8, 22}},
		"regular": {{18, 26}, {12, 32}},
		"loose":   {{26, 36}, {18, 44}},
	},
	"coat": {
		"slim":    {{18, 26}, {14, 30}},
		"regular": {{22, 32}, {16, 38}},
		"loose":   {{30, 42}, {22, 50}},
	},
}

var topLengthRatio = map[string]float64{
	"tshirt": 0.42, "shirt": 0.43, "hoodie": 0.42,
	"sweater": 0.44, "jacket": 0.46, "coat": 0.58,
}

// 女装放量整体收窄（贴身线条）
func chestRange(cat, gender, fit string) (ideal, accept interval) {
	t := chestTable[cat][fit]
	ideal = interval{t[0][0], t[0][1]}
	accept = interval{t[1][0], t[1][1]}
	if gender == "female" {
		ideal = interval{maxF(ideal.lo-4, 2), ideal.hi - 4}
		accept = interval{maxF(accept.lo-4, 1), accept.hi - 2}
	}
	return
}

// ---------- 引擎入口 ----------

func RunEngine(category string, p *BodyProfile, rows []SizeRow, fit, fabric string) *Recommendation {
	notes := p.Estimate()
	rec := &Recommendation{
		Suitable:     false,
		Category:     category,
		Gender:       p.Gender,
		Fit:          fit,
		Fabric:       fabric,
		BodyUsed:     p.BodyUsed(),
		Completeness: p.Completeness(),
		Candidates:   []Candidate{},
		Warnings:     notes,
	}
	isTop := category != "pants" && category != "shorts"
	stretch := fabric == "stretch"

	if !chartComparable(category, rows) {
		rec.Message = "尺码表缺少成衣尺寸（上衣需要胸围、肩宽或衣长；裤装需要腰围、臀围、大腿围、直裆、内长或裤长）。只有建议身高体重的表无法做放量匹配，请向商家确认成衣尺寸。"
		rec.NarrationHint = "不要推荐码数。向用户说明这张表没有成衣尺寸，需要商家补充后再算。"
		return rec
	}

	// 商家建议体重：认「斤 / kg」；没写单位时，≥100 才按斤（常见 120 斤），不再把 60 以上一律除以 2。
	maxHintKg := 0.0
	guessedJin := false
	for _, row := range rows {
		kg, guessed := weightHintToKg(row.WeightHint)
		if kg > maxHintKg {
			maxHintKg = kg
			guessedJin = guessed
		}
	}
	weightNarration := ""
	if maxHintKg > 0 && p.Weight > maxHintKg {
		over := (p.Weight/maxHintKg - 1) * 100
		msg := fmt.Sprintf(
			"商家建议体重上限 %.0fkg，你 %.0fkg 超出 %.0f%%——该版型按标准体重设计，对你偏小，选码需放大或考虑放弃",
			maxHintKg, p.Weight, over)
		if guessedJin {
			msg += "（原表没写单位，数值≥100 已按斤换算）"
		}
		rec.Warnings = append(rec.Warnings, msg)
		weightNarration = "重点向用户强调商家建议体重交叉验证的结果：这是版型偏小的独立证据，与放量计算互相印证。"
	}

	for _, row := range rows {
		var checks []check
		var lengthNote string
		if isTop {
			checks, lengthNote = topChecks(category, p, row, fit)
		} else {
			checks, lengthNote = bottomChecks(category, p, row, fit, stretch)
		}

		total := 0.0
		failed := false
		var issues, positives []string
		for _, c := range checks {
			if c.HardFail {
				failed = true
				issues = append(issues, c.Reason)
				continue
			}
			total += c.Penalty
			if c.Reason != "" {
				issues = append(issues, c.Reason)
			}
			if c.Note != "" {
				positives = append(positives, c.Note)
			}
		}

		if failed {
			rec.Rejected = append(rec.Rejected, Rejected{Size: row.Size, Reasons: issues})
			continue
		}

		verdict := verdictFor(checks, fit)
		cand := Candidate{
			Size:       row.Size,
			Verdict:    verdict,
			Penalty:    total,
			Details:    checks,
			LengthNote: lengthNote,
			Issues:     issues,
			Positives:  positives,
		}
		rec.Candidates = append(rec.Candidates, cand)
	}

	sort.SliceStable(rec.Candidates, func(i, j int) bool { return rec.Candidates[i].Penalty < rec.Candidates[j].Penalty })
	sort.Slice(rec.Rejected, func(i, j int) bool { return rec.Rejected[i].Size < rec.Rejected[j].Size })

	if len(rec.Candidates) == 0 {
		rec.Message = "所有码都不适合你的身材，原因见 rejected。建议换版型（oversize/加长款）或换品牌。"
		rec.NarrationHint = joinNarration(weightNarration, "明确告诉用户这件不适合，并复述具体原因（含数字），不要硬推。")
		return rec
	}

	rec.Suitable = true
	best := rec.Candidates[0]
	rec.Pick = &best
	rec.PickReason = pickReason(best, fit)
	rec.NarrationHint = joinNarration(weightNarration, "向用户解释权衡：主推码 + 备选码的宽松度差异、长度落点、以及被否掉码数的硬伤原因。所有数字来自 details，不要编造。")
	return rec
}

func joinNarration(weight, base string) string {
	if weight == "" {
		return base
	}
	return weight + base
}

// weightHintToKg 把尺码表里的建议体重换成 kg。第二个返回值表示没写单位、按数值猜成了斤。
func weightHintToKg(hint string) (float64, bool) {
	v := parseNumber(hint)
	if v <= 0 {
		return 0, false
	}
	if strings.Contains(hint, "斤") {
		return v / 2, false
	}
	low := strings.ToLower(hint)
	if strings.Contains(low, "kg") || strings.Contains(hint, "公斤") || strings.Contains(hint, "千克") {
		return v, false
	}
	if v >= 100 {
		return v / 2, true
	}
	return v, false
}

// chartComparable 是否有能拿来做放量计算的成衣尺寸。袖长、建议身高体重不算。
func chartComparable(category string, rows []SizeRow) bool {
	top := category != "pants" && category != "shorts"
	for _, r := range rows {
		if top {
			if r.Chest > 0 || r.Shoulder > 0 || r.Length > 0 {
				return true
			}
			continue
		}
		if r.Waist > 0 || r.Hip > 0 || r.Thigh > 0 || r.Rise > 0 || r.Inseam > 0 || r.Length > 0 {
			return true
		}
	}
	return false
}

func pickReason(c Candidate, fit string) string {
	fitName := map[string]string{"slim": "修身", "regular": "标准", "loose": "宽松"}[fit]
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s 是你%s偏好下综合最优的码", c.Size, fitName)
	if len(c.Positives) > 0 {
		sb.WriteString("：" + strings.Join(c.Positives, "；"))
	}
	if len(c.Issues) > 0 {
		sb.WriteString("。小瑕疵：" + strings.Join(c.Issues, "；"))
	}
	return sb.String()
}

func verdictFor(checks []check, fit string) string {
	fitName := map[string]string{"slim": "修身", "regular": "标准", "loose": "宽松"}[fit]
	for _, c := range checks {
		if c.Name != "chest" && c.Name != "waist" {
			continue
		}
		switch {
		case c.Ease >= c.Ideal.lo && c.Ease <= c.Ideal.hi:
			return "符合" + fitName + "诉求"
		case c.Ease > c.Ideal.hi+3:
			return "偏宽松"
		case c.Ease < c.Ideal.lo-2:
			return "偏修身"
		}
	}
	return "接近" + fitName
}

// ---------- 上衣 ----------

func topChecks(category string, p *BodyProfile, row SizeRow, fit string) ([]check, string) {
	var checks []check
	ideal, accept := chestRange(category, p.Gender, fit)
	if row.Chest > 0 {
		ease := row.Chest - p.Chest
		c := check{Name: "chest", Label: "胸围", Ease: ease, Ideal: ideal, Accept: accept}
		switch {
		case ease < accept.lo:
			c.HardFail = true
			c.Reason = fmt.Sprintf("胸围放量仅 %.1fcm（低于下限 %.0fcm），扣子可能系不上/绷紧，穿不上", ease, accept.lo)
		case ease > accept.hi:
			c.HardFail = true
			c.Reason = fmt.Sprintf("胸围放量高达 %.1fcm（超出上限 %.0fcm），会像麻袋一样垮", ease, accept.hi)
		case ease < ideal.lo:
			c.Penalty = penaltyOf(ease, ideal)
			c.Reason = fmt.Sprintf("胸围放量 %.1fcm，比理想的 %s区间略小，偏修身", ease, rangeStr(ideal))
		case ease > ideal.hi:
			c.Penalty = penaltyOf(ease, ideal)
			c.Note = fmt.Sprintf("胸围放量 %.1fcm，宽松有余量", ease)
		default:
			c.Note = fmt.Sprintf("胸围放量 %.1fcm，落在理想区间", ease)
		}
		checks = append(checks, c)
	}

	if row.Shoulder > 0 {
		margin := row.Shoulder - p.Shoulder
		c := check{Name: "shoulder", Label: "肩宽", Ease: margin}
		if margin > 4 {
			c.Note = fmt.Sprintf("成衣肩宽比净肩宽大 %.1fcm，判断为落肩/oversize版型，肩部不会卡", margin)
		} else if margin < -2.5 {
			c.HardFail = true
			c.Reason = fmt.Sprintf("成衣肩宽比你的净肩宽还小 %.1fcm，肩部会绷住、抬手困难", -margin)
		} else {
			c.Ideal = interval{-1, 1.5}
			c.Accept = interval{-2, 3}
			c.Penalty = penaltyOf(margin, c.Ideal)
			if margin < -1 {
				c.Reason = fmt.Sprintf("肩宽余量仅 %.1fcm，肩部偏紧身", margin)
			} else {
				c.Note = fmt.Sprintf("肩宽余量 %.1fcm，肩线合适", margin)
			}
		}
		checks = append(checks, c)
	}

	lengthNote := ""
	if row.Length > 0 {
		expected := p.Height * topLengthRatio[category]
		diff := row.Length - expected
		acceptI := interval{-6, 6}
		if category == "coat" {
			acceptI = interval{-8, 10}
		}
		c := check{Name: "length", Label: "衣长", Ease: diff, Ideal: interval{-3, 3}, Accept: acceptI}
		if diff < acceptI.lo {
			c.HardFail = true
			c.Reason = fmt.Sprintf("衣长 %.0fcm 对你身高 %.0fcm 太短(短 %.1fcm)，比例会失调", row.Length, p.Height, -diff)
		} else {
			c.Penalty = penaltyOf(diff, c.Ideal)
			if diff < -3 {
				c.Reason = fmt.Sprintf("衣长比标准短 %.1fcm，偏短款", -diff)
			}
		}
		checks = append(checks, c)
		lengthNote = lengthFallNote(row.Length, p.Height)
	}
	return checks, lengthNote
}

// lengthFallNote 衣长落点 → 人话素材
func lengthFallNote(length, height float64) string {
	r := length / height
	switch {
	case r < 0.38:
		return fmt.Sprintf("衣长%.0fcm，短款，到腰线以上", length)
	case r < 0.41:
		return fmt.Sprintf("衣长%.0fcm，到腰线附近", length)
	case r < 0.45:
		return fmt.Sprintf("衣长%.0fcm，盖过腰带，到胯部", length)
	case r < 0.49:
		return fmt.Sprintf("衣长%.0fcm，到臀线上方，会盖住半个屁股", length)
	case r < 0.53:
		return fmt.Sprintf("衣长%.0fcm，到臀线以下，能遮住屁股", length)
	default:
		return fmt.Sprintf("衣长%.0fcm，长款，到大腿中部", length)
	}
}

// ---------- 裤装 ----------

func bottomChecks(category string, p *BodyProfile, row SizeRow, fit string, stretch bool) ([]check, string) {
	var checks []check
	lengthNote := ""

	if row.Waist > 0 {
		ideal := interval{2, 4}
		accept := interval{1, 7}
		if p.Gender == "female" {
			ideal = interval{1, 3}
			accept = interval{0.5, 5}
		}
		if stretch {
			accept.lo = 0
		}
		ease := row.Waist - p.Waist
		c := check{Name: "waist", Label: "腰围", Ease: ease, Ideal: ideal, Accept: accept}
		switch {
		case ease < accept.lo:
			c.HardFail = true
			c.Reason = fmt.Sprintf("腰围放量 %.1fcm，扣不上扣子", ease)
		case ease > accept.hi:
			c.HardFail = true
			c.Reason = fmt.Sprintf("腰围放量 %.1fcm，腰部会松垮下垂", ease)
		case ease < ideal.lo:
			c.Penalty = penaltyOf(ease, ideal)
			c.Reason = fmt.Sprintf("腰围放量 %.1fcm，偏紧，饭后会有勒感", ease)
		case ease > ideal.hi:
			c.Penalty = penaltyOf(ease, ideal)
			c.Reason = fmt.Sprintf("腰围放量 %.1fcm，比理想的 %s偏松，腰部容易往下掉", ease, rangeStr(ideal))
		default:
			c.Note = fmt.Sprintf("腰围放量 %.1fcm，合适", ease)
		}
		checks = append(checks, c)
	}

	if row.Thigh > 0 {
		ideal := interval{5, 10}
		accept := interval{3, 14}
		switch fit {
		case "slim":
			ideal, accept = interval{2, 5}, interval{1.5, 10}
		case "loose":
			ideal, accept = interval{8, 14}, interval{5, 18}
		}
		if p.Gender == "female" {
			ideal.lo = maxF(ideal.lo-1, 0.5)
			accept.lo = maxF(accept.lo-1, 0)
		}
		if stretch {
			accept.lo = maxF(accept.lo-1.5, 0)
		}
		ease := row.Thigh - p.Thigh
		c := check{Name: "thigh", Label: "大腿围", Ease: ease, Ideal: ideal, Accept: accept}
		if ease < accept.lo {
			c.HardFail = true
			c.Reason = fmt.Sprintf("大腿围放量仅 %.1fcm（低于 %.1fcm 安全线），大概率卡裆/绷腿，蹲下会勒", ease, accept.lo)
		} else if ease < ideal.lo {
			c.Penalty = penaltyOf(ease, ideal)
			c.Reason = fmt.Sprintf("大腿围放量 %.1fcm，偏紧，注意是否顶裆", ease)
		} else {
			c.Note = fmt.Sprintf("大腿围放量 %.1fcm，裆部腿围不顶", ease)
		}
		checks = append(checks, c)
	}

	if row.Hip > 0 {
		ease := row.Hip - p.Hip
		c := check{Name: "hip", Label: "臀围", Ease: ease, Ideal: interval{2, 6}, Accept: interval{0, 10}}
		if stretch {
			c.Accept.lo = -2
		}
		if ease < c.Accept.lo {
			c.HardFail = true
			c.Reason = fmt.Sprintf("臀围放量 %.1fcm，臀部绷紧、蹲下会开裂感", ease)
		} else {
			c.Penalty = penaltyOf(ease, c.Ideal)
			if ease < c.Ideal.lo {
				c.Reason = fmt.Sprintf("臀围放量 %.1fcm，偏紧身", ease)
			} else {
				c.Note = fmt.Sprintf("臀围放量 %.1fcm，合适", ease)
			}
		}
		checks = append(checks, c)
	}

	if row.Rise > 0 {
		needRatio := 0.155
		if p.Gender == "female" {
			needRatio = 0.15
		}
		need := p.Height * needRatio
		diff := row.Rise - need
		c := check{Name: "rise", Label: "直裆", Ease: diff, Ideal: interval{0, 5}, Accept: interval{-2, 8}}
		if diff < -3 {
			c.HardFail = true
			c.Reason = fmt.Sprintf("直裆 %.1fcm，比你的身形需求(约%.1fcm)短 %.1fcm，必卡裆", row.Rise, need, -diff)
		} else {
			c.Penalty = penaltyOf(diff, c.Ideal)
			if diff < 0 {
				c.Reason = fmt.Sprintf("直裆比需求短 %.1fcm，坐着时裆部会勒", -diff)
			} else {
				c.Note = fmt.Sprintf("直裆 %.1fcm，满足你的裆深需求(约%.1fcm)", row.Rise, need)
			}
		}
		checks = append(checks, c)
	}

	if row.Inseam > 0 && p.LegLength > 0 {
		bodyInseam, fromWaist := inseamFromLeg(p)
		diff := row.Inseam - bodyInseam
		c := check{Name: "inseam", Label: "内长", Ease: diff, Ideal: interval{1, 6}, Accept: interval{-2, 9}}
		if fromWaist {
			c.Note = fmt.Sprintf("你填的腿长 %.1fcm 更像腰线到脚踝，比较内长时已换算为约 %.1fcm", p.LegLength, bodyInseam)
		}
		if diff < -2 {
			c.HardFail = true
			if fromWaist {
				c.Reason = fmt.Sprintf("内长 %.1fcm 短于按腰线腿长 %.1fcm 换算后的 %.1fcm，会变九分裤甚至八分裤", row.Inseam, p.LegLength, bodyInseam)
			} else {
				c.Reason = fmt.Sprintf("内长 %.1fcm 短于你的腿长 %.1fcm，会变九分裤甚至八分裤", row.Inseam, bodyInseam)
			}
		} else {
			c.Penalty = penaltyOf(diff, c.Ideal)
		}
		checks = append(checks, c)
	} else if row.Length > 0 {
		ratio := 0.60
		if category == "shorts" {
			ratio = 0.32
		}
		expected := p.Height * ratio
		diff := row.Length - expected
		c := check{Name: "length", Label: "裤长", Ease: diff, Ideal: interval{-2, 3}, Accept: interval{-5, 6}}
		if diff < c.Accept.lo || diff > c.Accept.hi {
			c.Penalty = penaltyOf(diff, c.Ideal)
			c.Reason = fmt.Sprintf("裤长 %.0fcm 对你的身高偏差 %.1fcm，注意上身比例", row.Length, diff)
		} else {
			c.Penalty = penaltyOf(diff, c.Ideal)
		}
		checks = append(checks, c)
		lengthNote = pantLengthNote(row.Length, p.Height, category)
	}
	return checks, lengthNote
}

// inseamFromLeg 把档案腿长换成可与成衣内长比较的长度。
// 估算值和「裆底到脚踝」大约是身高的 0.47；超过身高 0.55 则按腰线到脚踝，扣掉一段直裆。
func inseamFromLeg(p *BodyProfile) (float64, bool) {
	if p.Height > 0 && p.LegLength > p.Height*0.55 {
		ratio := 0.155
		if p.Gender == "female" {
			ratio = 0.15
		}
		return p.LegLength - p.Height*ratio, true
	}
	return p.LegLength, false
}

func pantLengthNote(length, height float64, category string) string {
	r := length / height
	if category == "shorts" {
		switch {
		case r < 0.25:
			return fmt.Sprintf("裤长%.0fcm，超短裤", length)
		case r < 0.32:
			return fmt.Sprintf("裤长%.0fcm，到膝盖上方", length)
		default:
			return fmt.Sprintf("裤长%.0fcm，到膝盖及以下，偏五分", length)
		}
	}
	switch {
	case r < 0.52:
		return fmt.Sprintf("裤长%.0fcm，八分裤长度", length)
	case r < 0.57:
		return fmt.Sprintf("裤长%.0fcm，九分裤长度，脚踝会露出来", length)
	case r <= 0.64:
		return fmt.Sprintf("裤长%.0fcm，全长合适，脚背处轻微堆叠", length)
	default:
		return fmt.Sprintf("裤长%.0fcm，偏长，脚踝会堆积明显，需要卷边或裁改", length)
	}
}

// ---------- 评分辅助 ----------

// penaltyOf 超出理想区间的距离，每cm 1分，封顶10
func penaltyOf(v float64, ideal interval) float64 {
	d := 0.0
	if v < ideal.lo {
		d = ideal.lo - v
	} else if v > ideal.hi {
		d = v - ideal.hi
	}
	if d > 10 {
		d = 10
	}
	return d
}

func rangeStr(i interval) string { return fmt.Sprintf("%.0f~%.0fcm", i.lo, i.hi) }

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
