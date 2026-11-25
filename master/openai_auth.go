package main

import (
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"os"
	"strings"
)

const openAIKeyPrefix = "sk-cluster-"

func openAIEnabled() bool {
	return os.Getenv("CLUSTER_OPENAI_API") == "1"
}

func openAIError(
	w http.ResponseWriter,
	status int,
	message, errorType, code string,
) {
	w.Header().Set("Cache-Control", "no-store")

	respond(w, status, map[string]any{
		"error": map[string]any{
			"message": message,
			"type":    errorType,
			"param":   nil,
			"code":    code,
		},
	})
}

func validOpenAIKey(key string) bool {
	if !strings.HasPrefix(key, openAIKeyPrefix) {
		return false
	}

	raw := strings.TrimPrefix(key, openAIKeyPrefix)

	if len(raw) != 64 {
		return false
	}

	_, err := hex.DecodeString(raw)
	return err == nil
}

func openAIKeyAuthorized(key string) bool {
	if !validOpenAIKey(key) {
		return false
	}

	candidate := hashSecret(key)

	configured := strings.Split(
		os.Getenv("CLUSTER_OPENAI_KEY_HASHES"), ",",
	)

	matched := 0

	for _, hash := range configured {
		hash = strings.TrimSpace(hash)

		if len(hash) != 64 {
			continue
		}

		if _, err := hex.DecodeString(hash); err != nil {
			continue
		}

		matched |= subtle.ConstantTimeCompare(
			[]byte(candidate),
			[]byte(strings.ToLower(hash)),
		)
	}

	return matched == 1
}

func openAIAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")

		if !openAIEnabled() {
			openAIError(
				w, 404,
				"API unavailable",
				"invalid_request_error",
				"api_unavailable",
			)
			return
		}

		authorization := r.Header.Get("Authorization")

		if !strings.HasPrefix(authorization, "Bearer ") ||
			!openAIKeyAuthorized(
				strings.TrimPrefix(authorization, "Bearer "),
			) {

			logOpenAIAuthRejection(r)

			openAIError(
				w, 401,
				"Invalid API key",
				"invalid_request_error",
				"invalid_api_key",
			)
			return
		}

		next(w, r)
	}
}
