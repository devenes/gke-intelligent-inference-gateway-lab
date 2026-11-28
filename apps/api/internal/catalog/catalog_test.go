package catalog

import (
	"errors"
	"testing"
)

func TestResolveRequestAllowlistAndTaskMapping(t *testing.T) {
	tests := []struct {
		name      string
		taskID    string
		model     string
		prompt    string
		maxTokens int
		allowRaw  bool
		wantModel string
		wantLoRA  bool
		wantErr   error
	}{
		{
			name:      "task news_summarization maps to xsum-lora",
			taskID:    TaskNewsSummarization,
			prompt:    "Summarize this news report.",
			maxTokens: 64,
			wantModel: AdapterXSumID,
			wantLoRA:  true,
		},
		{
			name:      "task receipt_extraction maps to receipt-extractor",
			taskID:    TaskReceiptExtraction,
			prompt:    "Extract receipt fields.",
			maxTokens: 96,
			wantModel: AdapterReceiptID,
			wantLoRA:  true,
		},
		{
			name:      "task general_chat maps to Qwen/Qwen2.5-0.5B-Instruct",
			taskID:    TaskGeneralChat,
			prompt:    "Explain GKE Inference Gateway.",
			maxTokens: 64,
			wantModel: BaseModelID,
			wantLoRA:  false,
		},
		{
			name:      "explicit model receipt-extractor allowed",
			model:     AdapterReceiptID,
			prompt:    "Store XYZ Total $10.00",
			maxTokens: 64,
			wantModel: AdapterReceiptID,
			wantLoRA:  true,
		},
		{
			name:      "unknown adapter rejected by allowlist",
			model:     "rogue-unapproved-lora",
			prompt:    "Test prompt",
			maxTokens: 64,
			wantErr:   ErrUnknownAdapter,
		},
		{
			name:      "unknown adapter allowed only when gateway test flag enabled",
			model:     "rogue-unapproved-lora",
			prompt:    "Test prompt",
			maxTokens: 64,
			allowRaw:  true,
			wantModel: "rogue-unapproved-lora",
			wantLoRA:  true,
		},
		{
			name:      "unknown task rejected",
			taskID:    "nonexistent_task",
			prompt:    "Test prompt",
			maxTokens: 64,
			wantErr:   ErrUnknownTask,
		},
		{
			name:      "empty prompt rejected",
			taskID:    TaskGeneralChat,
			prompt:    "   ",
			maxTokens: 64,
			wantErr:   ErrEmptyPrompt,
		},
		{
			name:      "excessive max_tokens rejected",
			taskID:    TaskGeneralChat,
			prompt:    "Valid prompt",
			maxTokens: 2048,
			wantErr:   ErrInvalidTokens,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveRequest(tc.taskID, tc.model, tc.prompt, tc.maxTokens, tc.allowRaw)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("expected error %v, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.RequestedModel != tc.wantModel {
				t.Errorf("got model %q, want %q", got.RequestedModel, tc.wantModel)
			}
			if got.IsLoRAAdapter != tc.wantLoRA {
				t.Errorf("got IsLoRAAdapter=%v, want %v", got.IsLoRAAdapter, tc.wantLoRA)
			}
		})
	}
}

func TestRedactPromptHash(t *testing.T) {
	h1, n1 := RedactPromptHash("sensitive prompt")
	h2, n2 := RedactPromptHash("sensitive prompt")
	if h1 == "" || h1 != h2 || n1 != 16 || n2 != 16 {
		t.Fatalf("unexpected hash/len: %s (%d)", h1, n1)
	}
}
