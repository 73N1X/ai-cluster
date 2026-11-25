package main

import (
	"reflect"
	"testing"
)

func TestAutomaticModelIDs(t *testing.T) {
	cases := []struct {
		name   string
		single string
		multi  string
		want   []string
	}{
		{
			name:   "legacy configuration",
			single: "model-a",
			want:   []string{"model-a"},
		},
		{
			name:  "multiple models",
			multi: "model-a,model-b",
			want:  []string{"model-a", "model-b"},
		},
		{
			name:  "duplicates and whitespace",
			multi: " model-a, model-b,model-a,, ",
			want:  []string{"model-a", "model-b"},
		},
		{
			name:   "multi overrides legacy",
			single: "model-a",
			multi:  "model-b",
			want:   []string{"model-b"},
		},
		{
			name: "empty configuration",
			want: []string{},
		},
		{
			name:   "whitespace fallback",
			single: "model-a",
			multi:  "   ",
			want:   []string{"model-a"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CLUSTER_AUTO_MODEL", tc.single)
			t.Setenv("CLUSTER_AUTO_MODELS", tc.multi)

			got := automaticModelIDs()

			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
