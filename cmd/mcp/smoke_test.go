package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func TestStdioSmoke(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "mcp-tools")
	build := exec.Command("go", "build", "-o", bin, "./cmd/mcp")
	build.Dir = filepath.Join("..", "..")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	c, err := client.NewStdioMCPClient(bin, nil)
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
	if len(tools.Tools) != 2 {
		t.Fatalf("want parse + recommend, got %d tools", len(tools.Tools))
	}

	rec, isErr := callTool(t, ctx, c, "recommend_size", map[string]any{
		"gender": "male", "height_cm": 172, "weight_kg": 70, "thigh_cm": 58,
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
		BodyUsed map[string]any `json:"body_used"`
		Warnings []string       `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(rec), &got); err != nil {
		t.Fatalf("json: %v\n%s", err, rec)
	}
	if !got.Suitable || got.Pick.Size == "" {
		t.Fatalf("expected a pick: %s", rec)
	}
	if got.BodyUsed["chest_cm_estimated"] != true {
		t.Fatalf("omitted chest should be marked estimated: %v", got.BodyUsed)
	}
	if got.BodyUsed["thigh_cm_estimated"] == true {
		t.Fatalf("passed thigh should not be estimated: %v", got.BodyUsed)
	}
	for _, w := range got.Warnings {
		if strings.Contains(w, "建议体重") {
			t.Fatalf("70kg should not warn: %s", w)
		}
	}
	t.Logf("pick=%s", got.Pick.Size)
}

func TestHTTPAuthAndRecommend(t *testing.T) {
	h := server.NewStreamableHTTPServer(newServer(), server.WithStateLess(true))
	ts := httptest.NewServer(withAuth("secret", h))
	defer ts.Close()

	res, err := http.Get(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status=%d", res.StatusCode)
	}

	c, err := client.NewStreamableHttpClient(ts.URL, transport.WithHTTPHeaders(map[string]string{
		"Authorization": "Bearer secret",
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Initialize(ctx, mcp.InitializeRequest{
		Params: mcp.InitializeParams{
			ProtocolVersion: mcp.LATEST_PROTOCOL_VERSION,
			ClientInfo:      mcp.Implementation{Name: "http", Version: "0"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	body, isErr := callTool(t, ctx, c, "recommend_size", map[string]any{
		"gender": "male", "height_cm": 172, "weight_kg": 70,
		"waist_cm": 82, "thigh_cm": 58, "leg_length_cm": 105,
		"category":   "pants",
		"chart_json": `{"sizes":[{"size":"32","waist":"86","thigh":"64","inseam":"78"}]}`,
	})
	if isErr {
		t.Fatalf("pants: %s", body)
	}
	if !strings.Contains(body, `"size": "32"`) || !strings.Contains(body, `"suitable": true`) {
		t.Fatalf("pants recommend: %s", body)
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
