package dynamic_discovery

import (
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

const gateway = "http://127.0.0.1:8080"

var httpClient = &http.Client{Timeout: 3 * time.Second}

type modelGroup struct {
	ModelGroup                string   `json:"model_group"`
	MaxInputTokens            float64  `json:"max_input_tokens"`
	MaxOutputTokens           float64  `json:"max_output_tokens"`
	SupportsReasoning         bool     `json:"supports_reasoning"`
	SupportedReasoningEfforts []string `json:"supported_reasoning_efforts"`
	SupportsVision            bool     `json:"supports_vision"`
	InputCostPerToken         float64  `json:"input_cost_per_token"`
	OutputCostPerToken        float64  `json:"output_cost_per_token"`
}

func checkRoute(path string) bool {
	res, err := httpClient.Get(gateway + path)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode >= 200 && res.StatusCode < 300
}

// thinkingLevelMap maps the gateway's per-model supported reasoning efforts
// onto PiG thinking levels: nil hides a level, xhigh/max are opt-in (only set
// when advertised). An empty list yields nil, so the model keeps the default
// level set.
func thinkingLevelMap(efforts []string) map[string]any {
	if len(efforts) == 0 {
		return nil
	}
	m := make(map[string]any, 6)
	for _, level := range []string{"minimal", "low", "medium", "high"} {
		if slices.Contains(efforts, level) {
			m[level] = level
		} else {
			m[level] = nil
		}
	}
	for _, level := range []string{"xhigh", "max"} {
		if slices.Contains(efforts, level) {
			m[level] = level
		}
	}
	return m
}

// fetchLiteLLMModels is both the initial catalog fetch and the provider's
// refreshModels callback. A failure yields an empty catalog, as the
// TypeScript original did (a failed probe or parse never blocked startup).
func fetchLiteLLMModels(_ sdk.RefreshModelsContext) ([]map[string]any, error) {
	res, err := httpClient.Get(gateway + "/litellm/model_group/info")
	if err != nil {
		return nil, nil
	}
	defer res.Body.Close()

	var payload struct {
		Data []modelGroup `json:"data"`
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, nil
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		return nil, nil
	}

	models := make([]map[string]any, 0, len(payload.Data))
	for _, g := range payload.Data {
		input := []string{"text"}
		if g.SupportsVision {
			input = []string{"text", "image"}
		}
		contextWindow := int(g.MaxInputTokens)
		if contextWindow == 0 {
			contextWindow = 128_000
		}
		maxTokens := int(g.MaxOutputTokens)
		if maxTokens == 0 {
			maxTokens = 16_384
		}
		entry := map[string]any{
			"type":          "chat",
			"id":            g.ModelGroup,
			"name":          g.ModelGroup,
			"contextWindow": contextWindow,
			"maxTokens":     maxTokens,
			"reasoning":     g.SupportsReasoning,
			"input":         input,
			"cost": map[string]any{
				"input":      g.InputCostPerToken * 1e6,
				"output":     g.OutputCostPerToken * 1e6,
				"cacheRead":  0,
				"cacheWrite": 0,
			},
		}
		if tm := thinkingLevelMap(g.SupportedReasoningEfforts); tm != nil {
			entry["thinkingLevelMap"] = tm
		}
		models = append(models, entry)
	}
	return models, nil
}

func Extension() *sdk.Extension {
	e := sdk.New("dynamic-discovery")

	enabled := map[string]bool{}
	for _, p := range strings.Fields(os.Getenv("SARDINE_PROVIDERS")) {
		enabled[p] = true
	}

	var wg sync.WaitGroup
	type probe struct {
		ok bool
	}
	results := make([]probe, 3)
	routes := []string{
		"/litellm/model_group/info",
		"/openai/v1/models",
		"/openrouter/v1/auth/key",
	}
	want := []bool{
		enabled["litellm"],
		enabled["openai"],
		enabled["openrouter"],
	}
	for i := range routes {
		if !want[i] {
			continue
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i].ok = checkRoute(routes[i])
		}(i)
	}
	wg.Wait()
	hasLiteLLM, hasOpenAI, hasOpenRouter := results[0].ok, results[1].ok, results[2].ok

	if hasLiteLLM {
		models, _ := fetchLiteLLMModels(sdk.RefreshModelsContext{})
		e.RegisterProvider("litellm", sdk.ProviderConfig{
			"name":          "LiteLLM",
			"baseUrl":       gateway + "/litellm/v1",
			"apiKey":        "placeholder",
			"api":           "openai-completions",
			"models":        models,
			"refreshModels": sdk.ProviderRefreshModelsFunc(fetchLiteLLMModels),
		})
		_ = e.RegisterMcpServer("litellm", sdk.McpServerConfig{
			Type: "http",
			URL:  gateway + "/litellm/mcp",
		})
	}

	if hasOpenAI {
		e.RegisterProvider("openai", sdk.ProviderConfig{
			"baseUrl": gateway + "/openai/v1",
			"apiKey":  "placeholder",
		})
	}

	if hasOpenRouter {
		e.RegisterProvider("openrouter", sdk.ProviderConfig{
			"baseUrl": gateway + "/openrouter/v1",
			"apiKey":  "placeholder",
		})
	}

	return e
}
