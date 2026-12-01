package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

func timeNow() string { return time.Now().Format("2006-01-02 15:04:05") }

// ---------- 尺码表文本解析 ----------

type SizeRow struct {
	Size       string  `json:"size"`
	Chest      float64 `json:"chest,omitempty"`
	Shoulder   float64 `json:"shoulder,omitempty"`
	Length     float64 `json:"length,omitempty"`
	Sleeve     float64 `json:"sleeve,omitempty"`
	Waist      float64 `json:"waist,omitempty"`
	Hip        float64 `json:"hip,omitempty"`
	Thigh      float64 `json:"thigh,omitempty"`
	Rise       float64 `json:"rise,omitempty"`
	Inseam     float64 `json:"inseam,omitempty"`
	HeightHint string  `json:"height_hint,omitempty"`
	WeightHint string  `json:"weight_hint,omitempty"`
}

type ParsedChart struct {
	Unit     string    `json:"unit"`
	Rows     []SizeRow `json:"rows"`
	Warnings []string  `json:"warnings,omitempty"`
	Next     string    `json:"next"`
}

// headerAlias 表头归一化。中文电商尺码表常见叫法。
var headerAlias = []struct {
	key   string
	names []string
}{
	{"chest_half", []string{"胸宽", "平铺胸围", "半胸围", "胸围平铺"}},
	{"chest", []string{"胸围", "胸"}},
	{"shoulder", []string{"肩宽"}},
	{"length", []string{"衣长", "裤长", "后中长", "裙长", "后衣长"}},
	{"sleeve", []string{"袖长"}},
	{"waist", []string{"腰围"}},
	{"hip", []string{"臀围"}},
	{"thigh", []string{"大腿围", "腿围", "裤腿围"}},
	{"rise", []string{"直裆", "上裆", "前裆", "浪深", "裆长", "立裆"}},
	{"inseam", []string{"内长", "下裆"}},
	{"height_hint", []string{"建议身高", "适合身高", "身高"}},
	{"weight_hint", []string{"建议体重", "适合体重", "体重"}},
}

var fieldNames = map[string]string{
	"chest": "胸围", "shoulder": "肩宽", "length": "衣长/裤长", "sleeve": "袖长",
	"waist": "腰围", "hip": "臀围", "thigh": "大腿围", "rise": "直裆",
	"inseam": "内长", "height_hint": "建议身高", "weight_hint": "建议体重",
}

// normalizeHeader 去掉括号注释和单位，映射为标准字段名，空串表示忽略。
func normalizeHeader(h string) string {
	// 去掉括号及内容：(cm) （厘米） [M]
	for _, pair := range [][2]string{{"(", ")"}, {"（", "）"}, {"[", "]"}, {"【", "】"}} {
		if i := strings.Index(h, pair[0]); i >= 0 {
			if j := strings.Index(h[i:], pair[1]); j >= 0 {
				h = h[:i] + h[i+j+1:]
			}
		}
	}
	h = strings.TrimSpace(h)
	if h == "" {
		return ""
	}
	for _, a := range headerAlias {
		for _, n := range a.names {
			if strings.Contains(h, n) {
				return a.key
			}
		}
	}
	// 尺码列
	switch {
	case strings.Contains(h, "尺码"), strings.Contains(h, "码数"),
		strings.Contains(h, "型号"), strings.Contains(h, "规格"),
		strings.EqualFold(h, "size"), strings.EqualFold(h, "码"):
		return "size"
	}
	return ""
}

func splitRow(line string) []string {
	if strings.Contains(line, "|") {
		return splitTrim(line, "|")
	}
	if strings.Contains(line, "\t") {
		return splitTrim(line, "\t")
	}
	if strings.Contains(line, "　") { // 全角空格
		return splitTrim(line, "　")
	}
	// 两个及以上半角空格
	if fields := splitMultiSpace(line); len(fields) > 1 {
		return fields
	}
	return splitTrim(line, " ")
}

func splitTrim(line, sep string) []string {
	parts := strings.Split(line, sep)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

var multiSpaceRe = regexp.MustCompile(`\s{2,}`)

func splitMultiSpace(line string) []string {
	var out []string
	for _, p := range multiSpaceRe.Split(strings.TrimSpace(line), -1) {
		if p != "" {
			out = append(out, strings.TrimSpace(p))
		}
	}
	return out
}

// ParseSizeChart 把尺码表文本解析为结构化数据。
func ParseSizeChart(raw string) (*ParsedChart, error) {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var header []string
	var headerKeys []string
	var rows []SizeRow
	var warnings []string

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// 跳过说明行
		if strings.Contains(line, "单位") && !strings.Contains(line, "|") && !strings.Contains(line, "\t") {
			warnings = append(warnings, "忽略说明行: "+line)
			continue
		}
		cells := splitRow(line)
		if len(cells) < 2 {
			warnings = append(warnings, "无法解析行(分隔符不足): "+line)
			continue
		}
		if header == nil {
			// 第一行作为表头
			header = cells
			for _, c := range cells {
				headerKeys = append(headerKeys, normalizeHeader(c))
			}
			hasSize := false
			for _, k := range headerKeys {
				if k == "size" {
					hasSize = true
				}
			}
			if !hasSize {
				// 可能不是表头而是数据行（无表头表格）
				row, ok := rowFromCells(headerKeysFallback(cells), cells)
				if !ok {
					return nil, fmt.Errorf("首行既不是可识别的表头，也无法当数据行解析：%s", line)
				}
				rows = append(rows, row)
				warnings = append(warnings, "未识别到表头，已按 尺码/胸围/肩宽/衣长 顺序猜测，请核对")
				continue
			}
			continue
		}
		row, ok := rowFromCells(headerKeys, cells)
		if !ok {
			warnings = append(warnings, "无法解析行: "+line)
			continue
		}
		rows = append(rows, row)
	}

	if len(rows) == 0 {
		return nil, fmt.Errorf("没有解析出任何尺码行，请检查文本是否保留了表格结构")
	}
	// 通用检查
	used := map[string]bool{}
	for _, k := range headerKeys {
		used[k] = true
	}
	for _, h := range header {
		if strings.Contains(h, "横裆") {
			warnings = append(warnings, "已忽略「横裆」：它是平铺裆宽，不是大腿围，不能用来判断卡裆")
		}
		if strings.Contains(h, "袖口") {
			warnings = append(warnings, "已忽略「袖口」：它不是袖长")
		}
	}
	if used["chest_half"] {
		warnings = append(warnings, "胸宽/平铺胸围已按半围×2 换算成整圈胸围")
	} else if maxChest := maxRowChest(rows); maxChest > 0 && maxChest < 70 {
		for i := range rows {
			if rows[i].Chest > 0 {
				rows[i].Chest *= 2
			}
		}
		warnings = append(warnings, fmt.Sprintf("胸围最大值 %.0fcm，判断为平铺/半胸围，已×2。若原本就是整圈胸围，请改用 chart_json 传入整圈尺寸", maxChest))
	}
	if !used["chest"] && !used["chest_half"] && !used["waist"] {
		warnings = append(warnings, "尺码表中没有胸围或腰围数据，放量匹配精度会受限，建议向商家索要成衣尺寸")
	}
	return &ParsedChart{
		Unit:     "cm",
		Rows:     rows,
		Warnings: warnings,
	}, nil
}

func maxRowChest(rows []SizeRow) float64 {
	m := 0.0
	for _, r := range rows {
		if r.Chest > m {
			m = r.Chest
		}
	}
	return m
}

func headerKeysFallback(cells []string) []string {
	// 无表头时的猜测顺序
	keys := []string{"size", "chest", "shoulder", "length", "sleeve", "waist", "hip", "thigh", "rise"}
	for len(keys) < len(cells) {
		keys = append(keys, "")
	}
	return keys
}

func rowFromCells(keys, cells []string) (SizeRow, bool) {
	var row SizeRow
	if len(keys) == 0 {
		return row, false
	}
	row.Size = cells[0]
	ok := false
	for i, k := range keys {
		if i >= len(cells) || k == "" || k == "size" {
			if k == "size" && i < len(cells) {
				row.Size = cells[i]
			}
			continue
		}
		v := parseNumber(cells[i])
		switch k {
		case "chest":
			row.Chest = v
		case "chest_half":
			row.Chest = v * 2
		case "shoulder":
			row.Shoulder = v
		case "length":
			row.Length = v
		case "sleeve":
			row.Sleeve = v
		case "waist":
			row.Waist = v
		case "hip":
			row.Hip = v
		case "thigh":
			row.Thigh = v
		case "rise":
			row.Rise = v
		case "inseam":
			row.Inseam = v
		case "height_hint":
			row.HeightHint = strings.TrimSpace(cells[i])
		case "weight_hint":
			row.WeightHint = strings.TrimSpace(cells[i])
		}
		if v > 0 {
			ok = true
		}
	}
	return row, ok
}
