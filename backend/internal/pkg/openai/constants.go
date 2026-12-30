// Package openai provides helpers and types for OpenAI API integration.
package openai

import _ "embed"

// Model represents an OpenAI model
type Model struct {
	ID          string `json:"id"`
	Object      string `json:"object"`
	Created     int64  `json:"created"`
	OwnedBy     string `json:"owned_by"`
	Type        string `json:"type"`
	DisplayName string `json:"display_name"`
}

// DefaultModels OpenAI models list
var DefaultModels = []Model{
	{ID: "gpt-6.3-astra", Object: "model", Created: 1790000000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6.3-Astra"},
	{ID: "gpt-6.2-astra", Object: "model", Created: 1788000000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6.2-Astra"},
	{ID: "gpt-6.2-sol", Object: "model", Created: 1788000000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6.2-Sol"},
	{ID: "gpt-6.1-terra", Object: "model", Created: 1786000000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6.1-Terra"},
	{ID: "gpt-6.1-sol", Object: "model", Created: 1786000000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6.1-Sol"},
	{ID: "gpt-6-astra", Object: "model", Created: 1784000000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6-Astra"},
	{ID: "gpt-6-sol", Object: "model", Created: 1784000000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6-Sol"},
	{ID: "gpt-6-luna", Object: "model", Created: 1784000000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6-Luna"},
	{ID: "gpt-5.6-luna", Object: "model", Created: 1782000000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5.6-Luna"},
	{ID: "gpt-reserve", Object: "model", Created: 1782000000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-Reserve"},
	{ID: "codex-auto-review", Object: "model", Created: 1782000000, OwnedBy: "openai", Type: "model", DisplayName: "Codex Auto Review"},
}

// DefaultModelIDs returns the default model ID list
func DefaultModelIDs() []string {
	ids := make([]string, len(DefaultModels))
	for i, m := range DefaultModels {
		ids[i] = m.ID
	}
	return ids
}

// DefaultTestModel default model for testing OpenAI accounts
const DefaultTestModel = "gpt-6.3-astra"

// DefaultInstructions default instructions for non-Codex CLI requests
// Content loaded from instructions.txt at compile time
//
//go:embed instructions.txt
var DefaultInstructions string
