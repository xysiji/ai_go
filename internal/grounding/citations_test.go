package grounding

import (
	"reflect"
	"testing"
)

func TestValidCitedSourceIDs(t *testing.T) {
	tests := []struct {
		name    string
		answer  string
		sources []Source
		want    []string
	}{
		{
			name:    "keeps legal citations in first appearance order",
			answer:  "second [KB-2], first [KB-1], repeated [KB-2]",
			sources: []Source{{ID: "KB-1"}, {ID: "KB-2"}},
			want:    []string{"KB-2", "KB-1"},
		},
		{
			name:    "drops fabricated and malformed citations",
			answer:  "valid [KB-1], fabricated [KB-99], malformed [KB-0] [kb-1]",
			sources: []Source{{ID: "KB-1"}},
			want:    []string{"KB-1"},
		},
		{
			name:    "returns empty for no retrieved sources",
			answer:  "claim [KB-1]",
			sources: nil,
			want:    []string{},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := ValidCitedSourceIDs(test.answer, test.sources)
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("ValidCitedSourceIDs() = %#v, want %#v", got, test.want)
			}
		})
	}
}
