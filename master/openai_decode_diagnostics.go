package main

import (
	"encoding/json"
	"errors"
	"log"
	"regexp"
)

var openAIUnknownFieldPattern = regexp.MustCompile(
	`^json: unknown field "([a-zA-Z0-9_.-]{1,64})"$`,
)

var openAIFieldPattern = regexp.MustCompile(
	`^[a-zA-Z0-9_.-]{1,128}$`,
)

func logOpenAIDecodeError(err error) {
	if match := openAIUnknownFieldPattern.FindStringSubmatch(
		err.Error(),
	); len(match) == 2 {
		log.Printf(
			"OpenAI request rejected: unknown_field=%s",
			match[1],
		)
		return
	}

	var typeErr *json.UnmarshalTypeError

	if errors.As(err, &typeErr) {
		field := typeErr.Field

		if !openAIFieldPattern.MatchString(field) {
			field = "unknown"
		}

		log.Printf(
			"OpenAI request rejected: type_mismatch field=%s expected=%s",
			field,
			typeErr.Type.String(),
		)
		return
	}

	log.Printf(
		"OpenAI request rejected: decoder_error_type=%T",
		err,
	)
}
