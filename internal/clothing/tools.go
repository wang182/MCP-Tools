package clothing

import (
	"context"
	"encoding/json"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// Register 把衣服尺码工具挂到统一入口上。工具不读写磁盘，身体数据由调用方每次传入。
func Register(s *server.MCPServer) {
	s.AddTool(parseChartTool(), handleParseChart)
	s.AddTool(recommendTool(), handleRecommend)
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

func parseChartTool() mcp.Tool {
	return mcp.NewTool("parse_size_chart",
		mcp.WithDescription(
			"把商品详情页的尺码表文本（从截图识别或用户粘贴）解析为结构化 JSON。"+
				"返回归一化后的 rows（size/chest/shoulder/length/sleeve/waist/hip/thigh/rise/inseam 等字段，单位cm）及 warnings。"+
				"解析后核对 warnings，再把 rows 交给 recommend_size。"),
		mcp.WithString("raw_text", mcp.Required(), mcp.Description("尺码表原始文本，保留行列结构（竖线/制表符/多空格分隔均可）")),
	)
}

func recommendTool() mcp.Tool {
	return mcp.NewTool("recommend_size",
		mcp.WithDescription(
			"尺码推荐（确定性放量匹配）。每次调用都要带上身体数据，服务不保存档案。"+
				"必填 gender、height_cm、weight_kg；胸围、腰围、臀围、肩宽、大腿围、腿长有实测就传，没传的按身高体重估算并标记 estimated。"+
				"再给商品尺码表（chart_json 或 chart_text）和品类。用自然语言解释放量、衣长落点和被否决的码。"),
		mcp.WithString("gender", mcp.Required(), mcp.Enum("male", "female"), mcp.Description("性别")),
		mcp.WithNumber("height_cm", mcp.Required(), mcp.Description("身高(cm)")),
		mcp.WithNumber("weight_kg", mcp.Required(), mcp.Description("体重(kg)")),
		mcp.WithString("fit_preference", mcp.Enum("slim", "regular", "loose"), mcp.Description("本次合身偏好，默认 regular")),
		mcp.WithNumber("chest_cm", mcp.Description("净胸围(cm)，量最丰满处一圈")),
		mcp.WithNumber("waist_cm", mcp.Description("净腰围(cm)")),
		mcp.WithNumber("hip_cm", mcp.Description("净臀围(cm)，女生买裤子强烈建议提供")),
		mcp.WithNumber("shoulder_cm", mcp.Description("净肩宽(cm)，两侧肩峰之间的距离")),
		mcp.WithNumber("thigh_cm", mcp.Description("净大腿围(cm)，买裤子判断卡裆的关键参数")),
		mcp.WithNumber("leg_length_cm", mcp.Description("净腿长(cm)，内长口径：裆底到脚踝")),
		mcp.WithString("category", mcp.Required(),
			mcp.Description("品类：tshirt(含Polo)/shirt(衬衫)/hoodie(卫衣)/sweater(毛衣)/jacket(夹克外套)/coat(大衣风衣)/pants(长裤含牛仔裤)/shorts(短裤)"),
			mcp.Enum("tshirt", "shirt", "hoodie", "sweater", "jacket", "coat", "pants", "shorts")),
		mcp.WithString("chart_json", mcp.Description(
			"结构化尺码表 JSON：{\"sizes\":[{\"size\":\"M\",\"chest\":104,\"shoulder\":45,\"length\":68}]}。"+
				"字段均可选：chest/shoulder/length/sleeve/waist/hip/thigh/rise/inseam，单位 cm。数字也可以是字符串。")),
		mcp.WithString("chart_text", mcp.Description("尺码表原始文本。没有 chart_json 时使用内置解析器")),
		mcp.WithString("fabric", mcp.Enum("stretch", "non-stretch"),
			mcp.Description("面料弹性：stretch 含氨纶（放量要求放宽），默认 non-stretch")),
	)
}

func handleParseChart(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	raw := argString(req.GetArguments(), "raw_text")
	if raw == "" {
		return resultError("参数错误：raw_text 不能为空。请把尺码表文本传进来（截图请先识图转成文字）。")
	}
	parsed, err := ParseSizeChart(raw)
	if err != nil {
		return resultError("解析失败: " + err.Error() + "。请检查文本行列结构后重试，或手工构造 chart_json。")
	}
	parsed.Next = "请核对解析结果（尤其 warnings），确认无误后调用 recommend_size，并带上本次的性别、身高、体重和已有围度。"
	return resultJSON(parsed)
}

func handleRecommend(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := req.GetArguments()
	p, err := ProfileFromArgs(args)
	if err != nil {
		return resultError(err.Error())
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
	if fabric != "stretch" && fabric != "non-stretch" {
		return resultError("参数错误：fabric 必须是 stretch 或 non-stretch。")
	}

	rec := RunEngine(category, p, rows, p.Fit, fabric)
	rec.Warnings = append(rec.Warnings, warnings...)
	return resultJSON(rec)
}
