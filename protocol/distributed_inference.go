package protocol

import (
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

const DistributedInferenceJobLifetime = 20 * time.Minute

const (
	DistributedRoleCoordinator = "coordinator"
	DistributedRoleParticipant = "participant"
)

type DistributedInferenceDevice struct {
	NodeID     string `json:"node_id"`
	GPUUUID    string `json:"gpu_uuid"`
	ResourceID string `json:"resource_id"`

	TotalBytes    uint64 `json:"total_bytes"`
	FreeBytes     uint64 `json:"free_bytes"`
	RequiredBytes uint64 `json:"required_bytes"`
}

type DistributedInferencePlan struct {
	ChatMessages bool `json:"chat_messages,omitempty"`

	CoordinatorShareBPS uint32 `json:"coordinator_share_bps,omitempty"`

	ParticipantRuntimeID string `json:"participant_runtime_id"`

	RuntimeID string `json:"runtime_id"`

	ModelBytes    uint64 `json:"model_bytes"`
	ContextTokens int    `json:"context_tokens"`

	Coordinator DistributedInferenceDevice `json:"coordinator"`
	Participant DistributedInferenceDevice `json:"participant"`
}

type DistributedInferenceAssignment struct {
	Role  string `json:"role"`
	Token string `json:"token"`

	Plan DistributedInferencePlan `json:"plan"`
}

func validDistributedHex(value string, size int) bool {

	if len(value) != size*2 ||
		value != strings.ToLower(value) {

		return false
	}

	decoded, err := hex.DecodeString(value)

	return err == nil && len(decoded) == size
}

func ValidDistributedInferenceNodeID(value string) bool {
	return validDistributedHex(value, 16)
}

func ValidDistributedInferenceToken(value string) bool {
	return validDistributedHex(value, 32)
}

func DistributedInferenceRequiredBytes(
	modelBytes uint64,
	contextTokens int,
) (uint64, error) {

	const maxBytes uint64 = 16 * 1024 * 1024 * 1024 * 1024

	if modelBytes == 0 ||
		modelBytes > maxBytes ||
		contextTokens <= 0 ||
		contextTokens > 1048576 {

		return 0, fmt.Errorf(
			"invalid distributed memory requirements",
		)
	}

	// Initial implementation: equal layer split.
	modelShare := modelBytes/2 + modelBytes%2

	overhead := uint64(768*1024*1024) +
		uint64(contextTokens)*128*1024

	return modelShare + overhead, nil
}

func ValidateDistributedInferencePlan(
	plan *DistributedInferencePlan,
) error {

	if plan == nil ||
		strings.TrimSpace(plan.ParticipantRuntimeID) == "" ||
		len(plan.ParticipantRuntimeID) > 128 {

		return fmt.Errorf("invalid participant runtime identity")
	}

	if plan == nil ||
		plan.RuntimeID == "" ||
		len(plan.RuntimeID) > 128 {

		return fmt.Errorf(
			"invalid distributed inference plan",
		)
	}

	localRequired, remoteRequired, err :=
		DistributedSplitRequirements(
			plan.ModelBytes,
			plan.ContextTokens,
			plan.CoordinatorShareBPS,
		)

	if err != nil {
		return err
	}

	if plan.Coordinator.NodeID ==
		plan.Participant.NodeID ||
		strings.EqualFold(
			plan.Coordinator.GPUUUID,
			plan.Participant.GPUUUID,
		) {

		return fmt.Errorf(
			"distributed inference requires distinct devices",
		)
	}

	requirements := [2]uint64{
		localRequired, remoteRequired,
	}

	for index, device := range []DistributedInferenceDevice{
		plan.Coordinator,
		plan.Participant,
	} {

		if !ValidDistributedInferenceNodeID(device.NodeID) ||
			!ValidInferenceShardGPUUUID(device.GPUUUID) ||
			!ValidGPUResourceID(device.ResourceID) ||
			device.TotalBytes == 0 ||
			device.TotalBytes > 16*1024*1024*1024*1024 ||
			device.FreeBytes > device.TotalBytes ||
			device.RequiredBytes != requirements[index] ||
			device.FreeBytes < requirements[index] {

			return fmt.Errorf(
				"invalid distributed GPU allocation",
			)
		}
	}

	return nil
}

func RuntimeSupportsDistributedRPC(
	distribution *RuntimeDistribution,
) bool {

	if distribution == nil ||
		distribution.Engine != "llama.cpp" ||
		distribution.Backend != "CUDA" ||
		distribution.OS != "windows" ||
		distribution.Arch != "amd64" {

		return false
	}

	required := map[string]int{
		"ggml-rpc-server.exe": 0,
		"ggml-rpc.dll":        0,
	}

	for _, p := range distribution.Packages {

		for _, file := range p.Files {

			if _, exists := required[file.Path]; exists {

				if file.Size <= 0 {
					return false
				}

				required[file.Path]++
			}
		}
	}

	for _, count := range required {

		if count != 1 {
			return false
		}
	}

	return true
}

func DistributedRPCRuntimesCompatible(
	coordinator, participant *RuntimeDistribution,
) bool {

	return RuntimeSupportsDistributedRPC(coordinator) &&
		RuntimeSupportsDistributedRPC(participant) &&
		coordinator.Engine == participant.Engine &&
		coordinator.Version == participant.Version &&
		coordinator.OS == participant.OS &&
		coordinator.Arch == participant.Arch &&
		coordinator.Backend == participant.Backend
}
