package workflow

import (
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"sort"
)

func projectKeys(p *confidential.Projector, input map[string]any, field confidential.Field, class confidential.Class, childRole string) (any, error) {
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make(map[string]any, len(input))
	for _, key := range keys {
		var projected string
		var err error
		if class != "" {
			projected, err = p.Token(class, key)
		} else {
			projected, err = p.Text(field, key)
		}
		if err != nil {
			return nil, err
		}
		if _, exists := out[projected]; exists {
			return nil, confidential.ErrAmbiguousEntity
		}
		value, err := projectValue(p, childRole, input[key])
		if err != nil {
			return nil, err
		}
		out[projected] = value
	}
	return out, nil
}
