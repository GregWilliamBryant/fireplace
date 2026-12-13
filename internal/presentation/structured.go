package presentation

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type field struct{ key, value string }

func structuredFields(raw json.RawMessage) []field {
	var values map[string]any
	if json.Unmarshal(raw, &values) != nil {
		return []field{{value: string(raw)}}
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if rank(keys[i]) != rank(keys[j]) {
			return rank(keys[i]) < rank(keys[j])
		}
		return keys[i] < keys[j]
	})
	var fields []field
	for _, k := range keys {
		fields = append(fields, expand(k, values[k])...)
	}
	return fields
}

func rank(key string) int {
	if key == "summary" {
		return 0
	}
	return 1
}

func expand(key string, value any) []field {
	switch v := value.(type) {
	case []any:
		fields := []field{{key: key}}
		for _, item := range v {
			fields = append(fields, field{value: "• " + fmt.Sprint(item)})
		}
		return fields
	case string:
		return []field{{key: key, value: v}}
	}
	encoded, _ := json.Marshal(value)
	return []field{{key: key, value: strings.TrimSpace(string(encoded))}}
}
