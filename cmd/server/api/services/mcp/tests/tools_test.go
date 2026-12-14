package mcpapi_test

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/app/domain/mcpapp"
	"github.com/ardanlabs/kronk/cmd/server/foundation/logger"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSearchOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	app := mcpapp.Start(ctx, mcpapp.Config{
		Log:      logger.New(io.Discard, logger.LevelInfo, "TEST", nil),
		Listener: listener,
	})
	defer app.Shutdown(ctx)

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             "http://" + listener.Addr().String() + "/mcp",
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) != 1 || list.Tools[0].Name != "web_search" {
		t.Fatalf("got %d tools, want only web_search", len(list.Tools))
	}

	// Exercise the search handler without making a paid Brave request.
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "web_search", Arguments: map[string]string{"query": ""}})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError || len(result.Content) != 1 || result.Content[0].(*mcp.TextContent).Text != "error: query parameter is required" {
		t.Errorf("got %+v, want empty query error", result)
	}
}
