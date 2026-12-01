package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func main() {
	s := server.NewMCPServer(
		"clothing-size-mcp",
		"0.1.0",
		server.WithToolCapabilities(false),
		server.WithRecovery(),
		server.WithInstructions(
			"衣服尺码推荐助手。流程：1) 首次使用先调用 save_body_profile 收集用户性别、身高、体重，并建议补充净胸围、净腰围、肩宽、大腿围、净腿长（可选，未提供的字段会自动估算）；2) 用户给出商品尺码表（文本或截图）后，截图由 agent 识图转成文字，调用 parse_size_chart 归一化，或直接构造 chart_json；3) 调用 recommend_size 得到结构化推荐结果，用自然语言向用户解释每个候选码的放量、长度落点与权衡（例如：宽松选XL但衣长会盖住半个屁股，选L肩部偏紧）。",
		),
	)

	s.AddTool(saveProfileTool(), handleSaveProfile)
	s.AddTool(getProfileTool(), handleGetProfile)
	s.AddTool(parseChartTool(), handleParseChart)
	s.AddTool(recommendTool(), handleRecommend)

	if err := server.ServeStdio(s); err != nil {
		fmt.Fprintf(os.Stderr, "clothing-size-mcp server error: %v\n", err)
		os.Exit(1)
	}
}

// ---------- 参数解析辅助 ----------

func argString(args map[string]any, key string) string {
	v, ok := args[key]
	if !ok {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return fmt.Sprintf("%v", t)
	default:
		return ""
	}
}

func argFloat(args map[string]any, key string) float64 {
	v, ok := args[key]
	if !ok {
		return 0
	}
	switch t := v.(type) {
	case float64:
		return t
	case string:
		return parseNumber(t)
	default:
		return 0
	}
}

func resultJSON(v any) (*mcp.CallToolResult, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return mcp.NewToolResultText(string(b)), nil
}

func resultError(msg string) (*mcp.CallToolResult, error) {
	return mcp.NewToolResultError(msg), nil
}

// ---------- 工具定义 ----------

func saveProfileTool() mcp.Tool {
	return mcp.NewTool("save_body_profile",
		mcp.WithDescription(
			"保存/更新用户身体档案（本地持久化，只需填一次）。首次必填：gender、height_cm、weight_kg；已有档案时只传要改的字段，其余保留，估算项仍标记 estimated。"+
				"强烈建议让用户提供（可提高推荐精度）：净胸围、净腰围、肩宽、大腿围、净腿长（裆底到脚踝）、臀围。"+
				"未提供的字段会按身高体重自动估算，并在结果中标记 estimated。fit_preference 描述用户偏好：slim(修身)/regular(标准)/loose(宽松)。"),
		mcp.WithString("gender", mcp.Required(), mcp.Enum("male", "female"), mcp.Description("性别")),
		mcp.WithNumber("height_cm", mcp.Required(), mcp.Description("身高(cm)")),
		mcp.WithNumber("weight_kg", mcp.Required(), mcp.Description("体重(kg)")),
		mcp.WithString("fit_preference", mcp.Enum("slim", "regular", "loose"), mcp.Description("合身偏好，默认 regular")),
		mcp.WithNumber("chest_cm", mcp.Description("净胸围(cm)，量最丰满处一圈")),
		mcp.WithNumber("waist_cm", mcp.Description("净腰围(cm)")),
		mcp.WithNumber("hip_cm", mcp.Description("净臀围(cm)，女生买裤子/裙子强烈建议提供")),
		mcp.WithNumber("shoulder_cm", mcp.Description("净肩宽(cm)，两侧肩峰之间的距离")),
		mcp.WithNumber("thigh_cm", mcp.Description("净大腿围(cm)，买裤子判断卡裆的关键参数")),
		mcp.WithNumber("leg_length_cm", mcp.Description("净腿长(cm)，内长口径：裆底到脚踝。已有档案时可以不传，只更新要改的字段")),
		mcp.WithString("user_id", mcp.Description("档案名，默认 default，一般不用传")),
	)
}

func getProfileTool() mcp.Tool {
	return mcp.NewTool("get_body_profile",
		mcp.WithDescription("读取已保存的用户身体档案。若无档案返回 NO_PROFILE 错误，此时应引导用户调用 save_body_profile。"),
		mcp.WithString("user_id", mcp.Description("档案名，默认 default")),
	)
}

func parseChartTool() mcp.Tool {
	return mcp.NewTool("parse_size_chart",
		mcp.WithDescription(
			"把商品详情页的尺码表文本（从截图识别或用户粘贴）解析为结构化 JSON。"+
				"返回归一化后的 rows（size/chest/shoulder/length/sleeve/waist/hip/thigh/rise/inseam 等字段，单位cm）及 warnings。"+
				"解析后 agent 应检查 warnings 并与原图核对关键数字，再把 rows 交给 recommend_size。"),
		mcp.WithString("raw_text", mcp.Required(), mcp.Description("尺码表原始文本，保留行列结构（竖线/制表符/多空格分隔均可）")),
	)
}

func recommendTool() mcp.Tool {
	return mcp.NewTool("recommend_size",
		mcp.WithDescription(
			"尺码推荐引擎（确定性放量匹配）。输入商品尺码表(chart_json 或 chart_text)与品类，输出每个码的放量分析、"+
				"卡裆/绷腿预警、衣长落点(如'盖住半个屁股')、推荐码与备选码及理由。"+
				"结果为结构化数据，请用自然语言向用户解释权衡。若用户无身体档案会返回 NO_PROFILE。"),
		mcp.WithString("category", mcp.Required(),
			mcp.Description("品类：tshirt(含Polo)/shirt(衬衫)/hoodie(卫衣)/sweater(毛衣)/jacket(夹克外套)/coat(大衣风衣)/pants(长裤含牛仔裤)/shorts(短裤)"),
			mcp.Enum("tshirt", "shirt", "hoodie", "sweater", "jacket", "coat", "pants", "shorts")),
		mcp.WithString("chart_json", mcp.Description(
			"结构化尺码表 JSON，格式：{\"sizes\":[{\"size\":\"M\",\"chest\":104,\"shoulder\":45,\"length\":68}]}。"+
				"字段均可选：chest胸围/shoulder肩宽/length衣长或裤长/sleeve袖长/waist腰围/hip臀围/thigh大腿围/rise直裆(上裆)/inseam内长，单位cm")),
		mcp.WithString("chart_text", mcp.Description("尺码表原始文本（若没有 chart_json，会自动调用内置解析器）")),
		mcp.WithString("fabric", mcp.Enum("stretch", "non-stretch"),
			mcp.Description("面料弹性：stretch含氨纶/弹力面料(放量要求放宽)，默认 non-stretch")),
		mcp.WithString("fit_preference", mcp.Enum("slim", "regular", "loose"),
			mcp.Description("本次购买偏好，默认用档案里的值")),
		mcp.WithString("user_id", mcp.Description("档案名，默认 default")),
	)
}

// ---------- 工具处理器 ----------

func handleSaveProfile(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := req.GetArguments()

	userID, err := safeUserID(argString(args, "user_id"))
	if err != nil {
		return resultError("参数错误：" + err.Error())
	}

	p, loadErr := loadProfile(userID)
	if loadErr != nil {
		p = &BodyProfile{}
	}
	gender := argString(args, "gender")
	if gender == "" {
		gender = p.Gender
	}
	if gender != "male" && gender != "female" {
		return resultError("参数错误：gender 必须是 male 或 female。请先询问用户性别。")
	}
	height := argFloat(args, "height_cm")
	if height == 0 {
		height = p.Height
	}
	weight := argFloat(args, "weight_kg")
	if weight == 0 {
		weight = p.Weight
	}
	if height < 100 || height > 230 {
		return resultError(fmt.Sprintf("参数错误：height_cm=%v 不在合理范围(100-230)，请与用户确认。", height))
	}
	if weight < 25 || weight > 200 {
		return resultError(fmt.Sprintf("参数错误：weight_kg=%v 不在合理范围(25-200)，请与用户确认。", weight))
	}

	warnings := p.Update(args, gender, height, weight)
	if err := saveProfile(userID, p); err != nil {
		return resultError("保存档案失败: " + err.Error())
	}

	out := map[string]any{
		"ok":           true,
		"user_id":      userID,
		"profile":      p,
		"completeness": p.Completeness(),
		"warnings":     warnings,
		"next":         "档案已保存。若 completeness.estimated 非空，请在推荐完成后按 measure_guide 引导用户实测补齐。接下来用户给商品尺码表时调用 parse_size_chart 或直接 recommend_size。",
	}
	return resultJSON(out)
}

func handleGetProfile(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	userID, err := safeUserID(argString(req.GetArguments(), "user_id"))
	if err != nil {
		return resultError("参数错误：" + err.Error())
	}
	p, err := loadProfile(userID)
	if err != nil {
		return resultError(
			"NO_PROFILE：该用户还没有身体档案。请引导用户调用 save_body_profile，" +
				"必填 gender(male/female)、height_cm、weight_kg；并建议提供净胸围、净腰围、肩宽、大腿围、净腿长（可选，缺省会自动估算）。")
	}
	out := map[string]any{
		"ok":           true,
		"user_id":      userID,
		"profile":      p,
		"completeness": p.Completeness(),
		"hint":         "completeness.estimated 为估算项，建议在合适时机引导用户实测替换；胸围/腰围等为估算值的字段会拉低推荐精度。",
	}
	return resultJSON(out)
}

func handleParseChart(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	raw := argString(req.GetArguments(), "raw_text")
	if raw == "" {
		return resultError("参数错误：raw_text 不能为空。请把尺码表文本传进来（截图请先由你识图转成文字）。")
	}
	parsed, err := ParseSizeChart(raw)
	if err != nil {
		return resultError("解析失败: " + err.Error() + "。请检查文本行列结构后重试，或手工构造 chart_json。")
	}
	parsed.Next = "请核对解析结果（尤其 warnings 里的字段），确认无误后调用 recommend_size，category 参数需指定品类。"
	return resultJSON(parsed)
}

func handleRecommend(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := req.GetArguments()

	userID, err := safeUserID(argString(args, "user_id"))
	if err != nil {
		return resultError("参数错误：" + err.Error())
	}
	p, err := loadProfile(userID)
	if err != nil {
		return resultError(
			"NO_PROFILE：用户还没有身体档案，无法推荐尺码。请引导用户调用 save_body_profile，" +
				"必填 gender、height_cm、weight_kg；建议补充净胸围、净腰围、肩宽、大腿围、净腿长。")
	}

	category := argString(args, "category")
	if !validCategory(category) {
		return resultError("参数错误：category 必须是 tshirt/shirt/hoodie/sweater/jacket/coat/pants/shorts 之一。")
	}

	var rows []SizeRow
	warnings := []string{}
	if cj := argString(args, "chart_json"); cj != "" {
		rows, err = parseChartJSON(cj)
		if err != nil {
			return resultError("chart_json 解析失败: " + err.Error())
		}
	} else if raw := argString(args, "chart_text"); raw != "" {
		parsed, perr := ParseSizeChart(raw)
		if perr != nil {
			return resultError("chart_text 解析失败: " + perr.Error() + "。建议改用 chart_json 手工传入。")
		}
		rows = parsed.Rows
		warnings = append(warnings, parsed.Warnings...)
	} else {
		return resultError("参数错误：chart_json 和 chart_text 至少提供一个。")
	}
	if len(rows) == 0 || !chartComparable(category, rows) {
		return resultError("尺码表缺少成衣尺寸（上衣需要胸围、肩宽或衣长；裤装需要腰围、臀围、大腿围、直裆、内长或裤长）。只有建议身高体重的表无法做放量匹配，请向商家确认成衣尺寸。")
	}

	fabric := argString(args, "fabric")
	if fabric == "" {
		fabric = "non-stretch"
	}
	fit := argString(args, "fit_preference")
	if fit == "" {
		fit = p.Fit
	}
	if fit == "" {
		fit = "regular"
	}

	rec := RunEngine(category, p, rows, fit, fabric)
	rec.Warnings = append(rec.Warnings, warnings...)
	return resultJSON(rec)
}
