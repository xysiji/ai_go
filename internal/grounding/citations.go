package grounding

import "regexp"

var citationPattern = regexp.MustCompile(`\[(KB-[1-9][0-9]*)\]`)

// ValidCitedSourceIDs returns legal source IDs in their first appearance order.
// It validates only that an ID belongs to this retrieval result; it does not
// prove that the cited source semantically supports the surrounding claim.
func ValidCitedSourceIDs(answer string, sources []Source) []string {
	allowed := make(map[string]struct{}, len(sources))
	for _, source := range sources {
		allowed[source.ID] = struct{}{}
	}

	seen := make(map[string]struct{}, len(sources))
	result := make([]string, 0, len(sources))
	for _, match := range citationPattern.FindAllStringSubmatch(answer, -1) {
		id := match[1]
		if _, valid := allowed[id]; !valid {
			continue
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}
