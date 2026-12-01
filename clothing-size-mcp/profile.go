package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// BodyProfile 用户身体档案。数值字段 0 表示未提供。
type BodyProfile struct {
	UserID    string          `json:"user_id"`
	Gender    string          `json:"gender"`
	Height    float64         `json:"height_cm"`
	Weight    float64         `json:"weight_kg"`
	Fit       string          `json:"fit_preference,omitempty"`
	Chest     float64         `json:"chest_cm,omitempty"`
	Waist     float64         `json:"waist_cm,omitempty"`
	Hip       float64         `json:"hip_cm,omitempty"`
	Shoulder  float64         `json:"shoulder_cm,omitempty"`
	Thigh     float64         `json:"thigh_cm,omitempty"`
	LegLength float64         `json:"leg_length_cm,omitempty"`
	Estimated map[string]bool `json:"estimated,omitempty"`
	UpdatedAt string          `json:"updated_at,omitempty"`
}

func (p *BodyProfile) Update(args map[string]any, gender string, height, weight float64) []string {
	var warnings []string
	p.Gender = gender
	p.Height = height
	p.Weight = weight
	if f := argString(args, "fit_preference"); f != "" {
		p.Fit = f
	}
	if p.Estimated == nil {
		p.Estimated = map[string]bool{}
	}
	set := func(key string, dst *float64) {
		if _, ok := args[key]; !ok {
			return
		}
		v := argFloat(args, key)
		if v <= 0 {
			return
		}
		if *dst > 0 && *dst != v {
			warnings = append(warnings, fmt.Sprintf("%s 由 %.1f 更新为 %.1f", key, *dst, v))
		}
		*dst = v
		delete(p.Estimated, key)
	}
	set("chest_cm", &p.Chest)
	set("waist_cm", &p.Waist)
	set("hip_cm", &p.Hip)
	set("shoulder_cm", &p.Shoulder)
	set("thigh_cm", &p.Thigh)
	set("leg_length_cm", &p.LegLength)

	// 仍标记为估算的字段按新的身高体重重算；实测值保留。
	if p.Estimated["chest_cm"] {
		p.Chest = 0
	}
	if p.Estimated["waist_cm"] {
		p.Waist = 0
	}
	if p.Estimated["hip_cm"] {
		p.Hip = 0
	}
	if p.Estimated["shoulder_cm"] {
		p.Shoulder = 0
	}
	if p.Estimated["thigh_cm"] {
		p.Thigh = 0
	}
	if p.Estimated["leg_length_cm"] {
		p.LegLength = 0
	}
	p.Estimate()
	p.UpdatedAt = nowStr()
	return warnings
}

// Estimate 按身高体重估算缺失的身体数据（经验公式，冷启动用）。
func (p *BodyProfile) Estimate() []string {
	var notes []string
	if p.Estimated == nil {
		p.Estimated = map[string]bool{}
	}
	std := p.Height - 105 // 标准体重
	if p.Gender == "female" {
		std = p.Height - 110
	}
	dW := p.Weight - std
	if dW > 25 {
		dW = 25
	}
	if dW < -15 {
		dW = -15
	}

	est := func(name string, dst *float64, val float64) {
		if *dst <= 0 {
			*dst = val
			p.Estimated[name] = true
			notes = append(notes, fmt.Sprintf("%s 为估算值 %.1fcm，建议实测填入以提高精度", name, val))
		}
	}

	if p.Gender == "female" {
		est("chest_cm", &p.Chest, p.Height*0.52+dW*0.4)
		est("waist_cm", &p.Waist, p.Height*0.41+dW*0.6)
		est("shoulder_cm", &p.Shoulder, p.Height*0.25+dW*0.05)
		est("hip_cm", &p.Hip, p.Chest+2)
	} else {
		est("chest_cm", &p.Chest, p.Height*0.55+dW*0.4)
		est("waist_cm", &p.Waist, p.Height*0.44+dW*0.7)
		est("shoulder_cm", &p.Shoulder, p.Height*0.26+dW*0.05)
		est("hip_cm", &p.Hip, p.Chest-2)
	}
	est("thigh_cm", &p.Thigh, p.Waist*0.68)
	est("leg_length_cm", &p.LegLength, p.Height*0.47)
	return notes
}

// sixDims 六个建议实测的核心维度。
var sixDims = []string{"chest_cm", "waist_cm", "hip_cm", "shoulder_cm", "thigh_cm", "leg_length_cm"}

// measureGuide 各维度的实测指导（agent 据此引导用户量体）。
var measureGuide = map[string]string{
	"chest_cm":      "净胸围：软尺水平绕胸部最丰满处一圈，正常呼吸，垫一指松量",
	"waist_cm":      "净腰围：肚脐上方最细处水平一圈，不要收腹",
	"hip_cm":        "净臀围：臀部最丰满处水平一圈（女生买裤子必测）",
	"shoulder_cm":   "净肩宽：从背后量两侧肩峰点（肩膀最外侧骨凸）的直线距离",
	"thigh_cm":      "净大腿围：大腿根最粗处水平一圈（卡裆预警核心参数，买裤子强烈建议）",
	"leg_length_cm": "净腿长（内长口径）：从裆底量到脚踝，赤脚。若量的是腰线到脚踝，数值会明显偏大，推荐时会自动扣掉一段直裆",
}

// Completeness 档案完整度：哪些是实测、哪些是估算、缺的怎么量。
// agent 应引导用户把估算项逐个实测替换，参数越全推荐越准。
func (p *BodyProfile) Completeness() map[string]any {
	var measured, estimated []string
	guide := map[string]string{}
	for _, k := range sixDims {
		if p.Estimated[k] {
			estimated = append(estimated, k)
			guide[k] = measureGuide[k]
		} else {
			measured = append(measured, k)
		}
	}
	return map[string]any{
		"measured":      measured,
		"estimated":     estimated,
		"complete":      len(estimated) == 0,
		"measure_guide": guide,
		"agent_hint":    profileHint(len(estimated), len(measured)),
	}
}

func profileHint(estN, measN int) string {
	if estN == 0 {
		return "档案完整（6项全实测），推荐精度最高。"
	}
	return fmt.Sprintf("还有 %d 项是估算值（%d 项已实测）。请在合适时机引导用户按 measure_guide 实测后重新调用 save_body_profile 更新——但不要打断当前推荐流程，可以推荐完再补。", estN, measN)
}

// BodyUsed 推荐结果里展示的身体数据（带估算标记）。
func (p *BodyProfile) BodyUsed() map[string]any {
	m := map[string]any{
		"gender":        p.Gender,
		"height_cm":     p.Height,
		"weight_kg":     p.Weight,
		"chest_cm":      p.Chest,
		"waist_cm":      p.Waist,
		"shoulder_cm":   p.Shoulder,
		"thigh_cm":      p.Thigh,
		"hip_cm":        p.Hip,
		"leg_length_cm": p.LegLength,
	}
	for k := range p.Estimated {
		m[k+"_estimated"] = true
	}
	return m
}

// ---------- 存储 ----------

func dataDir() string {
	if d := os.Getenv("CLOTHING_SIZE_DATA_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".clothing-size-mcp")
}

func profilePath(userID string) string {
	return filepath.Join(dataDir(), "profile_"+userID+".json")
}

func loadProfile(userID string) (*BodyProfile, error) {
	b, err := os.ReadFile(profilePath(userID))
	if err != nil {
		return nil, err
	}
	p := &BodyProfile{}
	if err := json.Unmarshal(b, p); err != nil {
		return nil, err
	}
	return p, nil
}

func saveProfile(userID string, p *BodyProfile) error {
	if err := os.MkdirAll(dataDir(), 0o700); err != nil {
		return err
	}
	p.UserID = userID
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(profilePath(userID), b, 0o600)
}

// safeUserID 把档案名限制成文件名安全字符，避免拼进路径后跳出数据目录。
func safeUserID(id string) (string, error) {
	if id == "" {
		return "default", nil
	}
	if len(id) > 64 {
		return "", fmt.Errorf("user_id 最长 64 个字符")
	}
	for _, r := range id {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_'
		if !ok {
			return "", fmt.Errorf("user_id 只能包含字母、数字、下划线和中划线")
		}
	}
	return id, nil
}

// ---------- 杂项 ----------

var numRe = regexp.MustCompile(`[-+]?\d+(\.\d+)?`)

func parseNumber(s string) float64 {
	m := numRe.FindString(strings.TrimSpace(s))
	if m == "" {
		return 0
	}
	v, _ := strconv.ParseFloat(m, 64)
	return v
}

func flexFloat(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case string:
		return parseNumber(t)
	case json.Number:
		f, _ := t.Float64()
		return f
	default:
		return 0
	}
}

func stringish(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return ""
	}
}

func nowStr() string {
	return timeNow()
}

func validCategory(c string) bool {
	switch c {
	case "tshirt", "shirt", "hoodie", "sweater", "jacket", "coat", "pants", "shorts":
		return true
	}
	return false
}

// parseChartJSON 解析 chart_json 参数：{"sizes":[{"size":"M","chest":104,...}]}
func parseChartJSON(s string) ([]SizeRow, error) {
	var wrapper struct {
		Sizes []map[string]any `json:"sizes"`
	}
	if err := json.Unmarshal([]byte(s), &wrapper); err != nil {
		return nil, fmt.Errorf("需要 {\"sizes\":[...]} 结构: %w", err)
	}
	rows := make([]SizeRow, 0, len(wrapper.Sizes))
	for i, m := range wrapper.Sizes {
		row := SizeRow{
			Size:       stringish(m["size"]),
			Chest:      flexFloat(m["chest"]),
			Shoulder:   flexFloat(m["shoulder"]),
			Length:     flexFloat(m["length"]),
			Sleeve:     flexFloat(m["sleeve"]),
			Waist:      flexFloat(m["waist"]),
			Hip:        flexFloat(m["hip"]),
			Thigh:      flexFloat(m["thigh"]),
			Rise:       flexFloat(m["rise"]),
			Inseam:     flexFloat(m["inseam"]),
			HeightHint: stringish(m["height_hint"]),
			WeightHint: stringish(m["weight_hint"]),
		}
		if row.WeightHint == "" {
			row.WeightHint = stringish(m["weight"])
		}
		if row.Size == "" {
			row.Size = fmt.Sprintf("第%d行", i+1)
		}
		rows = append(rows, row)
	}
	return rows, nil
}
