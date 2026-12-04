package protocol

import "testing"

func distributedChatTestRequest() *InferenceRequest {

	return &InferenceRequest{
		Messages: []InferenceMessage{
			{
				Role:    "system",
				Content: "You are a coding assistant.",
			},
			{
				Role:    "user",
				Content: "Explain this C++ function.",
			},
		},
		ContextTokens: 4096,
		MaxTokens:     256,
		Temperature:   0.2,
	}
}

func TestDistributedChatNegotiated(t *testing.T) {

	request := distributedChatTestRequest()

	if err := ValidateDistributedChatRequest(
		request, true,
	); err != nil {

		t.Fatal(err)
	}

	if ValidateDistributedChatRequest(
		request, false,
	) == nil {

		t.Fatal("legacy plan accepted chat messages")
	}
}

func TestDistributedChatRejectStreaming(t *testing.T) {

	request := distributedChatTestRequest()

	request.Stream = true

	if ValidateDistributedChatRequest(
		request, true,
	) == nil {

		t.Fatal("unsupported streaming accepted")
	}
}

func TestDistributedChatRejectDeviceOverride(t *testing.T) {

	request := distributedChatTestRequest()

	request.Backend = "CUDA"

	if ValidateDistributedChatRequest(
		request, true,
	) == nil {

		t.Fatal("client device override accepted")
	}
}

func TestDistributedChatLegacyPrompt(t *testing.T) {

	request := distributedChatTestRequest()

	request.Messages = nil
	request.Prompt = "Explain a Vulkan pipeline."

	if err := ValidateDistributedChatRequest(
		request, false,
	); err != nil {

		t.Fatal(err)
	}

	if ValidateDistributedChatRequest(
		request, true,
	) == nil {

		t.Fatal("chat plan accepted a legacy prompt")
	}
}

func TestDistributedChatLimits(t *testing.T) {

	request := distributedChatTestRequest()

	request.ContextTokens = 16384

	if ValidateDistributedChatRequest(
		request, true,
	) == nil {

		t.Fatal("unvalidated context size accepted")
	}

	if ValidateDistributedChatRequest(
		nil, true,
	) == nil {

		t.Fatal("nil request accepted")
	}
}
