package main

import (
	"net/http"
	"strings"
	"sync"
)

const (
	maxOpenAIConcurrentRequests = 128
	maxOpenAIConcurrentPerKey   = 8
)

var openAIConcurrency = struct {
	sync.Mutex
	total int
	keys  map[string]int
}{
	keys: make(map[string]int),
}

func acquireOpenAIRequest(
	keyHash string,
) (func(), bool) {

	openAIConcurrency.Lock()
	defer openAIConcurrency.Unlock()

	if openAIConcurrency.total >= maxOpenAIConcurrentRequests ||
		openAIConcurrency.keys[keyHash] >= maxOpenAIConcurrentPerKey {

		return nil, false
	}

	openAIConcurrency.total++
	openAIConcurrency.keys[keyHash]++

	var once sync.Once

	release := func() {
		once.Do(func() {
			openAIConcurrency.Lock()
			defer openAIConcurrency.Unlock()

			openAIConcurrency.total--
			openAIConcurrency.keys[keyHash]--

			if openAIConcurrency.keys[keyHash] == 0 {
				delete(openAIConcurrency.keys, keyHash)
			}
		})
	}

	return release, true
}

func openAIConcurrencyGuard(
	next http.HandlerFunc,
) http.HandlerFunc {

	return func(w http.ResponseWriter, r *http.Request) {

		keyHash := hashSecret(
			strings.TrimPrefix(
				r.Header.Get("Authorization"),
				"Bearer ",
			),
		)

		release, acquired := acquireOpenAIRequest(keyHash)

		if !acquired {
			w.Header().Set("Retry-After", "5")

			openAIError(w, 429,
				"Concurrent request limit exceeded",
				"rate_limit_error",
				"concurrency_limit",
			)

			return
		}

		defer release()

		next(w, r)
	}
}
