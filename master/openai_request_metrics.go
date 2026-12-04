package main

import (
	"ai-cluster/protocol"
	"encoding/json"
	"log"
	"unicode/utf8"
)

func logOpenAIRequestMetrics(
	request *protocol.InferenceRequest,
) {
	if request == nil {
		return
	}

	toolsJSON, _ := json.Marshal(request.Tools)
	messagesJSON, _ := json.Marshal(request.Messages)

	maxDescription := 0
	maxSchema := 0
	totalDescriptions := 0
	totalSchemas := 0
	oversizedDescriptions := 0

	for i, tool := range request.Tools {

		descriptionBytes := len(
			tool.Function.Description,
		)

		schemaBytes := len(
			tool.Function.Parameters,
		)

		totalDescriptions += descriptionBytes
		totalSchemas += schemaBytes

		if descriptionBytes > maxDescription {
			maxDescription = descriptionBytes
		}

		if schemaBytes > maxSchema {
			maxSchema = schemaBytes
		}

		if descriptionBytes >
			protocol.MaxInferenceToolDescriptionBytes {

			oversizedDescriptions++

			log.Printf(
				"OpenAI oversized tool: "+
					"index=%d description_bytes=%d "+
					"schema_bytes=%d valid_utf8=%t",
				i,
				descriptionBytes,
				schemaBytes,
				utf8.ValidString(
					tool.Function.Description,
				),
			)
		}
	}

	log.Printf(
		"OpenAI request metrics: "+
			"messages=%d messages_bytes=%d "+
			"tools=%d tools_bytes=%d "+
			"total_description_bytes=%d "+
			"total_schema_bytes=%d "+
			"max_description_bytes=%d "+
			"max_schema_bytes=%d "+
			"oversized_descriptions=%d "+
			"structured_input_bytes=%d "+
			"context_tokens=%d "+
			"max_tokens=%d stream=%t",
		len(request.Messages),
		len(messagesJSON),
		len(request.Tools),
		len(toolsJSON),
		totalDescriptions,
		totalSchemas,
		maxDescription,
		maxSchema,
		oversizedDescriptions,
		protocol.InferenceInputBytes(request),
		request.ContextTokens,
		request.MaxTokens,
		request.Stream,
	)
}
