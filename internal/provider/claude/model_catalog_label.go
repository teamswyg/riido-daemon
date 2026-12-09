package claude

import (
	"errors"
	"regexp"
	"strings"
)

var (
	catalogModelIDPattern       = regexp.MustCompile(`(?:^|[./:])claude-(opus|sonnet|haiku|fable)-([0-9]{1,3})(?:-([0-9]{1,3}))?(?:$|[-@\[])`)
	catalogLegacyModelIDPattern = regexp.MustCompile(`(?:^|[./:])claude-([0-9]{1,3})(?:-([0-9]{1,3}))?-(opus|sonnet|haiku|fable)(?:$|[-@\[])`)
)

// Some CLI versions shorten displayName while still reporting the resolved ID.
// An unresolved family name must not replace the last versioned catalog.
func versionedCatalogLabel(value, resolved, label string) (string, error) {
	switch strings.TrimPrefix(strings.ToLower(label), "claude ") {
	case "opus", "sonnet", "haiku", "fable":
	default:
		return label, nil
	}
	for _, id := range []string{resolved, value} {
		if len(id) > 256 {
			continue
		}
		match := catalogModelIDPattern.FindStringSubmatch(id)
		if len(match) == 0 {
			if legacy := catalogLegacyModelIDPattern.FindStringSubmatch(id); len(legacy) > 0 {
				match = []string{"", legacy[3], legacy[1], legacy[2]}
			}
		}
		if len(match) > 0 {
			version := match[2]
			if match[3] != "" {
				version += "." + match[3]
			}
			return ModelLabel(match[1]) + " " + version, nil
		}
	}
	return "", errors.New("claude native model version unavailable")
}
