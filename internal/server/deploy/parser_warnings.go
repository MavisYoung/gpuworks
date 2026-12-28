package deploy

import (
	"strings"

	"gpuworks.ai/gpuworks/internal/server/messages"
)

// ParserWarnings checks the effective launch. A custom plugin may supply a
// missing parser, so these diagnostics leave deployment available.
func ParserWarnings(engine, image string, quick LaunchConfig, templateArgs []string, userReasoning bool) []messages.Warning {
	if engine != EngineVLLM {
		return nil
	}
	var out []messages.Warning
	if (quick.ToolCallParser == "qwen4" || quick.ReasoningParser == "qwen4") && missingQwen4Parsers(image) {
		out = append(out, messages.NewWarning(messages.WarningImageParserUnsupported, map[string]any{"image": image, "parser": "qwen4"}))
	}
	if userReasoning && quick.ReasoningParser == "qwen3" {
		if parser, _ := lastFlagValue(templateArgs, "--reasoning-parser"); parser != "qwen3" {
			out = append(out, messages.NewWarning(messages.WarningReasoningParserTokensUnverified, map[string]any{"parser": quick.ReasoningParser}))
		}
	}
	return out
}

// Both the tool and reasoning registries were checked in these releases.
// An explicit content pin takes precedence over the tag.
func missingQwen4Parsers(image string) bool {
	ref, digest, pinned := strings.Cut(strings.TrimSpace(image), "@")
	if pinned {
		return digest == "sha256:3373f128fe0c52ef43e2056942636cd6ba40756d873d8fbff1205cc5403fa857" ||
			digest == "sha256:2bc6605febd23ee04e059289f098f85346c403fb43c674df16279ed1aeb7d9ff"
	}
	repo, tag, _ := strings.Cut(ref, ":")
	if tag != "cuda13.0-vllm0.34.0-r1" && tag != "cuda13.2-vllm0.35.0-r1" {
		return false
	}
	const runner = "gpuworks/gpuworks-runner"
	switch repo {
	case runner, "docker.io/" + runner, "quay.io/" + runner, "registry.zstack.ai/" + runner, "swr.cn-southwest-2.myhuaweicloud.com/" + runner:
		return true
	default:
		return false
	}
}
