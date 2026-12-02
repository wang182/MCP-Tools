package main

import (
	"fmt"
	"net/http"
	"os"

	"github.com/mark3labs/mcp-go/server"
	"github.com/wang182/MCP-Tools/internal/clothing"
)

func main() {
	s := newServer()
	if len(os.Args) > 1 && os.Args[1] == "http" {
		addr := ":8080"
		if len(os.Args) > 2 {
			addr = os.Args[2]
		}
		if err := serveHTTP(s, addr); err != nil {
			fmt.Fprintf(os.Stderr, "mcp http: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if err := server.ServeStdio(s); err != nil {
		fmt.Fprintf(os.Stderr, "mcp stdio: %v\n", err)
		os.Exit(1)
	}
}

func newServer() *server.MCPServer {
	s := server.NewMCPServer(
		"mcp-tools",
		"0.2.0",
		server.WithToolCapabilities(false),
		server.WithRecovery(),
		server.WithInstructions(
			"统一 MCP 入口。当前工具是衣服尺码：parse_size_chart 把尺码表文本收成 JSON；recommend_size 做放量匹配。"+
				"服务不保存身体档案。每次 recommend_size 都要传入 gender、height_cm、weight_kg，有实测的胸围、腰围、臀围、肩宽、大腿围、腿长一并传入，没传的会估算并在 completeness 里标明。"+
				"用自然语言解释主推码、备选码和被否决的原因，数字只用来自返回结果。",
		),
	)
	clothing.Register(s)
	return s
}

func serveHTTP(s *server.MCPServer, addr string) error {
	h := server.NewStreamableHTTPServer(s, server.WithStateLess(true))
	mux := http.NewServeMux()
	mux.Handle("/mcp", withAuth(os.Getenv("MCP_AUTH_TOKEN"), h))
	fmt.Fprintf(os.Stderr, "mcp-tools listening on %s/mcp\n", addr)
	return http.ListenAndServe(addr, mux)
}

func withAuth(token string, next http.Handler) http.Handler {
	if token == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
