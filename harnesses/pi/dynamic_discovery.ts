import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

const GATEWAY = "http://127.0.0.1:8080";

async function checkRoute(path: string): Promise<boolean> {
  try {
    const res = await fetch(`${GATEWAY}${path}`, {
      signal: AbortSignal.timeout(3000),
    });
    return res.ok;
  } catch {
    return false;
  }
}

// Map the gateway's per-model supported reasoning efforts onto pi thinking
// levels: null hides a level, xhigh/max are opt-in (only set when advertised).
function thinkingLevelMap(efforts: string[]): Record<string, string | null> | undefined {
  if (!efforts?.length) return undefined;
  const map: Record<string, string | null> = {};
  for (const level of ["minimal", "low", "medium", "high"]) {
    map[level] = efforts.includes(level) ? level : null;
  }
  for (const level of ["xhigh", "max"]) {
    if (efforts.includes(level)) map[level] = level;
  }
  return map;
}

async function fetchLiteLLMModels() {
  try {
    const res = await fetch(`${GATEWAY}/litellm/model_group/info`, {
      signal: AbortSignal.timeout(5000),
    });
    const { data = [] } = res.ok ? await res.json() : {};
    return data.map((g: any) => ({
      type: "chat" as const,
      id: g.model_group,
      name: g.model_group,
      contextWindow: g.max_input_tokens || 128_000,
      maxTokens: g.max_output_tokens || 16_384,
      reasoning: Boolean(g.supports_reasoning),
      thinkingLevelMap: thinkingLevelMap(g.supported_reasoning_efforts ?? []),
      input: g.supports_vision ? ["text", "image"] : ["text"],
      cost: {
        input: (g.input_cost_per_token || 0) * 1e6,
        output: (g.output_cost_per_token || 0) * 1e6,
        cacheRead: 0,
        cacheWrite: 0,
      },
    }));
  } catch {
    return [];
  }
}

export default async function (pi: ExtensionAPI) {
  const enabled = new Set(
    (process.env.SARDINE_PROVIDERS ?? "").split(/\s+/).filter(Boolean),
  );
  const [hasLiteLLM, hasOpenAI, hasOpenRouter] = await Promise.all([
    enabled.has("litellm") && checkRoute("/litellm/model_group/info"),
    enabled.has("openai") && checkRoute("/openai/v1/models"),
    enabled.has("openrouter") && checkRoute("/openrouter/v1/auth/key"),
  ]);

  if (hasLiteLLM) {
    process.env.LITELLM_API_KEY = "placeholder";
    const models = await fetchLiteLLMModels();
    pi.registerProvider("litellm", {
      name: "LiteLLM",
      baseUrl: `${GATEWAY}/litellm/v1`,
      apiKey: "placeholder",
      api: "openai-completions",
      models,
      refreshModels: fetchLiteLLMModels,
    });
    pi.registerMcpServer("litellm", { url: `${GATEWAY}/litellm/mcp` });
  } else {
    delete process.env.LITELLM_API_KEY;
    pi.unregisterProvider("litellm");
  }

  if (hasOpenAI) {
    process.env.OPENAI_API_KEY = "placeholder";
    pi.registerProvider("openai", {
      baseUrl: `${GATEWAY}/openai/v1`,
      apiKey: "placeholder",
    });
  } else {
    delete process.env.OPENAI_API_KEY;
    pi.unregisterProvider("openai");
  }

  if (hasOpenRouter) {
    process.env.OPENROUTER_API_KEY = "placeholder";
    pi.registerProvider("openrouter", {
      baseUrl: `${GATEWAY}/openrouter/v1`,
      apiKey: "placeholder",
    });
  } else {
    delete process.env.OPENROUTER_API_KEY;
    pi.unregisterProvider("openrouter");
  }
}
