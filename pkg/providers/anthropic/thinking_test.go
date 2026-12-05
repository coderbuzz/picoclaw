package anthropicprovider

import (
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
)

func TestApplyThinkingConfig_LevelsMapToAdaptiveEffort(t *testing.T) {
	tests := map[string]anthropic.OutputConfigEffort{
		"low":      anthropic.OutputConfigEffortLow,
		"medium":   anthropic.OutputConfigEffortMedium,
		"high":     anthropic.OutputConfigEffortHigh,
		"xhigh":    anthropic.OutputConfigEffortXhigh,
		"adaptive": anthropic.OutputConfigEffortHigh,
	}
	for level, want := range tests {
		t.Run(level, func(t *testing.T) {
			params := anthropic.MessageNewParams{MaxTokens: 8192, Temperature: anthropic.Float(0.7)}
			applyThinkingConfig(&params, level)

			if params.Thinking.OfAdaptive == nil {
				t.Fatal("expected adaptive thinking")
			}
			// Current models reject the budget_tokens form outright.
			if params.Thinking.OfEnabled != nil {
				t.Error("budget_tokens thinking must not be sent")
			}
			if params.OutputConfig.Effort != want {
				t.Errorf("effort = %q, want %q", params.OutputConfig.Effort, want)
			}
			if params.Temperature.Valid() {
				t.Error("temperature should be cleared when thinking is enabled")
			}
		})
	}
}

func TestApplyThinkingConfig_UnknownLevelIsNoop(t *testing.T) {
	for _, level := range []string{"", "off", "unknown"} {
		params := anthropic.MessageNewParams{MaxTokens: 8192, Temperature: anthropic.Float(0.7)}
		applyThinkingConfig(&params, level)

		if params.Thinking.OfAdaptive != nil || params.Thinking.OfEnabled != nil {
			t.Errorf("level %q: thinking should not be set", level)
		}
		if params.OutputConfig.Effort != "" {
			t.Errorf("level %q: effort should not be set", level)
		}
		if !params.Temperature.Valid() {
			t.Errorf("level %q: temperature should be preserved", level)
		}
	}
}
