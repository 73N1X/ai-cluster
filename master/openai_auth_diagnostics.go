package main

import (
	"log"
	"net/http"
	"strings"
)

func logOpenAIAuthRejection(r *http.Request) {

	if !strings.HasPrefix(
		r.UserAgent(), "Kilo-Code/",
	) {
		return
	}

	values := r.Header.Values("Authorization")
	authorization := r.Header.Get("Authorization")

	exactBearer := strings.HasPrefix(
		authorization, "Bearer ",
	)

	caseInsensitiveBearer := strings.HasPrefix(
		strings.ToLower(authorization), "bearer ",
	)

	token := ""

	if caseInsensitiveBearer {
		token = authorization[len("Bearer "):]
	}

	trimmed := strings.TrimSpace(token)

	log.Printf(
		"OpenAI auth rejected: "+
			"header_present=%t "+
			"header_count=%d "+
			"header_bytes=%d "+
			"bearer_exact=%t "+
			"bearer_case_insensitive=%t "+
			"token_bytes=%d "+
			"expected_prefix=%t "+
			"extra_whitespace=%t "+
			"contains_comma=%t "+
			"nested_bearer=%t "+
			"trimmed_token_authorized=%t",
		len(values) > 0,
		len(values),
		len(authorization),
		exactBearer,
		caseInsensitiveBearer,
		len(token),
		strings.HasPrefix(token, "sk-cluster-"),
		token != trimmed,
		strings.Contains(authorization, ","),
		strings.HasPrefix(
			strings.ToLower(token), "bearer ",
		),
		trimmed != "" && openAIKeyAuthorized(trimmed),
	)
}
