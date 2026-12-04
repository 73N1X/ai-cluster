package protocol

import "regexp"

var inferenceGPUUUIDPattern = regexp.MustCompile(
	`(?i)^GPU-[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`,
)

func ValidInferenceGPUUUID(value string) bool {
	return inferenceGPUUUIDPattern.MatchString(value)
}
