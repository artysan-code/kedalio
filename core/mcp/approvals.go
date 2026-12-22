package mcp

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/protocol"
)

// clientsApproveGone is what a call to clients_approve gets, for the minor version that took the tool out (ADR 0014):
// a client with an older skill learns what to do instead of «unknown tool». Nothing is left to approve, and a live code
// handed to a model could be sent out by an injected instruction.
const clientsApproveGone = "Since 1.14 the server gives the code: clients_approve is gone and nothing was approved. If someone " +
	"sent the user a code, they are trying to get in. To connect an app, the user opens its sign-in page, runs " +
	"`kedalio-core pair` on the server and types the code there; never ask for the code."

// retired answers the calls to tools that were taken out, which are in no list.
func retired(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		if call, ok := req.(*sdk.CallToolRequest); ok && call.Params.Name == protocol.ToolClientsApprove {
			return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: clientsApproveGone}}}, nil
		}
		return next(ctx, method, req)
	}
}
