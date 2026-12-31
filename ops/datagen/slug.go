package datagen

import (
	_ "embed"
	"strings"
	"time"
)

func slugify(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var builder strings.Builder
	lastDash := false
	for _, character := range value {
		isLetter := character >= 'a' && character <= 'z'
		isNumber := character >= '0' && character <= '9'
		if isLetter || isNumber {
			builder.WriteRune(character)
			lastDash = false
			continue
		}
		if !lastDash && builder.Len() > 0 {
			builder.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(builder.String(), "-")
}

func seededReferenceTime(seed int64) time.Time {
	offset := seed % 3650
	if offset < 0 {
		offset = -offset
	}
	return time.Date(2025, time.January, 1, 12, 0, 0, 0, time.UTC).
		Add(
			time.Duration(offset) * 24 * time.Hour,
		)
}
