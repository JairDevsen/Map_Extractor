package scraper

import (
	"fmt"
	"strings"
)

// Conversões dos valores devolvidos pelo JavaScript da página.

func intFromJS(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return 0
	}
}

func stringFromJS(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

func mapFromJS(value any) map[string]any {
	m, _ := value.(map[string]any)
	return m
}

func mapsFromJS(value any) []map[string]any {
	list, _ := value.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if m := mapFromJS(item); m != nil {
			out = append(out, m)
		}
	}
	return out
}
