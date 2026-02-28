// pkg/helpers.go
package helpers

import (
	"fmt"
	"strings"
	"time"
)

// GenerateSlug - Create URL-friendly slug
func GenerateSlug(title string) string {
	slug := strings.ToLower(title)
	slug = strings.ReplaceAll(slug, " ", "-")
	slug = strings.ReplaceAll(slug, "'", "")
	slug = strings.ReplaceAll(slug, "\"", "")

	var result strings.Builder
	for _, ch := range slug {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-' {
			result.WriteRune(ch)
		}
	}

	slug = result.String()

	if len(slug) > 100 {
		slug = slug[:100]
	}

	return slug
}

// TimeSince - Format time as "X hours ago"
func TimeSince(t time.Time) string {
	duration := time.Since(t)

	if duration < time.Minute {
		return "just now"
	} else if duration < time.Hour {
		minutes := int(duration.Minutes())
		return fmt.Sprintf("%d minute%s ago", minutes, Pluralize(minutes))
	} else if duration < 24*time.Hour {
		hours := int(duration.Hours())
		return fmt.Sprintf("%d hour%s ago", hours, Pluralize(hours))
	} else if duration < 30*24*time.Hour {
		days := int(duration.Hours() / 24)
		return fmt.Sprintf("%d day%s ago", days, Pluralize(days))
	} else if duration < 365*24*time.Hour {
		months := int(duration.Hours() / (24 * 30))
		return fmt.Sprintf("%d month%s ago", months, Pluralize(months))
	} else {
		years := int(duration.Hours() / (24 * 365))
		return fmt.Sprintf("%d year%s ago", years, Pluralize(years))
	}
}

// Pluralize - Add "s" for plural
func Pluralize(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
