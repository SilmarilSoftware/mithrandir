package ai

import "github.com/firebase/genkit/go/core"

// InputSchema returns the JSON schema of a tool's input type, the one the
// providers send a model, for a caller that serves the same tools
// elsewhere. input is a zero value of the type.
func InputSchema(input any) map[string]any { return core.InferSchemaMap(input) }
