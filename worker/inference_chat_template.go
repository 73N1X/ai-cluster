package main

import (
	_ "embed"
)

//go:embed templates/qwen2.5-instruct.jinja
var qwen25InstructChatTemplate string

func inferenceChatTemplate(modelID string) string {

	switch modelID {

	case "qwen2.5-coder-7b-instruct-q4_k_m":
		return qwen25InstructChatTemplate

	default:
		return ""
	}
}
