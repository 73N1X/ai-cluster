package protocol

import (
	"strings"
	"testing"
)

func elasticPolicyFixture(
	id string,
	toolkit int,
	backendHash string,
) RuntimeDistribution {

	names := []string{
		"llama-server.exe",
		"llama-cli.exe",
		"llama.dll",
		"ggml-rpc-server.exe",
		"ggml-rpc.dll",
		"ggml-base.dll",
		"ggml.dll",
	}

	files := make([]RuntimeFile, 0, len(names)+1)

	for _, name := range names {

		files = append(files, RuntimeFile{
			Path:   name,
			Size:   1024,
			SHA256: strings.Repeat("a", 64),
		})
	}

	files = append(files, RuntimeFile{
		Path:   "ggml-cuda.dll",
		Size:   2048,
		SHA256: strings.Repeat(backendHash, 64),
	})

	return RuntimeDistribution{
		ID:          id,
		Engine:      "llama.cpp",
		Version:     "b12674",
		OS:          "windows",
		Arch:        "amd64",
		Backend:     "CUDA",
		CUDAToolkit: toolkit,
		Executables: map[string]string{
			"server": "llama-server.exe",
			"cli":    "llama-cli.exe",
		},
		Packages: []RuntimePackage{
			{
				Filename: id + ".zip",
				Files:    files,
			},
		},
	}
}

func elasticPolicyApprovals(
	t *testing.T,
	distributions ...RuntimeDistribution,
) map[string]string {

	t.Helper()

	approved := make(map[string]string)

	for i := range distributions {

		d := &distributions[i]

		fingerprint, err :=
			ElasticRuntimeDistributionFingerprint(d)

		if err != nil {
			t.Fatal(err)
		}

		approved[d.ID] = fingerprint
	}

	return approved
}

func elasticPolicyTestPlan(
	ids ...string,
) *ElasticComputePlan {

	plan := &ElasticComputePlan{}

	for _, id := range ids {

		plan.Allocations = append(
			plan.Allocations,
			ElasticGPUAllocation{
				RuntimeID: id,
				Backend:   "CUDA",
			},
		)
	}

	return plan
}

func TestElasticRuntimePolicyMixedToolkit(
	t *testing.T,
) {

	a := elasticPolicyFixture("cuda-a", 12040, "b")
	b := elasticPolicyFixture("cuda-b", 13050, "c")

	catalog := []RuntimeDistribution{a, b}

	approved := elasticPolicyApprovals(t, a, b)

	if approved[a.ID] == approved[b.ID] {
		t.Fatal("different distributions share fingerprint")
	}

	policy, err := NewElasticRuntimePolicy(
		catalog, approved,
	)

	if err != nil {
		t.Fatal(err)
	}

	for i := range catalog {

		if err := policy.VerifyDistribution(
			&catalog[i],
		); err != nil {
			t.Fatal(err)
		}
	}

	if err := policy.ValidatePlan(
		elasticPolicyTestPlan(a.ID, b.ID, a.ID, b.ID),
	); err != nil {
		t.Fatal(err)
	}
}

func TestElasticRuntimePolicyRejectCoreMismatch(
	t *testing.T,
) {

	a := elasticPolicyFixture("cuda-a", 12040, "b")
	b := elasticPolicyFixture("cuda-b", 13050, "c")

	// Change the RPC DLL while retaining the same version.
	b.Packages[0].Files[4].SHA256 =
		strings.Repeat("d", 64)

	policy, err := NewElasticRuntimePolicy(
		[]RuntimeDistribution{a, b},
		elasticPolicyApprovals(t, a, b),
	)

	if err != nil {
		t.Fatal(err)
	}

	if err := policy.ValidatePlan(
		elasticPolicyTestPlan(a.ID, b.ID),
	); err == nil {

		t.Fatal("incompatible RPC binaries accepted")
	}
}

func TestElasticRuntimePolicyDenyByDefault(
	t *testing.T,
) {

	a := elasticPolicyFixture("cuda-a", 12040, "b")

	policy, err := NewElasticRuntimePolicy(
		[]RuntimeDistribution{a}, nil,
	)

	if err != nil {
		t.Fatal(err)
	}

	if policy.VerifyDistribution(&a) == nil ||
		policy.ValidatePlan(elasticPolicyTestPlan(a.ID)) == nil {

		t.Fatal("empty policy authorized execution")
	}

	var absent *ElasticRuntimePolicy

	if absent.VerifyDistribution(&a) == nil ||
		absent.ValidatePlan(elasticPolicyTestPlan(a.ID)) == nil {

		t.Fatal("nil policy authorized execution")
	}
}

func TestElasticRuntimePolicyRejectChangedDistribution(
	t *testing.T,
) {

	a := elasticPolicyFixture("cuda-a", 12040, "b")

	approved := elasticPolicyApprovals(t, a)

	policy, err := NewElasticRuntimePolicy(
		[]RuntimeDistribution{a}, approved,
	)

	if err != nil {
		t.Fatal(err)
	}

	// The policy owns immutable fingerprints.
	delete(approved, a.ID)

	if err := policy.VerifyDistribution(&a); err != nil {
		t.Fatal(err)
	}

	a.Packages[0].Files[0].SHA256 =
		strings.Repeat("e", 64)

	if policy.VerifyDistribution(&a) == nil {
		t.Fatal("changed local distribution accepted")
	}

	if policy.ValidatePlan(
		elasticPolicyTestPlan("unapproved"),
	) == nil {

		t.Fatal("unapproved cohort runtime accepted")
	}
}

func TestElasticRuntimePolicyRejectInvalidCatalog(
	t *testing.T,
) {

	for _, kind := range []string{
		"missing-file",
		"duplicate-file",
		"invalid-hash",
		"duplicate-id",
		"changed-distribution",
		"missing-runtime",
	} {

		t.Run(kind, func(t *testing.T) {

			a := elasticPolicyFixture(
				"cuda-a", 12040, "b",
			)

			switch kind {

			case "missing-file":

				a.Packages[0].Files =
					a.Packages[0].Files[1:]

			case "duplicate-file":

				a.Packages[0].Files = append(
					a.Packages[0].Files,
					a.Packages[0].Files[0],
				)

			case "invalid-hash":

				a.Packages[0].Files[0].SHA256 = "bad"
			}

			approved := elasticPolicyApprovals(t, a)

			catalog := []RuntimeDistribution{a}

			switch kind {

			case "duplicate-id":
				catalog = append(catalog, a)

			case "changed-distribution":
				catalog[0].Version = "changed"

			case "missing-runtime":
				catalog = nil
			}

			if _, err := NewElasticRuntimePolicy(
				catalog, approved,
			); err == nil {

				t.Fatal("invalid runtime catalog accepted")
			}
		})
	}
}
