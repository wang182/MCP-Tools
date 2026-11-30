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
	UserID       string          `json:"user_id"`
	Gender       string          `json:"gender"`
	Height       float64         `json:"height_cm"`
	Weight       float64         `json:"weight_kg"`
	Fit          string          `json:"fit_preference,omitempty"`
	Chest        float64         `json:"chest_cm,omitempty"`
	Waist        float64         `json:"waist_cm,omitempty"`
	Hip          float64         `json:"hip_cm,omitempty"`
	Shoulder     float64         `json:"shoulder_cm,omitempty"`
	Thigh        float64         `json:"thigh_cm,omitempty"`
	LegLength    float64         `json:"leg_length_cm,omitempty"`
	Estimated    map[string]bool `json:"estimated,omitempty"`
	UpdatedAt    string          `json:"updated_at,omitempty"`
}

func (p *BodyProfile) Update(args map[string]any, gender string, height, weight float64) []string {
	var warnings []string
	p.Gender = gender
	p.Height = height
	p.Weight = weight
	if f := argString(args, "fit_preference"); f != "" {
		p.Fit = f
	}
	set := func(key string, dst *float64) {
		if v := argFloat(args, key); v > 0 {
			if *dst > 0 && *dst != v {
				warnings = append(warnings, fmt.Sprintf("%s 由 %.1f 更新为 %.1f", key, *dst, v))
			}
			*dst = v
		}
	}
	set("chest_cm", &p.Chest)
	set("waist_cm", &p.Waist)
	set("hip_cm", &p.Hip)
	set("shoulder_cm", &p.Shoulder)
	set("thigh_cm", &p.Thigh)
	set("leg_length_cm", &p.LegLength)

	p.Estimated = map[string]bool{}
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

// BodyUsed 推荐结果里展示的身体数据（带估算标记）。
func (p *BodyProfile) BodyUsed() map[string]any {
	m := map[string]any{
		"gender":      p.Gender,
		"height_cm":   p.Height,
		"weight_kg":   p.Weight,
		"chest_cm":    p.Chest,
		"waist_cm":    p.Waist,
		"shoulder_cm": p.Shoulder,
		"thigh_cm":    p.Thigh,
		"hip_cm":      p.Hip,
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
	if err := os.MkdirAll(dataDir(), 0o755); err != nil {
		return err
	}
	p.UserID = userID
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(profilePath(userID), b, 0o644)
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
		Sizes []SizeRow `json:"sizes"`
	}
	if err := json.Unmarshal([]byte(s), &wrapper); err != nil {
		return nil, fmt.Errorf("需要 {\"sizes\":[...]} 结构: %w", err)
	}
	for i := range wrapper.Sizes {
		if wrapper.Sizes[i].Size == "" {
			wrapper.Sizes[i].Size = fmt.Sprintf("第%d行", i+1)
		}
	}
	return wrapper.Sizes, nil
}
