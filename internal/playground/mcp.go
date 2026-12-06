package playground

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const mcpReadme = `# Playground

A server on this computer for trying every kind of request the app sends.

- **HTTP**: echo, auth, cookies, status codes, response formats and a users resource
- **Realtime**: SSE, WebSocket, Socket.IO and GraphQL subscriptions
- **gRPC**: the playground.v1.Greeter service, with reflection
- **MQTT**: sensor readings on playground/sensors/#, echo on playground/echo/request
- **MCP**: this server, over Streamable HTTP at /mcp and legacy SSE at /mcp/sse

Everything is kept in memory and starts over with the server.
`

type mcpUser struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

var mcpUsers = []mcpUser{
	{1, "Ada Lovelace", "ada@example.com", "admin"},
	{2, "Grace Hopper", "grace@example.com", "editor"},
	{3, "Linus Torvalds", "linus@example.com", "viewer"},
}

// mcpHandler serves one MCP server over Streamable HTTP at /mcp (stateless,
// so nothing outlives a request) and over the legacy HTTP+SSE transport at
// /mcp/sse, whose session lasts as long as its GET.
func mcpHandler() http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "playground", Title: "Playground", Version: "1.0.0"}, &mcp.ServerOptions{
		Instructions: "Try the tools echo, add, get_user and current_time, the resources playground://readme and playground://users, and the prompt summarize.",
	})
	type echoIn struct {
		Text string `json:"text" jsonschema:"the text to repeat"`
	}
	mcp.AddTool(server, &mcp.Tool{Name: "echo", Title: "Echo", Description: "Returns the text it is given."},
		func(_ context.Context, _ *mcp.CallToolRequest, in echoIn) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: in.Text}}}, nil, nil
		})
	type addIn struct {
		A float64 `json:"a" jsonschema:"the first addend"`
		B float64 `json:"b" jsonschema:"the second addend"`
	}
	type addOut struct {
		Sum float64 `json:"sum" jsonschema:"a + b"`
	}
	mcp.AddTool(server, &mcp.Tool{Name: "add", Title: "Add", Description: "Adds two numbers and returns structured output."},
		func(_ context.Context, _ *mcp.CallToolRequest, in addIn) (*mcp.CallToolResult, addOut, error) {
			return nil, addOut{Sum: in.A + in.B}, nil
		})
	type userIn struct {
		ID int `json:"id" jsonschema:"a user id: 1, 2 or 3"`
	}
	mcp.AddTool(server, &mcp.Tool{Name: "get_user", Title: "Get user", Description: "Looks up a playground user; an unknown id is a tool error."},
		func(_ context.Context, _ *mcp.CallToolRequest, in userIn) (*mcp.CallToolResult, any, error) {
			for _, u := range mcpUsers {
				if u.ID == in.ID {
					data, err := json.Marshal(u)
					if err != nil {
						return nil, nil, err
					}
					return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
				}
			}
			// A handler error becomes a result with isError set, which the
			// model sees, rather than a JSON-RPC error.
			return nil, nil, fmt.Errorf("user %d not found", in.ID)
		})
	mcp.AddTool(server, &mcp.Tool{Name: "current_time", Title: "Current time", Description: "The server's time, RFC 3339 in UTC."},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: time.Now().UTC().Format(time.RFC3339)}}}, nil, nil
		})
	server.AddResource(&mcp.Resource{URI: "playground://readme", Name: "readme", Title: "About the playground", MIMEType: "text/markdown"},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "playground://readme", MIMEType: "text/markdown", Text: mcpReadme}}}, nil
		})
	server.AddResource(&mcp.Resource{URI: "playground://users", Name: "users", Title: "Playground users", MIMEType: "application/json"},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			data, err := json.Marshal(mcpUsers)
			if err != nil {
				return nil, err
			}
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "playground://users", MIMEType: "application/json", Text: string(data)}}}, nil
		})
	server.AddPrompt(&mcp.Prompt{Name: "summarize", Title: "Summarize", Description: "Asks for a short summary of a topic.",
		Arguments: []*mcp.PromptArgument{
			{Name: "topic", Description: "what to summarize", Required: true},
			{Name: "tone", Description: "for example friendly or formal"},
		}},
		func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
			topic := req.Params.Arguments["topic"]
			if topic == "" {
				return nil, fmt.Errorf("the topic argument is required")
			}
			tone := cmp.Or(req.Params.Arguments["tone"], "neutral")
			return &mcp.GetPromptResult{Description: "Summarize " + topic, Messages: []*mcp.PromptMessage{{
				Role:    "user",
				Content: &mcp.TextContent{Text: fmt.Sprintf("Summarize %s in three sentences, in a %s tone.", topic, tone)},
			}}}, nil
		})
	get := func(*http.Request) *mcp.Server { return server }
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(get, &mcp.StreamableHTTPOptions{Stateless: true}))
	mux.Handle("/mcp/sse", mcp.NewSSEHandler(get, nil))
	return mux
}
