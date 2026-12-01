package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
)

func TestServerSmoke(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "clothing-size-mcp")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = "."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build server: %v\n%s", err, out)
	}
	data := filepath.Join(dir, "data")
	c, err := client.NewStdioMCPClient(bin, []string{"CLOTHING_SIZE_DATA_DIR=" + data})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx, mcp.InitializeRequest{
		Params: mcp.InitializeParams{
			ProtocolVersion: mcp.LATEST_PROTOCOL_VERSION,
			ClientInfo:      mcp.Implementation{Name: "smoke", Version: "0"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	tools, err := c.ListTools(ctx, mcp.ListToolsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 4 {
		t.Fatalf("tools=%d", len(tools.Tools))
	}

	save, isErr := callTool(t, ctx, c, "save_body_profile", map[string]any{
		"gender": "male", "height_cm": 172, "weight_kg": 70,
	})
	if isErr {
		t.Fatalf("save: %s", save)
	}

	again, isErr := callTool(t, ctx, c, "save_body_profile", map[string]any{
		"thigh_cm": 60,
	})
	if isErr {
		t.Fatalf("partial save: %s", again)
	}
	var saved struct {
		Profile struct {
			Chest     float64         `json:"chest_cm"`
			Thigh     float64         `json:"thigh_cm"`
			Estimated map[string]bool `json:"estimated"`
		} `json:"profile"`
	}
	if err := json.Unmarshal([]byte(again), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Profile.Thigh != 60 || saved.Profile.Estimated["thigh_cm"] {
		t.Fatalf("thigh should be measured: %+v", saved.Profile)
	}
	if !saved.Profile.Estimated["chest_cm"] || saved.Profile.Chest <= 0 {
		t.Fatalf("chest should stay estimated: %+v", saved.Profile)
	}

	fi, err := os.Stat(filepath.Join(data, "profile_default.json"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%o", fi.Mode().Perm())
	}

	parsed, isErr := callTool(t, ctx, c, "parse_size_chart", map[string]any{
		"raw_text": "尺码 | 胸宽 | 衣长 | 建议体重\nM | 52 | 68 | 70kg\nL | 56 | 70 | 80kg",
	})
	if isErr {
		t.Fatalf("parse: %s", parsed)
	}
	if !strings.Contains(parsed, `"chest": 104`) || !strings.Contains(parsed, "半围") {
		t.Fatalf("half chest not applied: %s", parsed)
	}

	rec, isErr := callTool(t, ctx, c, "recommend_size", map[string]any{
		"category":   "tshirt",
		"chart_text": "尺码 | 胸宽 | 衣长 | 建议体重\nM | 52 | 68 | 70kg\nL | 56 | 70 | 80kg",
	})
	if isErr {
		t.Fatalf("recommend: %s", rec)
	}
	var got struct {
		Suitable bool `json:"suitable"`
		Pick     struct {
			Size string `json:"size"`
		} `json:"pick"`
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(rec), &got); err != nil {
		t.Fatalf("recommend json: %v\n%s", err, rec)
	}
	if !got.Suitable || got.Pick.Size == "" {
		t.Fatalf("expected a pick, got %s", rec)
	}
	for _, w := range got.Warnings {
		if strings.Contains(w, "建议体重") {
			t.Fatalf("70kg chart should not warn weight: %s", w)
		}
	}
	t.Logf("tshirt pick=%s chest_estimated=%.1f", got.Pick.Size, saved.Profile.Chest)

	bad, isErr := callTool(t, ctx, c, "recommend_size", map[string]any{
		"category":   "tshirt",
		"chart_text": "尺码 | 建议体重\nM | 70kg\nL | 80kg",
	})
	if !isErr || !strings.Contains(bad, "成衣尺寸") {
		t.Fatalf("weight-only chart should error, isErr=%v body=%s", isErr, bad)
	}

	if _, isErr := callTool(t, ctx, c, "save_body_profile", map[string]any{
		"waist_cm": 82, "thigh_cm": 58, "leg_length_cm": 105,
	}); isErr {
		t.Fatal("save legs")
	}
	pants, isErr := callTool(t, ctx, c, "recommend_size", map[string]any{
		"category": "pants",
		"chart_json": `{"sizes":[{"size":"32","waist":"86","thigh":"64","inseam":"78"}]}`,
	})
	if isErr {
		t.Fatalf("pants: %s", pants)
	}
	var pantsGot struct {
		Suitable bool `json:"suitable"`
		Pick     struct {
			Size string `json:"size"`
		} `json:"pick"`
		Rejected []struct {
			Reasons []string `json:"reasons"`
		} `json:"rejected"`
	}
	if err := json.Unmarshal([]byte(pants), &pantsGot); err != nil {
		t.Fatalf("pants json: %v\n%s", err, pants)
	}
	if !pantsGot.Suitable || pantsGot.Pick.Size != "32" {
		t.Fatalf("waist-to-ankle leg should still fit inseam 78: %s", pants)
	}
	for _, r := range pantsGot.Rejected {
		for _, reason := range r.Reasons {
			if strings.Contains(reason, "内长") {
				t.Fatalf("inseam hard fail: %s", reason)
			}
		}
	}
	t.Logf("pants pick=%s", pantsGot.Pick.Size)

	denied, isErr := callTool(t, ctx, c, "get_body_profile", map[string]any{"user_id": "../etc"})
	if !isErr {
		t.Fatalf("path user_id should fail: %s", denied)
	}
}

func callTool(t *testing.T, ctx context.Context, c *client.Client, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := c.CallTool(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{Name: name, Arguments: args},
	})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, content := range res.Content {
		switch tc := content.(type) {
		case mcp.TextContent:
			b.WriteString(tc.Text)
		default:
			raw, _ := json.Marshal(content)
			b.Write(raw)
		}
	}
	return b.String(), res.IsError
}
